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
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	xv1alpha1 "sigs.k8s.io/gateway-api/apisx/v1alpha1"
	"sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendStatusLifecycle)
}

var XBackendStatusLifecycle = confsuite.ConformanceTest{
	ShortName:   "XBackendStatusLifecycle",
	Description: "An XBackend updates observedGeneration when its spec changes and removes its Gateway ancestor status entry when no longer referenced",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
	},
	Manifests: []string{"tests/xbackend-status-lifecycle.yaml"},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		routeNN := types.NamespacedName{Name: "xbackend-status-lifecycle", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-status-lifecycle", Namespace: ns}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)

		req := http.Request{Path: "/xbackend-status-lifecycle"}
		expected := http.ExpectedResponse{
			Request: req,
			ExpectedRequest: &http.ExpectedRequest{
				Request:  req,
				HTTPPort: "3000",
			},
			Response:  http.Response{StatusCode: 200},
			Backend:   "xbackend-status-lifecycle-echo",
			Namespace: ns,
		}
		http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, expected)

		t.Run("observedGeneration increments and updated port takes effect", func(t *testing.T) {
			err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
				backend := &xv1alpha1.XBackend{}
				if getErr := suite.Client.Get(t.Context(), backendNN, backend); getErr != nil {
					return getErr
				}
				backend.Spec.Port.Number = 3002
				return suite.Client.Update(t.Context(), backend)
			})
			require.NoError(t, err, "error updating port on XBackend %s", backendNN)

			// Only succeeds once the implementation's conditions carry the new generation.
			kubernetes.XBackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)

			expected.ExpectedRequest = &http.ExpectedRequest{
				Request:  req,
				HTTPPort: "3002",
			}
			http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, expected)
		})

		t.Run("Ancestor status entry is removed when referencing HTTPRoute is deleted", func(t *testing.T) {
			route := &gatewayv1.HTTPRoute{}
			require.NoError(t, suite.Client.Get(t.Context(), routeNN, route), "error fetching HTTPRoute %s", routeNN)
			require.NoError(t, suite.Client.Delete(t.Context(), route), "error deleting HTTPRoute %s", routeNN)

			kubernetes.XBackendMustNotHaveAncestor(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)
		})
	},
}
