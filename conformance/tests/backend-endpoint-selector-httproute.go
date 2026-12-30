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

	"k8s.io/apimachinery/pkg/types"

	"sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendEndpointSelectorHTTPRoute)
}

var BackendEndpointSelectorHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "BackendEndpointSelectorHTTPRoute",
	Description: "An HTTPRoute referencing EndpointSelector Backends with core protocols (omitted, HTTP, HTTP11, H2C) routes traffic using the configured backend protocol",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
	},
	Manifests: []string{"tests/backend-endpoint-selector-httproute.yaml"},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "backend-endpoint-selector-httproute", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}

		testCases := []struct {
			name                string
			backendName         string
			podPrefix           string
			wantBackendProtocol string
		}{
			{
				name:        "protocol omitted defaults to HTTP",
				backendName: "backend-proto-default",
				podPrefix:   confsuite.InfraBackendServiceNameV1,
			},
			{
				name:        "protocol HTTP",
				backendName: "backend-proto-http",
				podPrefix:   confsuite.InfraBackendServiceNameV2,
			},
			{
				name:                "protocol HTTP11 reaches backend over HTTP/1.1",
				backendName:         "backend-proto-http11",
				podPrefix:           confsuite.InfraBackendServiceNameV3,
				wantBackendProtocol: "HTTP/1.1",
			},
			{
				name:                "protocol H2C reaches backend over HTTP/2.0",
				backendName:         "backend-proto-h2c",
				podPrefix:           confsuite.InfraBackendServiceNameV1,
				wantBackendProtocol: "HTTP/2.0",
			},
		}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)

		for _, tc := range testCases {
			backendNN := types.NamespacedName{Name: tc.backendName, Namespace: ns}
			kubernetes.BackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				path := "/" + tc.backendName
				http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, http.ExpectedResponse{
					Request: http.Request{Path: path},
					ExpectedRequest: &http.ExpectedRequest{
						Path:            path,
						BackendProtocol: tc.wantBackendProtocol,
					},
					Response:  http.Response{StatusCode: 200},
					Backend:   tc.podPrefix,
					Namespace: ns,
				})
			})
		}
	},
}
