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

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, GatewayProtocolTypeCaseInsensitive, ListenerSetProtocolTypeCaseInsensitive)
}

var GatewayProtocolTypeCaseInsensitive = confsuite.ConformanceTest{
	ShortName:   "GatewayProtocolTypeCaseInsensitive",
	Description: "HTTP listeners with lowercase or mixed-case protocol values accept and route HTTP traffic",
	Features:    []features.FeatureName{features.SupportGateway, features.SupportHTTPRoute},
	Manifests:   []string{"tests/gateway-protocol-type-case-insensitive.yaml"},
	Provisional: true,
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		gwNN := types.NamespacedName{Name: "gateway-protocol-type-case", Namespace: ns}
		for _, tc := range []struct{ listener, host, backend string }{
			{"lowercase", "lowercase.gateway-protocol.example.com", confsuite.InfraBackendServiceNameV1},
			{"mixed-case", "mixed-case.gateway-protocol.example.com", confsuite.InfraBackendServiceNameV2},
		} {
			t.Run(tc.listener, func(t *testing.T) {
				routeNN := types.NamespacedName{Name: "gateway-protocol-" + tc.listener, Namespace: ns}
				gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN, tc.listener), routeNN)
				http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, http.ExpectedResponse{
					Request:   http.Request{Host: tc.host, Path: "/"},
					Response:  http.Response{StatusCode: 200},
					Backend:   tc.backend,
					Namespace: ns,
				})
			})
		}
	},
}

var ListenerSetProtocolTypeCaseInsensitive = confsuite.ConformanceTest{
	ShortName:   "ListenerSetProtocolTypeCaseInsensitive",
	Description: "ListenerSet HTTP listeners with lowercase or mixed-case protocol values accept and route HTTP traffic",
	Features:    []features.FeatureName{features.SupportGateway, features.SupportListenerSet, features.SupportHTTPRoute},
	Manifests:   []string{"tests/listenerset-protocol-type-case-insensitive.yaml"},
	Provisional: true,
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		gwNN := types.NamespacedName{Name: "listenerset-protocol-parent", Namespace: ns}
		controlRouteNN := types.NamespacedName{Name: "listenerset-protocol-control", Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), controlRouteNN)

		gk := schema.GroupKind{Group: gatewayv1.GroupVersion.Group, Kind: "ListenerSet"}
		lsNN := types.NamespacedName{Name: "listenerset-protocol-type-case", Namespace: ns}
		kubernetes.ListenerSetStatusMustHaveListeners(t, suite.Client, suite.TimeoutConfig, lsNN, []gatewayv1.ListenerEntryStatus{
			{Name: "lowercase", SupportedKinds: generateSupportedRouteKinds(), AttachedRoutes: 1, Conditions: generateAcceptedListenerConditions()},
			{Name: "mixed-case", SupportedKinds: generateSupportedRouteKinds(), AttachedRoutes: 1, Conditions: generateAcceptedListenerConditions()},
		})
		for _, tc := range []struct{ listener, host, backend string }{
			{"lowercase", "lowercase.listenerset-protocol.example.com", confsuite.InfraBackendServiceNameV1},
			{"mixed-case", "mixed-case.listenerset-protocol.example.com", confsuite.InfraBackendServiceNameV2},
		} {
			t.Run(tc.listener, func(t *testing.T) {
				routeNN := types.NamespacedName{Name: "listenerset-protocol-" + tc.listener, Namespace: ns}
				kubernetes.RoutesAndParentMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewResourceRef(gk, lsNN, tc.listener), &gatewayv1.HTTPRoute{}, routeNN)
				http.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.RoundTripper, suite.TimeoutConfig, gwAddr, http.ExpectedResponse{
					Request:   http.Request{Host: tc.host, Path: "/"},
					Response:  http.Response{StatusCode: 200},
					Backend:   tc.backend,
					Namespace: ns,
				})
			})
		}
	},
}
