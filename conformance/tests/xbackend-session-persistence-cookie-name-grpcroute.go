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

	pb "sigs.k8s.io/gateway-api-conformance-images/echo-basic/grpcechoserver"
	v1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/grpc"
	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookieNameGRPCRoute)
}

// configuredGRPCCookieName matches the cookie.name set in the gRPC manifest.
const configuredGRPCCookieName = "my-session-grpc"

var XBackendSessionPersistenceCookieNameGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookieNameGRPCRoute",
	Description: "A GRPCRoute referencing an XBackend with cookie.name configured uses that exact name in the set-cookie header and routes all subsequent requests carrying that cookie to the same backend pod",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-name-grpcroute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGRPCRoute,
		features.SupportBackend,
		features.SupportBackendProtocolGRPC,
		features.SupportBackendSessionPersistenceCookie,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-name-grpc", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-name-grpc", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

		const testID = "xbackend-sp-cookie-name-grpc"
		baseReq := grpc.ExpectedResponse{
			EchoRequest:     &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{Metadata: map[string]string{"x-conformance-test": testID}},
		}

		cookie, firstPod := grpc.AwaitGRPCResponseCookie(t, suite.GRPCClient, suite.TimeoutConfig, gwAddr, baseReq, suite.TimeoutConfig.RequestTimeout, configuredGRPCCookieName)
		if cookie == nil {
			t.Fatalf("no cookie named %q found in response", configuredGRPCCookieName)
		}
		if cookie.Name != configuredGRPCCookieName {
			t.Errorf("expected cookie name %q, got %q", configuredGRPCCookieName, cookie.Name)
		}
		httputils.AssertSessionAttributes(t, cookie)

		// Each sticky request uses a fresh connection so routing is driven by the
		// cookie metadata, not connection-level affinity.
		stickyReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{
					"x-conformance-test": testID,
					"cookie":             cookie.Name + "=" + cookie.Value,
				},
			},
		}
		grpc.AssertGRPCStickyRequests(t, suite.GRPCClient, gwAddr, stickyReq, firstPod, "session cookie", 50, suite.TimeoutConfig.RequestTimeout)
	},
}
