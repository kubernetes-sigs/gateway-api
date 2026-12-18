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

	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/conformance/utils/tcp"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendEndpointSelectorTCPRoute)
}

var BackendEndpointSelectorTCPRoute = confsuite.ConformanceTest{
	ShortName:   "BackendEndpointSelectorTCPRoute",
	Description: "A TCPRoute referencing an EndpointSelector Backend with omitted protocol routes TCP traffic to selected Service-less pods",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportTCPRoute,
		features.SupportBackend,
	},
	Manifests: []string{"tests/backend-endpoint-selector-tcproute.yaml"},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		gwNN := types.NamespacedName{Name: "backend-tcp-gateway", Namespace: ns}
		routeNN := types.NamespacedName{Name: "backend-endpoint-selector-tcproute", Namespace: ns}
		backendNN := types.NamespacedName{Name: "backend-tcp", Namespace: ns}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr := kubernetes.GatewayAndTCPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN, "tcp"), routeNN)
		kubernetes.TCPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.BackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)

		t.Run("TCP request should reach EndpointSelector Backend pods", func(t *testing.T) {
			tcp.MakeTCPRequestAndExpectEventuallyValidResponse(t, suite.TimeoutConfig, gwAddr, nil, "", false, tcp.ExpectedResponse{
				BackendIsTLS: false,
				Backend:      "backend-tcp-echo",
				Namespace:    ns,
			})
		})
	},
}
