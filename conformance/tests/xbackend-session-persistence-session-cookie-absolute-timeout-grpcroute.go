/*
Copyright 2026 The Kubernetes Authors.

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
	"net/http"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"

	v1 "sigs.k8s.io/gateway-api/apis/v1"
	pb "sigs.k8s.io/gateway-api-conformance-images/echo-basic/grpcechoserver"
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
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGRPCRoute,
		features.SupportBackend,
		features.SupportBackendProtocolGRPC,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceSessionCookieAbsoluteTimeout,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		const (
			// Must match absoluteTimeout in the manifest.
			sessionAbsoluteTimeout = 30 * time.Second
			// Wait longer than the timeout so the gateway can expire the session.
			waitAfterTimeout = 45 * time.Second
		)

		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout-grpc", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout-grpc", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, backendNN)

		baseReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
		}

		var firstCookie *httputils.CookieInfo
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			client := &grpc.DefaultClient{}
			defer client.Close()
			resp, err := client.SendRPC(t, gwAddr, baseReq, suite.TimeoutConfig.RequestTimeout)
			if err != nil {
				tlog.Logf(t, "RPC failed: %v (after %v)", err, elapsed)
				return false
			}
			if resp.Headers == nil {
				tlog.Logf(t, "nil response headers (after %v)", elapsed)
				return false
			}
			h := make(http.Header)
			for k, v := range *resp.Headers {
				h[http.CanonicalHeaderKey(k)] = v
			}
			c, err := httputils.ExtractResponseCookie(h)
			if err != nil {
				tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
				return false
			}
			firstCookie = c
			tlog.Logf(t, "initial session established: set-cookie=%v", resp.Headers.Get("set-cookie"))
			return true
		})

		if firstCookie.HasAttribute("Expires") {
			t.Errorf("session cookie with absoluteTimeout must not have an Expires attribute, got attributes: %v", firstCookie.Attributes)
		}
		if firstCookie.HasAttribute("Max-Age") {
			t.Errorf("session cookie with absoluteTimeout must not have a Max-Age attribute, got attributes: %v", firstCookie.Attributes)
		}

		tlog.Logf(t, "waiting %v for absoluteTimeout (%v) to elapse", waitAfterTimeout, sessionAbsoluteTimeout)
		time.Sleep(waitAfterTimeout)

		expiredCookieReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{
					"cookie": firstCookie.Name + "=" + firstCookie.Value,
				},
			},
		}

		var newCookie *httputils.CookieInfo
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			client := &grpc.DefaultClient{}
			defer client.Close()
			resp, err := client.SendRPC(t, gwAddr, expiredCookieReq, suite.TimeoutConfig.RequestTimeout)
			if err != nil {
				tlog.Logf(t, "post-timeout RPC failed: %v (after %v)", err, elapsed)
				return false
			}
			if resp.Headers == nil {
				tlog.Logf(t, "nil response headers (after %v)", elapsed)
				return false
			}
			h := make(http.Header)
			for k, v := range *resp.Headers {
				h[http.CanonicalHeaderKey(k)] = v
			}
			c, err := httputils.ExtractResponseCookie(h)
			if err != nil {
				tlog.Logf(t, "no Set-Cookie after timeout (after %v): %v", elapsed, err)
				return false
			}
			newCookie = c
			tlog.Logf(t, "post-timeout set-cookie=%v", resp.Headers.Get("set-cookie"))
			return true
		})

		if newCookie.Value == firstCookie.Value {
			t.Errorf("expected a new session cookie after absoluteTimeout, but got the same value %q", firstCookie.Value)
		}
	},
}
