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
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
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
		serviceCIDRs, err := cs.NetworkingV1().ServiceCIDRs().List(t.Context(), metav1.ListOptions{})
		require.NoError(t, err, "discovering ServiceCIDRs; configure serviceCIDRs when the ServiceCIDR API is unavailable")
		for _, serviceCIDR := range serviceCIDRs.Items {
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
	for _, prefix := range prefixes {
		if prefix.Contains(address) {
			return true
		}
	}
	return false
}

// GatewayMustHaveAddressesAssigned waits for the Gateway to have the latest
// conditions and an AddressesAssigned condition with the given status and reason.
func GatewayMustHaveAddressesAssigned(t *testing.T, c client.Client, timeoutConfig config.TimeoutConfig, gwNN types.NamespacedName, status metav1.ConditionStatus, reason string) {
	t.Helper()
	GatewayMustHaveLatestConditions(t, c, timeoutConfig, gwNN)
	GatewayMustHaveCondition(t, c, timeoutConfig, gwNN, metav1.Condition{
		Type:   string(gatewayv1.GatewayConditionAddressesAssigned),
		Status: status,
		Reason: reason,
	})
}

// GatewayMustHaveConditionReasonIn waits for the Gateway to have a condition of
// the given type and status, observed at the current generation, with one of
// reasons. It returns the reason found.
func GatewayMustHaveConditionReasonIn(t *testing.T, c client.Client, timeoutConfig config.TimeoutConfig, gwNN types.NamespacedName, conditionType gatewayv1.GatewayConditionType, status metav1.ConditionStatus, reasons ...string) string {
	t.Helper()
	var reason string
	require.Eventually(t, func() bool {
		var gateway gatewayv1.Gateway
		if c.Get(t.Context(), gwNN, &gateway) != nil {
			return false
		}
		condition := meta.FindStatusCondition(gateway.Status.Conditions, string(conditionType))
		if condition == nil || condition.ObservedGeneration != gateway.Generation || condition.Status != status || !slices.Contains(reasons, condition.Reason) {
			return false
		}
		reason = condition.Reason
		return true
	}, timeoutConfig.GatewayMustHaveCondition, timeoutConfig.DefaultPollInterval,
		"Gateway %s must have %s=%s with one of the reasons %v", gwNN, conditionType, status, reasons)
	return reason
}

// GatewayMustNotBeProgrammedForAddresses waits for Programmed=False with reason
// AddressNotAssigned or AddressNotUsable; either is valid when a static address
// cannot meet its routability.
func GatewayMustNotBeProgrammedForAddresses(t *testing.T, c client.Client, timeoutConfig config.TimeoutConfig, gwNN types.NamespacedName) {
	t.Helper()
	GatewayMustHaveConditionReasonIn(t, c, timeoutConfig, gwNN, gatewayv1.GatewayConditionProgrammed, metav1.ConditionFalse,
		string(gatewayv1.GatewayReasonAddressNotAssigned), string(gatewayv1.GatewayReasonAddressNotUsable))
}

// GatewayMustHaveStatusAddresses waits for the Gateway's status addresses to
// match accepts, as addressesMatchEntries defines, and returns the Gateway.
func GatewayMustHaveStatusAddresses(t *testing.T, c client.Client, timeoutConfig config.TimeoutConfig, gwNN types.NamespacedName, description string, accepts ...func(gatewayv1.GatewayStatusAddress) bool) gatewayv1.Gateway {
	t.Helper()
	var gateway gatewayv1.Gateway
	require.Eventually(t, func() bool {
		return c.Get(t.Context(), gwNN, &gateway) == nil && addressesMatchEntries(gateway.Status.Addresses, accepts...)
	}, timeoutConfig.GatewayMustHaveAddress, timeoutConfig.DefaultPollInterval, description)
	return gateway
}

// addressesMatchEntries reports whether addresses can be assigned to entries,
// accepts[i] matching entry i, with one address per entry or one per IP family.
func addressesMatchEntries(addresses []gatewayv1.GatewayStatusAddress, accepts ...func(gatewayv1.GatewayStatusAddress) bool) bool {
	families := make([]int, len(addresses))
	seen := map[netip.Addr]bool{}
	for i, address := range addresses {
		if address.Type != nil && *address.Type != gatewayv1.IPAddressType {
			return false
		}
		ip, err := netip.ParseAddr(address.Value)
		if err != nil || seen[ip] {
			return false
		}
		seen[ip] = true
		if ip.Is4() {
			families[i] = 1
		}
	}
	used := make([][2]bool, len(accepts))
	var assign func(i int) bool
	assign = func(i int) bool {
		if i == len(addresses) {
			for _, u := range used {
				if !u[0] && !u[1] {
					return false
				}
			}
			return true
		}
		for entry, accept := range accepts {
			if used[entry][families[i]] || !accept(addresses[i]) {
				continue
			}
			used[entry][families[i]] = true
			if assign(i + 1) {
				return true
			}
			used[entry][families[i]] = false
		}
		return false
	}
	return assign(0)
}
