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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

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
		for _, address := range s.UnusableClusterNetworkAddresses {
			_, err := netip.ParseAddr(address.Value)
			require.NoError(t, err, "configured unusable Cluster address %q must be an IP address", address.Value)
			if address.Type != nil {
				require.Equal(t, v1.IPAddressType, *address.Type, "configured unusable Cluster address must be an IP address")
			}
			require.False(t, kubernetes.AddressInPrefixes(address.Value, serviceCIDRs), "configured unusable Cluster address %q must be outside every ServiceCIDR", address.Value)
		}

		partialGateway := types.NamespacedName{Name: "gateway-routability-cluster-static-partial", Namespace: suite.InfrastructureNamespace}
		addressFailureReasons := []string{
			string(v1.GatewayReasonAddressNotAssigned),
			string(v1.GatewayReasonAddressNotUsable),
		}
		rejected := kubernetes.GatewayStatusRequirement{
			AddressesAssignedStatus: metav1.ConditionFalse,
			AddressesAssignedReason: string(v1.GatewayReasonAddressesNotAssigned),
			ProgrammedFalseReasons:  addressFailureReasons,
		}
		kubernetes.GatewayMustHaveStatus(t, s.Client, s.TimeoutConfig, partialGateway,
			"waiting for either a valid partial assignment or a rejected partial assignment",
			kubernetes.GatewayStatusRequirement{
				AddressesAssignedStatus: metav1.ConditionFalse,
				AddressesAssignedReason: string(v1.GatewayReasonAddressesPartiallyAssigned),
				AddressRequirements: []kubernetes.GatewayAddressRequirement{{
					Match: func(address v1.GatewayStatusAddress) bool {
						return kubernetes.GatewayAddressMatchesDefault(address, true, serviceCIDRs)
					},
				}},
			},
			rejected)

		unassignedGateway := types.NamespacedName{Name: "gateway-routability-cluster-static-unassigned", Namespace: suite.InfrastructureNamespace}
		kubernetes.GatewayMustHaveStatus(t, s.Client, s.TimeoutConfig, unassignedGateway, "waiting for the unsatisfiable static address to remain unassigned", rejected)

		assignedGateway := types.NamespacedName{Name: "gateway-routability-cluster-static", Namespace: suite.InfrastructureNamespace}
		var requirements []kubernetes.GatewayAddressRequirement
		for _, requested := range s.UsableClusterNetworkAddresses {
			requirements = append(requirements, kubernetes.GatewayAddressRequirement{Match: func(address v1.GatewayStatusAddress) bool {
				return address.Value == requested.Value &&
					kubernetes.GatewayAddressMatchesRoutability(address, v1.GatewayAddressRoutabilityCluster, serviceCIDRs)
			}})
		}
		kubernetes.GatewayMustHaveStatus(t, s.Client, s.TimeoutConfig, assignedGateway, "status must report every requested usable address with Cluster routability",
			gatewayAddressesAssigned(requirements...))
	},
}
