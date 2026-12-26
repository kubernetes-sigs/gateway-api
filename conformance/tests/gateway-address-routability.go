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
	ConformanceTests = append(ConformanceTests, GatewayAddressRoutability, GatewayAddressRoutabilityClusterClaimsBase)
}

func gatewayAddressesAssigned(requirements ...kubernetes.GatewayAddressRequirement) kubernetes.GatewayStatusRequirement {
	return kubernetes.GatewayStatusRequirement{
		AddressesAssignedStatus: metav1.ConditionTrue,
		AddressesAssignedReason: string(v1.GatewayReasonAddressesAssigned),
		AddressRequirements:     requirements,
	}
}

var GatewayAddressRoutabilityClusterClaimsBase = suite.ConformanceTest{
	ShortName:   "GatewayAddressRoutabilityClusterClaimsBase",
	Description: "A GatewayClass claiming Cluster address routability should also claim base address routability.",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGatewayAddressRoutabilityCluster,
	},
	Parallel: true,
	Test: func(t *testing.T, s *suite.ConformanceTestSuite) {
		require.True(t, s.SupportedFeatures.Has(features.SupportGatewayAddressRoutability), "%q is supported without %q", features.SupportGatewayAddressRoutabilityCluster, features.SupportGatewayAddressRoutability)
	},
}

var GatewayAddressRoutability = suite.ConformanceTest{
	ShortName:   "GatewayAddressRoutability",
	Description: "A Gateway should report the requested address routability.",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGatewayAddressRoutability,
	},
	Manifests: []string{
		"tests/gateway-address-routability.yaml",
	},
	Parallel: true,
	Test: func(t *testing.T, s *suite.ConformanceTestSuite) {
		clusterClaimed := s.SupportedFeatures.Has(features.SupportGatewayAddressRoutabilityCluster)
		for _, tc := range []struct {
			name             string
			exactRoutability string
			explicitAddress  bool
		}{
			{name: "gateway-routability-sentinel", exactRoutability: "testing.x-k8s.io/sentinel", explicitAddress: true},
			{name: "gateway-routability-empty", explicitAddress: true},
			{name: "gateway-routability-unspecified", explicitAddress: true},
			{name: "gateway-routability-default"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var serviceCIDRs []netip.Prefix
				matchesDefault := func(address v1.GatewayStatusAddress) bool {
					if clusterClaimed && serviceCIDRs == nil && address.Routability != nil &&
						*address.Routability == v1.GatewayAddressRoutabilityCluster {
						serviceCIDRs = kubernetes.ServiceCIDRPrefixes(t, s.Clientset, s.ServiceCIDRs)
					}
					return kubernetes.GatewayAddressMatchesDefault(address, clusterClaimed, serviceCIDRs)
				}
				gwNN := types.NamespacedName{Name: tc.name, Namespace: suite.InfrastructureNamespace}
				requirement := gatewayAddressesAssigned()
				if tc.exactRoutability != "" {
					requirement.AddressRequirements = []kubernetes.GatewayAddressRequirement{{
						Match: func(address v1.GatewayStatusAddress) bool {
							return address.Routability != nil && string(*address.Routability) == tc.exactRoutability
						},
					}}
				} else if tc.explicitAddress {
					requirement.AddressRequirements = []kubernetes.GatewayAddressRequirement{{Match: matchesDefault}}
				} else {
					requirement.MatchStatusAddresses = func(addresses []v1.GatewayStatusAddress) bool {
						if len(addresses) == 0 {
							return false
						}
						for _, address := range addresses {
							if address.Routability == nil {
								return false
							}
							if address.Type != nil && *address.Type != v1.IPAddressType {
								continue
							}
							if !matchesDefault(address) {
								return false
							}
						}
						return true
					}
				}
				kubernetes.GatewayMustHaveStatus(t, s.Client, s.TimeoutConfig, gwNN, "waiting for Gateway address routability", requirement)
			})
		}

		unsupported := types.NamespacedName{Name: "gateway-routability-unsupported", Namespace: suite.InfrastructureNamespace}
		kubernetes.GatewayMustHaveStatus(t, s.Client, s.TimeoutConfig, unsupported, "waiting for unsupported routability to remain unassigned",
			kubernetes.GatewayStatusRequirement{
				AddressesAssignedStatus: metav1.ConditionFalse,
				AddressesAssignedReason: string(v1.GatewayReasonAddressesNotAssigned),
				ProgrammedFalseReasons:  []string{string(v1.GatewayReasonAddressNotAssigned)},
			})
	},
}
