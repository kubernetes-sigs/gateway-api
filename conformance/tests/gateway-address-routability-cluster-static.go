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

package tests

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	v1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	"sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, GatewayAddressRoutabilityClusterStatic)
}

var GatewayAddressRoutabilityClusterStatic = suite.ConformanceTest{
	ShortName:   "GatewayAddressRoutabilityClusterStatic",
	Description: "A Gateway requesting static addresses with Cluster address routability should be assigned only the addresses in the ServiceCIDR.",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGatewayStaticAddresses,
		features.SupportGatewayAddressRoutability,
		features.SupportGatewayAddressRoutabilityCluster,
	},
	Manifests: []string{
		"tests/gateway-address-routability-cluster-static.yaml",
	},
	Parallel: true,
	Test: func(t *testing.T, s *suite.ConformanceTestSuite) {
		require.NotEmpty(t, s.UsableClusterNetworkAddresses, "expected configured usableClusterNetworkAddresses")
		require.NotEmpty(t, s.UnusableClusterNetworkAddresses, "expected configured unusableClusterNetworkAddresses")
		serviceCIDRs := kubernetes.ServiceCIDRPrefixes(t, s.Clientset, s.ServiceCIDRs)
		for _, address := range s.UsableClusterNetworkAddresses {
			if address.Type != nil {
				require.Equal(t, v1.IPAddressType, *address.Type, "configured usable Cluster address must be an IP address")
			}
			require.True(t, kubernetes.AddressInPrefixes(address.Value, serviceCIDRs), "configured usable Cluster address %q must be in a ServiceCIDR", address.Value)
		}
		var unusableIPs []netip.Addr
		for _, address := range s.UnusableClusterNetworkAddresses {
			ip, err := netip.ParseAddr(address.Value)
			require.NoError(t, err, "configured unusable Cluster address %q must be an IP address", address.Value)
			unusableIPs = append(unusableIPs, ip)
			if address.Type != nil {
				require.Equal(t, v1.IPAddressType, *address.Type, "configured unusable Cluster address must be an IP address")
			}
			require.False(t, kubernetes.AddressInPrefixes(address.Value, serviceCIDRs), "configured unusable Cluster address %q must be outside every ServiceCIDR", address.Value)
		}

		partialGateway := types.NamespacedName{Name: "gateway-routability-cluster-static-partial", Namespace: suite.InfrastructureNamespace}
		var gateway v1.Gateway
		require.Eventually(t, func() bool {
			if s.Client.Get(t.Context(), partialGateway, &gateway) != nil {
				return false
			}
			condition := meta.FindStatusCondition(gateway.Status.Conditions, string(v1.GatewayConditionAddressesAssigned))
			return condition != nil && condition.ObservedGeneration >= gateway.Generation && condition.Status == metav1.ConditionFalse &&
				(condition.Reason == string(v1.GatewayReasonAddressesPartiallyAssigned) || condition.Reason == string(v1.GatewayReasonAddressesNotAssigned))
		}, s.TimeoutConfig.GatewayMustHaveCondition, s.TimeoutConfig.DefaultPollInterval, "waiting for AddressesAssigned=False with reason PartiallyAssigned or NotAssigned")
		assignment := meta.FindStatusCondition(gateway.Status.Conditions, string(v1.GatewayConditionAddressesAssigned))
		switch assignment.Reason {
		case string(v1.GatewayReasonAddressesPartiallyAssigned):
			require.Eventually(t, func() bool {
				return s.Client.Get(t.Context(), partialGateway, &gateway) == nil &&
					kubernetes.AddressesMatchEntries(gateway.Status.Addresses, func(address v1.GatewayStatusAddress) bool {
						return address.Routability != nil
					})
			}, s.TimeoutConfig.GatewayMustHaveAddress, s.TimeoutConfig.DefaultPollInterval, "only the satisfiable empty request should be reported, with one address or one per IP family")
			for _, address := range gateway.Status.Addresses {
				reported, err := netip.ParseAddr(address.Value)
				require.NoError(t, err, "reported address %q must be an IP address", address.Value)
				require.NotContains(t, unusableIPs, reported, "unusable Cluster address %q must not be reported", address.Value)
				switch *address.Routability {
				case v1.GatewayAddressRoutabilityDefault:
				case v1.GatewayAddressRoutabilityCluster:
					require.True(t, kubernetes.AddressInPrefixes(address.Value, serviceCIDRs), "reported Cluster address %q is not in a ServiceCIDR", address.Value)
				default:
					require.Failf(t, "unexpected status routability", "Gateway reported %q", *address.Routability)
				}
			}
		case string(v1.GatewayReasonAddressesNotAssigned):
			require.Empty(t, gateway.Status.Addresses, "a rejected partial assignment must not report addresses")
			kubernetes.GatewayMustNotBeProgrammedForAddresses(t, s.Client, s.TimeoutConfig, partialGateway)
		}

		unassignedGateway := types.NamespacedName{Name: "gateway-routability-cluster-static-unassigned", Namespace: suite.InfrastructureNamespace}
		kubernetes.GatewayMustHaveAddressesAssigned(t, s.Client, s.TimeoutConfig, unassignedGateway, metav1.ConditionFalse, string(v1.GatewayReasonAddressesNotAssigned))
		kubernetes.GatewayMustNotBeProgrammedForAddresses(t, s.Client, s.TimeoutConfig, unassignedGateway)
		gateway = v1.Gateway{}
		require.NoError(t, s.Client.Get(t.Context(), unassignedGateway, &gateway))
		require.Empty(t, gateway.Status.Addresses)

		assignedGateway := types.NamespacedName{Name: "gateway-routability-cluster-static", Namespace: suite.InfrastructureNamespace}
		kubernetes.GatewayMustHaveAddressesAssigned(t, s.Client, s.TimeoutConfig, assignedGateway, metav1.ConditionTrue, string(v1.GatewayReasonAddressesAssigned))
		var accepts []func(v1.GatewayStatusAddress) bool
		for _, requested := range s.UsableClusterNetworkAddresses {
			accepts = append(accepts, func(address v1.GatewayStatusAddress) bool {
				return address.Value == requested.Value && ptr.Equal(address.Routability, ptr.To(v1.GatewayAddressRoutabilityCluster))
			})
		}
		require.Eventually(t, func() bool {
			return s.Client.Get(t.Context(), assignedGateway, &gateway) == nil && kubernetes.AddressesMatchEntries(gateway.Status.Addresses, accepts...)
		}, s.TimeoutConfig.GatewayMustHaveAddress, s.TimeoutConfig.DefaultPollInterval, "status must report every requested usable address with Cluster routability")
	},
}
