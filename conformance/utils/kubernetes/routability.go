/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package kubernetes

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	clientset "k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

// ServiceCIDRPrefixes returns the configured ServiceCIDRs, or the ones
// discovered from the cluster when none are configured.
func ServiceCIDRPrefixes(t *testing.T, cs clientset.Interface, configured []string) []netip.Prefix {
	t.Helper()
	if len(configured) == 0 {
		list, err := cs.NetworkingV1().ServiceCIDRs().List(t.Context(), metav1.ListOptions{})
		require.NoError(t, err, "discovering ServiceCIDRs; configure serviceCIDRs when the ServiceCIDR API is unavailable")
		for _, serviceCIDR := range list.Items {
			configured = append(configured, serviceCIDR.Spec.CIDRs...)
		}
	}
	require.NotEmpty(t, configured, "no ServiceCIDRs found; configure serviceCIDRs in the conformance options")

	prefixes := make([]netip.Prefix, 0, len(configured))
	for _, cidr := range configured {
		prefix, err := netip.ParsePrefix(cidr)
		require.NoError(t, err, "parsing ServiceCIDR %q", cidr)
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

// AddressInPrefixes reports whether value is an IP address within any of prefixes.
func AddressInPrefixes(value string, prefixes []netip.Prefix) bool {
	address, err := netip.ParseAddr(value)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(prefixes, func(prefix netip.Prefix) bool { return prefix.Contains(address) })
}

// GatewayAddressMatchesRoutability matches an exact routability value and
// requires ServiceCIDR membership for Cluster.
func GatewayAddressMatchesRoutability(address gatewayv1.GatewayStatusAddress, routability gatewayv1.GatewayAddressRoutabilityType, serviceCIDRs []netip.Prefix) bool {
	return address.Routability != nil &&
		*address.Routability == routability &&
		(routability != gatewayv1.GatewayAddressRoutabilityCluster || AddressInPrefixes(address.Value, serviceCIDRs))
}

// GatewayAddressMatchesDefault matches an empty request: empty status, or
// Cluster status when the feature is claimed and the address is in a ServiceCIDR.
func GatewayAddressMatchesDefault(address gatewayv1.GatewayStatusAddress, clusterClaimed bool, serviceCIDRs []netip.Prefix) bool {
	return GatewayAddressMatchesRoutability(address, gatewayv1.GatewayAddressRoutabilityDefault, nil) ||
		(clusterClaimed && GatewayAddressMatchesRoutability(address, gatewayv1.GatewayAddressRoutabilityCluster, serviceCIDRs))
}

// GatewayAddressRequirement describes status addresses that can satisfy one address entry.
type GatewayAddressRequirement struct {
	// Match reports whether an address can satisfy this entry. A nil matcher never matches.
	Match func(gatewayv1.GatewayStatusAddress) bool
	// RequiredFamilies requires one address from each distinct family. When empty,
	// the entry may match one address or one per family.
	RequiredFamilies []netip.Prefix
}

// GatewayStatusRequirement describes one acceptable Gateway address-assignment result.
type GatewayStatusRequirement struct {
	AddressesAssignedStatus metav1.ConditionStatus
	AddressesAssignedReason string
	ProgrammedFalseReasons  []string
	AddressRequirements     []GatewayAddressRequirement
	// MatchStatusAddresses replaces entry matching for implicit address selection.
	MatchStatusAddresses func([]gatewayv1.GatewayStatusAddress) bool
}

// GatewayMustHaveStatus waits for one of the complete status requirements to
// match a single fresh Gateway read.
func GatewayMustHaveStatus(t *testing.T, c client.Client, timeoutConfig config.TimeoutConfig, gwNN types.NamespacedName, description string, requirements ...GatewayStatusRequirement) {
	t.Helper()
	require.NotEmpty(t, requirements, "at least one acceptable Gateway status is required")
	for _, requirement := range requirements {
		if requirement.MatchStatusAddresses == nil {
			for _, addressRequirement := range requirement.AddressRequirements {
				require.NotNil(t, addressRequirement.Match, "GatewayAddressRequirement.Match is required")
			}
		}
	}

	// Keep the combined wait at least as long as each existing relevant timeout.
	timeout := max(timeoutConfig.GatewayMustHaveAddress, timeoutConfig.GatewayMustHaveCondition, timeoutConfig.LatestObservedGenerationSet)

	var lastStatus string
	waitErr := wait.PollUntilContextTimeout(t.Context(), timeoutConfig.DefaultPollInterval, timeout, true, func(ctx context.Context) (bool, error) {
		current, err := getGatewayStatus(ctx, t, c, GatewayRef{NamespacedName: gwNN})
		if current == nil {
			if err == nil {
				lastStatus = "Gateway conditions have stale observedGeneration"
			}
			return false, err
		}

		lastStatus = fmt.Sprintf("conditions=%v, addresses=%v", current.Status.Conditions, current.Status.Addresses)
		return slices.ContainsFunc(requirements, func(requirement GatewayStatusRequirement) bool {
			return gatewayStatusMatches(current, requirement)
		}), nil
	})
	require.NoErrorf(t, waitErr, "error waiting for Gateway %s to satisfy %s; last status: %s", gwNN, description, lastStatus)
}

func gatewayStatusMatches(gateway *gatewayv1.Gateway, requirement GatewayStatusRequirement) bool {
	assigned := meta.FindStatusCondition(gateway.Status.Conditions, string(gatewayv1.GatewayConditionAddressesAssigned))
	if assigned == nil || assigned.Status != requirement.AddressesAssignedStatus || assigned.Reason != requirement.AddressesAssignedReason {
		return false
	}
	if len(requirement.ProgrammedFalseReasons) > 0 {
		programmed := meta.FindStatusCondition(gateway.Status.Conditions, string(gatewayv1.GatewayConditionProgrammed))
		if programmed == nil || programmed.Status != metav1.ConditionFalse || !slices.Contains(requirement.ProgrammedFalseReasons, programmed.Reason) {
			return false
		}
	}
	if requirement.MatchStatusAddresses != nil {
		return requirement.MatchStatusAddresses(gateway.Status.Addresses)
	}
	return addressesMatchEntries(gateway.Status.Addresses, requirement.AddressRequirements...)
}

func addressFamilyMask(address netip.Addr) uint8 {
	if address.Is4() {
		return 1
	}
	return 2
}

// addressesMatchEntries reports whether addresses can be assigned to each entry.
func addressesMatchEntries(addresses []gatewayv1.GatewayStatusAddress, requirements ...GatewayAddressRequirement) bool {
	if len(requirements) == 0 {
		return len(addresses) == 0
	}

	requiredFamilies := make([]uint8, len(requirements))
	for entry, requirement := range requirements {
		if requirement.Match == nil {
			return false
		}
		for _, prefix := range requirement.RequiredFamilies {
			if !prefix.IsValid() {
				return false
			}
			requiredFamilies[entry] |= addressFamilyMask(prefix.Addr())
		}
	}

	families := make([]uint8, len(addresses))
	seen := make(map[netip.Addr]struct{}, len(addresses))
	for i, address := range addresses {
		ip, err := netip.ParseAddr(address.Value)
		if err != nil || (address.Type != nil && *address.Type != gatewayv1.IPAddressType) {
			return false
		}
		if _, duplicate := seen[ip]; duplicate {
			return false
		}
		seen[ip] = struct{}{}
		families[i] = addressFamilyMask(ip)
	}
	used := make([]uint8, len(requirements))
	var assign func(i int) bool
	assign = func(i int) bool {
		if i == len(addresses) {
			for entry, required := range requiredFamilies {
				if (required == 0 && used[entry] == 0) || (required != 0 && used[entry] != required) {
					return false
				}
			}
			return true
		}
		for entry, requirement := range requirements {
			family := families[i]
			if used[entry]&family != 0 ||
				(requiredFamilies[entry] != 0 && requiredFamilies[entry]&family == 0) ||
				!requirement.Match(addresses[i]) {
				continue
			}
			used[entry] |= family
			if assign(i + 1) {
				return true
			}
			used[entry] &^= family
		}
		return false
	}
	return assign(0)
}
