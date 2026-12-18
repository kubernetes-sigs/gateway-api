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
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/grpc"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendEndpointSelectorGRPCRoute)
}

var BackendEndpointSelectorGRPCRoute = confsuite.ConformanceTest{
	ShortName:   "BackendEndpointSelectorGRPCRoute",
	Description: "A GRPCRoute referencing EndpointSelector Backends with core protocols (omitted, H2C) routes gRPC traffic to selected Service-less pods",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportGRPCRoute,
		features.SupportBackend,
	},
	Manifests: []string{"tests/backend-endpoint-selector-grpcroute.yaml"},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "backend-endpoint-selector-grpcroute", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		const authority = "backend-grpc.example.com"

		testCases := []struct {
			name        string
			backendName string
			podPrefix   string
			expected    grpc.ExpectedResponse
		}{
			{
				name:        "protocol omitted defaults to H2C",
				backendName: "backend-grpc-default",
				podPrefix:   "backend-grpc-default-echo",
				expected: grpc.ExpectedResponse{
					EchoRequest: &pb.EchoRequest{},
				},
			},
			{
				name:        "protocol H2C",
				backendName: "backend-grpc-h2c",
				podPrefix:   "backend-grpc-h2c-echo",
				expected: grpc.ExpectedResponse{
					EchoTwoRequest: &pb.EchoRequest{},
				},
			},
		}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr := kubernetes.GatewayAndRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), &gatewayv1.GRPCRoute{}, true, routeNN)
		kubernetes.GRPCRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)

		for _, tc := range testCases {
			backendNN := types.NamespacedName{Name: tc.backendName, Namespace: ns}
			kubernetes.BackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				resp := tc.expected
				resp.RequestMetadata = &grpc.RequestMetadata{Authority: authority}
				resp.Backend = tc.podPrefix
				resp.Namespace = ns
				grpc.MakeRequestAndExpectEventuallyConsistentResponse(t, suite.GRPCClient, suite.TimeoutConfig, gwAddr, resp)
			})
		}
	},
}
