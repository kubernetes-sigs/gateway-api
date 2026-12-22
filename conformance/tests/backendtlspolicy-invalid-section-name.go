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
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	h "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendTLSPolicyInvalidSectionName)
}

var BackendTLSPolicyInvalidSectionName = confsuite.ConformanceTest{
	ShortName:   "BackendTLSPolicyInvalidSectionName",
	Description: "A BackendTLSPolicy whose targetRef sectionName is changed to a value that does not name a port of the target Service must stop applying: it has the Accepted status condition set False, and HTTP requests to that Service are sent without TLS again.",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackendTLSPolicy,
	},
	Manifests:   []string{"tests/backendtlspolicy-invalid-section-name.yaml"},
	Parallel:    true,
	Provisional: true,
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "backendtlspolicy-invalid-section-name-test", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &gatewayv1.HTTPRoute{}, false, routeNN)

		for _, tc := range []struct {
			name        string
			policy      string
			sectionName gatewayv1.SectionName
		}{
			{name: "sectionName naming no port", policy: "unknown-section-name", sectionName: "does-not-exist"},
			{name: "sectionName set to the port number", policy: "port-number-section-name", sectionName: "8080"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				policyNN := types.NamespacedName{Name: tc.policy, Namespace: ns}
				request := h.Request{Host: "abc.example.com", Path: "/backendtlspolicy-" + tc.policy}

				t.Run("HTTP request to the Service fails while the policy is attached", func(t *testing.T) {
					kubernetes.BackendTLSPolicyMustHaveAcceptedConditionTrue(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN)
					h.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr,
						h.ExpectedResponse{
							Namespace: ns,
							Request:   request,
							Response:  h.Response{StatusCodes: []int{500, 502, 503, 504, 525}},
						})
				})

				t.Run("BackendTLSPolicy has an Accepted Condition with status False after sectionName is changed", func(t *testing.T) {
					ctx, cancel := context.WithTimeout(context.Background(), suite.TimeoutConfig.LatestObservedGenerationSet)
					defer cancel()
					original := &gatewayv1.BackendTLSPolicy{}
					require.NoError(t, suite.Client.Get(ctx, policyNN, original), "error getting BackendTLSPolicy")
					mutate := original.DeepCopy()
					mutate.Spec.TargetRefs[0].SectionName = &tc.sectionName
					require.NoError(t, suite.Client.Patch(ctx, mutate, client.MergeFrom(original)), "error patching BackendTLSPolicy")

					kubernetes.BackendTLSPolicyMustHaveCondition(t, suite.Client, suite.TimeoutConfig, policyNN, gwNN, metav1.Condition{
						Type:   string(gatewayv1.PolicyConditionAccepted),
						Status: metav1.ConditionFalse,
						Reason: string(gatewayv1.PolicyReasonTargetNotFound),
					})
				})

				t.Run("HTTP request to the Service reaches the backend without TLS", func(t *testing.T) {
					h.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr,
						h.ExpectedResponse{
							Namespace: ns,
							Backend:   "infra-backend-v1",
							Request:   request,
							Response:  h.Response{StatusCode: 200},
						})
				})
			})
		}
	},
}
