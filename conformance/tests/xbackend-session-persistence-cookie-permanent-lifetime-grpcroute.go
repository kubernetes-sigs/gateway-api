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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute)
}

var XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute",
	Description: "A GRPCRoute referencing an XBackend with Permanent cookie lifetime sets a cookie with an Expires or Max-Age attribute whose value corresponds to the configured absoluteTimeout (5m = 300s, tolerance 60s)",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-permanent-lifetime-grpcroute.yaml"},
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
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-permanent-grpc", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-permanent-grpc", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

		req := grpc.ExpectedResponse{
			EchoRequest:     &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{Metadata: map[string]string{"x-conformance-test": "xbackend-sp-cookie-permanent-grpc"}},
		}

		cookie, _ := grpc.MustFindStickyGRPCCookie(t, suite.GRPCClient, suite.TimeoutConfig, gwAddr, req, suite.TimeoutConfig.RequestTimeout, 20)
		httputils.AssertCookieExpiryInRange(t, cookie, absoluteTimeoutSeconds, absoluteTimeoutToleranceSeconds)
		if cookie.Path != "/" {
			t.Errorf("permanent cookie must have Path=/, got %q", cookie.Path)
		}
	},
}
