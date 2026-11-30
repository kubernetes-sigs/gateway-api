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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute)
}

var XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookiePermanentLifetimeGRPCRoute",
	Description: "A GRPCRoute referencing an XBackend with Permanent cookie lifetime sets a cookie with an Expires or Max-Age attribute whose value corresponds to the configured absoluteTimeout (5m ≈ 300s, ±60s)",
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
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, backendNN)

		req := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
		}

		var cookie *httputils.CookieInfo
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			client := &grpc.DefaultClient{}
			defer client.Close()
			resp, err := client.SendRPC(t, gwAddr, req, suite.TimeoutConfig.RequestTimeout)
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
			cookie = c
			tlog.Logf(t, "received set-cookie: %v attributes=%v", resp.Headers.Get("set-cookie"), cookie.Attributes)
			return true
		})

		tolerance := time.Duration(absoluteTimeoutToleranceSeconds) * time.Second

		if maxAge, ok := cookie.GetMaxAge(); ok {
			lo := int64(absoluteTimeoutSeconds - absoluteTimeoutToleranceSeconds)
			hi := int64(absoluteTimeoutSeconds + absoluteTimeoutToleranceSeconds)
			if maxAge < lo || maxAge > hi {
				t.Errorf("Max-Age must be ~%d (±%d), got %d", absoluteTimeoutSeconds, absoluteTimeoutToleranceSeconds, maxAge)
			}
			return
		}

		if expires, ok := cookie.GetExpires(); ok {
			now := time.Now()
			lo := now.Add(time.Duration(absoluteTimeoutSeconds)*time.Second - tolerance)
			hi := now.Add(time.Duration(absoluteTimeoutSeconds)*time.Second + tolerance)
			if expires.Before(lo) || expires.After(hi) {
				t.Errorf("Expires must be within %v of now+%ds, got %v", tolerance, absoluteTimeoutSeconds, expires)
			}
			return
		}

		t.Errorf("permanent cookie must have a Max-Age or Expires attribute, got attributes: %v", cookie.Attributes)
	},
}
