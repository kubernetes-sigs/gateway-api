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
	"time"

	"k8s.io/apimachinery/pkg/types"

	"google.golang.org/grpc/codes"

	pb "sigs.k8s.io/gateway-api-conformance-images/echo-basic/grpcechoserver"
	v1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/grpc"
	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceSessionCookieAbsoluteTimeoutGRPCRoute)
}

var XBackendSessionPersistenceSessionCookieAbsoluteTimeoutGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceSessionCookieAbsoluteTimeoutGRPCRoute",
	Description: "A GRPCRoute referencing an XBackend with a Session cookie and absoluteTimeout (30s) issues a new session cookie once the timeout has elapsed",
	Manifests:   []string{"tests/xbackend-session-persistence-session-cookie-absolute-timeout-grpcroute.yaml"},
	Provisional: true,
	Slow:        true,
	Parallel:    true, // route-isolated via x-conformance-test header match
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGRPCRoute,
		features.SupportBackend,
		features.SupportBackendProtocolGRPC,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceSessionCookieAbsoluteTimeout,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout-grpc", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout-grpc", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

		const testID = "xbackend-sp-abs-timeout-grpc"
		baseReq := grpc.ExpectedResponse{
			EchoRequest:     &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{Metadata: map[string]string{"x-conformance-test": testID}},
		}

		firstCookies, firstPod := grpc.AwaitGRPCResponseCookies(t, suite.GRPCClient, suite.TimeoutConfig, gwAddr, baseReq, suite.TimeoutConfig.RequestTimeout)
		firstCookie := grpc.FindStickyGRPCCookie(t, suite.GRPCClient, gwAddr, baseReq, firstCookies, firstPod, suite.TimeoutConfig.RequestTimeout, 20)
		if firstCookie == nil {
			t.Fatal("none of the response cookies produced endpoint pinning")
		}
		httputils.AssertSessionAttributes(t, firstCookie)

		tlog.Logf(t, "waiting %v for absoluteTimeout (%v) to elapse", waitAfterTimeout, sessionAbsoluteTimeout)
		time.Sleep(waitAfterTimeout)

		expiredCookieReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{
					"x-conformance-test": testID,
					"cookie":             firstCookie.Name + "=" + firstCookie.Value,
				},
			},
		}

		newCookie, _ := grpc.AwaitGRPCResponseCookie(t, suite.GRPCClient, suite.TimeoutConfig, gwAddr, expiredCookieReq, suite.TimeoutConfig.RequestTimeout, firstCookie.Name)
		if newCookie == nil {
			t.Fatalf("no cookie named %q found after absoluteTimeout; gateway may not have issued a new session", firstCookie.Name)
		}

		if newCookie.Value == firstCookie.Value {
			t.Errorf("expected a new session cookie after absoluteTimeout, but got the same value %q", firstCookie.Value)
		}
		httputils.AssertSessionAttributes(t, newCookie)

		// Replay the expired cookie to confirm the session is no longer pinned.
		// At least one of 20 requests must reach a different pod; if all go to
		// firstPod the gateway is still honouring the expired session.
		var sawDifferentPod bool
		for i := 0; i < 20; i++ {
			cl, closeCl := grpc.NewPerRequestClient(suite.GRPCClient)
			resp, err := cl.SendRPC(t, gwAddr, expiredCookieReq, suite.TimeoutConfig.RequestTimeout)
			closeCl()
			if err != nil {
				t.Errorf("replay request %d failed: %v", i+1, err)
				continue
			}
			if resp.Code != codes.OK {
				t.Errorf("replay request %d: expected OK, got %s", i+1, resp.Code)
				continue
			}
			pod := grpc.PodFromResponse(resp)
			if pod == "" {
				t.Errorf("replay request %d: empty response assertions", i+1)
				continue
			}
			tlog.Logf(t, "replay request %d: pod=%s", i+1, pod)
			if pod != firstPod {
				sawDifferentPod = true
				break
			}
		}
		if !sawDifferentPod {
			t.Errorf("expired cookie still pinning all requests to pod %q; expected load balancing after session expiry", firstPod)
		}
	},
}
