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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceHeaderGRPCRoute)
}

var XBackendSessionPersistenceHeaderGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceHeaderGRPCRoute",
	Description: "A GRPCRoute referencing an XBackend with header-based session persistence injects a session identity header and routes all subsequent requests carrying that header to the same backend pod",
	Manifests:   []string{"tests/xbackend-session-persistence-header-grpcroute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGRPCRoute,
		features.SupportBackend,
		features.SupportBackendProtocolGRPC,
		features.SupportBackendSessionPersistenceHeader,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-header-grpc", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-header-grpc", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &v1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

		const testID = "xbackend-sp-header-grpc"
		baseReq := grpc.ExpectedResponse{
			EchoRequest:     &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{Metadata: map[string]string{"x-conformance-test": testID}},
		}

		var sessionID string
		var firstPod string
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			cl, closeCl := grpc.NewPerRequestClient(suite.GRPCClient)
			resp, err := cl.SendRPC(t, gwAddr, baseReq, suite.TimeoutConfig.RequestTimeout)
			closeCl()
			if err != nil {
				tlog.Logf(t, "RPC failed: %v (after %v)", err, elapsed)
				return false
			}
			if resp.Code != codes.OK {
				tlog.Logf(t, "RPC returned non-OK status %s (after %v)", resp.Code, elapsed)
				return false
			}
			if resp.Headers == nil {
				tlog.Logf(t, "nil response headers (after %v)", elapsed)
				return false
			}
			h := grpc.ResponseHTTPHeader(resp)
			vals := h.Values(sessionHeaderName)
			if len(vals) == 0 {
				tlog.Logf(t, "no %q header in response (after %v)", sessionHeaderName, elapsed)
				return false
			}
			if resp.Response == nil || resp.Response.GetAssertions() == nil || resp.Response.GetAssertions().GetContext() == nil {
				tlog.Logf(t, "empty response assertions (after %v)", elapsed)
				return false
			}
			pod := resp.Response.GetAssertions().GetContext().GetPod()
			if pod == "" {
				tlog.Logf(t, "empty pod identity in response (after %v)", elapsed)
				return false
			}
			sessionID = vals[0]
			firstPod = pod
			tlog.Logf(t, "session established: %s=%q pod=%s", sessionHeaderName, sessionID, firstPod)
			return true
		})

		// Each sticky request uses a fresh connection so routing is driven by the
		// session identity metadata, not connection-level affinity.
		stickyReq := grpc.ExpectedResponse{
			EchoRequest: &pb.EchoRequest{},
			RequestMetadata: &grpc.RequestMetadata{
				Metadata: map[string]string{
					"x-conformance-test": testID,
					sessionHeaderName:    sessionID,
				},
			},
		}
		grpc.AssertGRPCStickyRequests(t, suite.GRPCClient, gwAddr, stickyReq, firstPod, "session header", 50, suite.TimeoutConfig.RequestTimeout)
	},
}
