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
		var serviceCIDRs []netip.Prefix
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
				gwNN := types.NamespacedName{Name: tc.name, Namespace: suite.InfrastructureNamespace}
				kubernetes.GatewayMustHaveAddressesAssigned(t, s.Client, s.TimeoutConfig, gwNN, metav1.ConditionTrue, string(v1.GatewayReasonAddressesAssigned))

				var gateway v1.Gateway
				if tc.explicitAddress {
					gateway = kubernetes.GatewayMustHaveStatusAddresses(t, s.Client, s.TimeoutConfig, gwNN, "waiting for Gateway address routability",
						func(address v1.GatewayStatusAddress) bool {
							return address.Routability != nil && (tc.exactRoutability == "" || string(*address.Routability) == tc.exactRoutability)
						})
				} else {
					require.Eventually(t, func() bool {
						if s.Client.Get(t.Context(), gwNN, &gateway) != nil {
							return false
						}
						for _, address := range gateway.Status.Addresses {
							if address.Routability == nil {
								return false
							}
						}
						return len(gateway.Status.Addresses) > 0
					}, s.TimeoutConfig.GatewayMustHaveAddress, s.TimeoutConfig.DefaultPollInterval, "waiting for Gateway address routability")
				}
				if tc.exactRoutability != "" {
					return
				}

				for _, address := range gateway.Status.Addresses {
					if address.Type != nil && *address.Type != v1.IPAddressType {
						continue // Non-IP routability is implementation-specific.
					}
					switch *address.Routability {
					case v1.GatewayAddressRoutabilityDefault:
					case v1.GatewayAddressRoutabilityCluster:
						require.True(t, clusterClaimed, "Gateway reports Cluster routability without claiming %q", features.SupportGatewayAddressRoutabilityCluster)
						if serviceCIDRs == nil {
							serviceCIDRs = kubernetes.ServiceCIDRPrefixes(t, s.Clientset, s.ServiceCIDRs)
						}
						require.True(t, kubernetes.AddressInPrefixes(address.Value, serviceCIDRs), "reported Cluster address %q is not in a ServiceCIDR", address.Value)
					default:
						require.Failf(t, "unexpected status routability", "Gateway reported unsupported routability %q", *address.Routability)
					}
				}
			})
		}

		unsupported := types.NamespacedName{Name: "gateway-routability-unsupported", Namespace: suite.InfrastructureNamespace}
		kubernetes.GatewayMustHaveAddressesAssigned(t, s.Client, s.TimeoutConfig, unsupported, metav1.ConditionFalse, string(v1.GatewayReasonAddressesNotAssigned))
		kubernetes.GatewayMustHaveCondition(t, s.Client, s.TimeoutConfig, unsupported, metav1.Condition{
			Type:   string(v1.GatewayConditionProgrammed),
			Status: metav1.ConditionFalse,
			Reason: string(v1.GatewayReasonAddressNotAssigned),
		})
		var gateway v1.Gateway
		require.NoError(t, s.Client.Get(t.Context(), unsupported, &gateway))
		require.Empty(t, gateway.Status.Addresses, "unsupported routability must not be assigned")
	},
}
