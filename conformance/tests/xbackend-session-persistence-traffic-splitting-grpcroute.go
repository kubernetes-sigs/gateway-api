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
	"fmt"
	"net/http"
	"strings"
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
	"sigs.k8s.io/gateway-api/conformance/utils/weight"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceTrafficSplittingGRPCRoute)
}

var XBackendSessionPersistenceTrafficSplittingGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceTrafficSplittingGRPCRoute",
	Description: "A GRPCRoute with two weighted XBackends (70/30) maintains the weight distribution even when requests carry session cookies; session persistence then pins each session to a specific endpoint within its own backend without overriding traffic splitting",
	Manifests:   []string{"tests/xbackend-session-persistence-traffic-splitting-grpcroute.yaml"},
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
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split-grpc", Namespace: ns}
		backendV1NN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split-grpc-v1", Namespace: ns}
		backendV2NN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split-grpc-v2", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendV1NN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendV2NN)

		const testID = "xbackend-sp-traffic-split-grpc"

		cookielessReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{"x-conformance-test": testID},
			},
		}

		// Phase 1: establish one session per backend by sending cookieless requests
		// until the gateway has assigned sessions from both grpc-infra-backend-v1
		// and grpc-infra-backend-v2. Explicit cookie.name in the manifest guarantees
		// distinct names (session-split-grpc-v1 / session-split-grpc-v2).
		var (
			cookieV1 *http.Cookie
			cookieV2 *http.Cookie
			podV1    string
			podV2    string
		)
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			cl, closeCl := grpc.NewPerRequestClient(suite.GRPCClient)
			resp, err := cl.SendRPC(t, gwAddr, cookielessReq, suite.TimeoutConfig.RequestTimeout)
			closeCl()
			if err != nil {
				tlog.Logf(t, "RPC failed: %v (after %v)", err, elapsed)
				return false
			}
			if resp.Code != codes.OK {
				tlog.Logf(t, "RPC returned non-OK status %s (after %v)", resp.Code, elapsed)
				return false
			}
			cs, err := httputils.ExtractResponseCookies(grpc.ResponseHTTPHeader(resp))
			if err != nil {
				tlog.Logf(t, "no session cookie (after %v): %v", elapsed, err)
				return false
			}
			pod := grpc.PodFromResponse(resp)
			if pod == "" {
				tlog.Logf(t, "empty response assertions (after %v)", elapsed)
				return false
			}
			switch {
			case strings.HasPrefix(pod, confsuite.GRPCInfraBackendServiceNameV1) && cookieV1 == nil:
				if ci := httputils.FindCookieByName(cs, "session-split-grpc-v1"); ci != nil {
					cookieV1 = ci
					podV1 = pod
					tlog.Logf(t, "v1 session: pod=%s cookie=%s", podV1, ci.Name+"="+ci.Value)
				}
			case strings.HasPrefix(pod, confsuite.GRPCInfraBackendServiceNameV2) && cookieV2 == nil:
				if ci := httputils.FindCookieByName(cs, "session-split-grpc-v2"); ci != nil {
					cookieV2 = ci
					podV2 = pod
					tlog.Logf(t, "v2 session: pod=%s cookie=%s", podV2, ci.Name+"="+ci.Value)
				}
			}
			return cookieV1 != nil && cookieV2 != nil
		})

		if cookieV1 == nil {
			t.Fatal("timed out before establishing a session with grpc-infra-backend-v1")
		}
		if cookieV2 == nil {
			t.Fatal("timed out before establishing a session with grpc-infra-backend-v2")
		}
		httputils.AssertSessionAttributes(t, cookieV1)
		httputils.AssertSessionAttributes(t, cookieV2)

		// Phase 2: distribution check with both cookies + concurrent stickiness tracking.
		bothCookie := cookieV1.Name + "=" + cookieV1.Value + "; " +
			cookieV2.Name + "=" + cookieV2.Value

		bothReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{
					"x-conformance-test": testID,
					"cookie":             bothCookie,
				},
			},
		}

		// Phase 2+3: send 500 requests carrying both session cookies simultaneously.
		// AssertStickyWeightedDistribution verifies that traffic is still
		// distributed 70/30 (session persistence MUST NOT override traffic
		// splitting) and that all requests reaching a given backend pin to the
		// same pod (session persistence within the backend is honoured).
		weight.AssertStickyWeightedDistribution(t,
			func() (string, error) {
				cl, closeCl := grpc.NewPerRequestClient(suite.GRPCClient)
				resp, err := cl.SendRPC(t, gwAddr, bothReq, suite.TimeoutConfig.RequestTimeout)
				closeCl()
				if err != nil {
					return "", fmt.Errorf("RPC failed: %w", err)
				}
				if resp.Code != codes.OK {
					return "", fmt.Errorf("expected OK, got %s", resp.Code)
				}
				pod := grpc.PodFromResponse(resp)
				if pod == "" {
					return "", fmt.Errorf("empty pod identity")
				}
				return pod, nil
			},
			map[string]float64{
				confsuite.GRPCInfraBackendServiceNameV1: 0.7,
				confsuite.GRPCInfraBackendServiceNameV2: 0.3,
			},
			map[string]string{
				confsuite.GRPCInfraBackendServiceNameV1: podV1,
				confsuite.GRPCInfraBackendServiceNameV2: podV2,
			},
		)
	},
}
