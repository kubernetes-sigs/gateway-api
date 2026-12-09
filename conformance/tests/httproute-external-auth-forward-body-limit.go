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
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/types"

	"sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, HTTPRouteExternalAuthForwardBodyLimit)
}

var HTTPRouteExternalAuthForwardBodyLimit = confsuite.ConformanceTest{
	ShortName:   "HTTPRouteExternalAuthForwardBodyLimit",
	Description: "An HTTPRoute with external authorization rejects request bodies exceeding forwardBody.maxSize with a 4xx response",
	Manifests:   []string{"tests/httproute-external-auth-forward-body-limit.yaml"},
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportHTTPRouteExternalAuth,
		features.SupportHTTPRouteExternalAuthHTTP,
		features.SupportHTTPRouteExternalAuthForwardBody,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "external-auth-forward-body-limit", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)

		var rejectionStatusCodes []int
		for code := 400; code < 500; code++ {
			rejectionStatusCodes = append(rejectionStatusCodes, code)
		}

		testCases := []http.ExpectedResponse{
			{
				TestCaseName: "body below maxSize is allowed",
				Request: http.Request{
					Method: "POST",
					Path:   "/external-auth-forward-body-limit",
					Body:   strings.Repeat("a", 1023),
				},
				Response:  http.Response{StatusCode: 200},
				Backend:   confsuite.InfraBackendServiceNameV1,
				Namespace: ns,
			},
			{
				TestCaseName: "body equal to maxSize is allowed",
				Request: http.Request{
					Method: "POST",
					Path:   "/external-auth-forward-body-limit",
					Body:   strings.Repeat("a", 1024),
				},
				Response:  http.Response{StatusCode: 200},
				Backend:   confsuite.InfraBackendServiceNameV1,
				Namespace: ns,
			},
			{
				TestCaseName: "body exceeding maxSize is rejected with a 4xx response",
				Request: http.Request{
					Method: "POST",
					Path:   "/external-auth-forward-body-limit",
					Body:   strings.Repeat("a", 1025),
				},
				Response: http.Response{StatusCodes: rejectionStatusCodes},
			},
		}

		for i, tc := range testCases {
			t.Run(tc.GetTestCaseName(i), func(t *testing.T) {
				t.Parallel()
				http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, tc)
			})
		}
	},
}
