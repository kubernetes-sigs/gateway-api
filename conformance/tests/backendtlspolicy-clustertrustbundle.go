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
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	client "sigs.k8s.io/controller-runtime/pkg/client"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	h "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendTLSPolicyClusterTrustBundle)
}

// mustApplyClusterTrustBundleFromCAConfigMap creates a ClusterTrustBundle named ctbName holding
// the ca.crt of the CA ConfigMap caConfigMapName and registers it for cleanup.
// ClusterTrustBundles are cluster-scoped, so conformance runners need cluster-wide
// create/delete RBAC on clustertrustbundles; without it this fails with an opaque 403.
func mustApplyClusterTrustBundleFromCAConfigMap(t *testing.T, suite *confsuite.ConformanceTestSuite, ctbName, caConfigMapName string) {
	data, err := kubernetes.GetConfigMapData(suite.Client, suite.TimeoutConfig,
		types.NamespacedName{Name: caConfigMapName, Namespace: confsuite.InfrastructureNamespace})
	require.NoError(t, err, "error reading CA ConfigMap")
	require.NotEmpty(t, data["ca.crt"], "missing ca.crt in CA ConfigMap")
	bundle := kubernetes.MustCreateClusterTrustBundle(ctbName, data["ca.crt"])
	suite.Applier.MustApplyObjectsWithCleanup(t, suite.Client, suite.TimeoutConfig, []client.Object{bundle}, suite.CleanupTestResources)
}

var BackendTLSPolicyClusterTrustBundle = confsuite.ConformanceTest{
	ShortName:   "BackendTLSPolicyClusterTrustBundle",
	Description: "A BackendTLSPolicy that references a ClusterTrustBundle for validation should verify the backend certificate using the trust anchor contained in the bundle",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackendTLSPolicy,
		features.SupportClusterTrustBundle,
	},
	Manifests: []string{"tests/backendtlspolicy-clustertrustbundle.yaml"},
	Parallel:  true,
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "backendtlspolicy-clustertrustbundle-test", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}

		// Build a ClusterTrustBundle from the CA certificate that signed the
		// tls-backend serving certificate and apply it. This exercises the
		// ClusterTrustBundle reference feature rather than a ConfigMap.
		// The bundles must exist before the Gateway is reconciled: on some
		// implementations the Gateway never becomes ready otherwise.
		mustApplyClusterTrustBundleFromCAConfigMap(t, suite, "backendtlspolicy-cluster-trust-bundle", "tls-checks-ca-certificate")

		// A second bundle built from an unrelated CA, used to exercise the
		// untrusted trust anchor case.
		mustApplyClusterTrustBundleFromCAConfigMap(t, suite, "backendtlspolicy-cluster-trust-bundle-mismatch", "mismatch-ca-certificate")

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &gatewayv1.HTTPRoute{}, false, routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)

		policyCond := metav1.Condition{
			Type:   string(gatewayv1.PolicyConditionAccepted),
			Status: metav1.ConditionTrue,
			Reason: string(gatewayv1.PolicyReasonAccepted),
		}
		resolvedRefsCond := metav1.Condition{
			Type:   string(gatewayv1.BackendTLSPolicyConditionResolvedRefs),
			Status: metav1.ConditionTrue,
			Reason: string(gatewayv1.BackendTLSPolicyReasonResolvedRefs),
		}
		serverStr := "abc.example.com"

		t.Run("HTTP request sent to Service targeted by BackendTLSPolicy referencing a ClusterTrustBundle with matching hostname should succeed", func(t *testing.T) {
			policyNN := types.NamespacedName{Name: "cluster-trust-bundle-valid", Namespace: ns}
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, policyCond)
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, resolvedRefsCond)

			h.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr,
				h.ExpectedResponse{
					Namespace: ns,
					Request: h.Request{
						Host: serverStr,
						Path: "/backendtlspolicy-clustertrustbundle-valid",
						SNI:  serverStr,
					},
					Response: h.Response{StatusCodes: []int{200}},
				})
		})

		t.Run("HTTP request sent to Service targeted by BackendTLSPolicy referencing a ClusterTrustBundle with mismatched hostname should return an HTTP error", func(t *testing.T) {
			policyNN := types.NamespacedName{Name: "cluster-trust-bundle-mismatch", Namespace: ns}
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, policyCond)
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, resolvedRefsCond)

			h.MakeRequestAndExpectFailure(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr,
				h.ExpectedResponse{
					Namespace: ns,
					Request: h.Request{
						Host: serverStr,
						Path: "/backendtlspolicy-clustertrustbundle-mismatch",
						SNI:  serverStr,
					},
				})
		})

		// The policy references resolve, so the failure must come from certificate verification.
		t.Run("HTTP request sent to Service targeted by BackendTLSPolicy referencing a ClusterTrustBundle that does not trust the backend should return an HTTP error", func(t *testing.T) {
			policyNN := types.NamespacedName{Name: "cluster-trust-bundle-untrusted", Namespace: ns}
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, policyCond)
			kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, resolvedRefsCond)

			h.MakeRequestAndExpectFailure(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr,
				h.ExpectedResponse{
					Namespace: ns,
					Request: h.Request{
						Host: serverStr,
						Path: "/backendtlspolicy-clustertrustbundle-untrusted",
						SNI:  serverStr,
					},
				})
		})
	},
}
