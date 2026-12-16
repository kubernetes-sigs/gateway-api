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

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"

	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/conformance/utils/tcp"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendEndpointSelectorTLSRouteTerminate)
}

var XBackendEndpointSelectorTLSRouteTerminate = confsuite.ConformanceTest{
	ShortName:   "XBackendEndpointSelectorTLSRouteTerminate",
	Description: "A TLSRoute in Terminate mode referencing an EndpointSelector XBackend with omitted spec.protocol terminates TLS at the Gateway and routes plaintext TCP to the selected pod port",
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportTLSRoute,
		features.SupportTLSRouteModeTerminate,
		features.SupportBackend,
	},
	Manifests: []string{"tests/xbackend-endpoint-selector-tlsroute-terminate.yaml"},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		gwNN := types.NamespacedName{Name: "xbackend-tls-terminate-gateway", Namespace: ns}
		routeNN := types.NamespacedName{Name: "xbackend-endpoint-selector-tlsroute-terminate", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-tls-terminate", Namespace: ns}
		caCertNN := types.NamespacedName{Name: "tls-checks-ca-certificate", Namespace: ns}

		kubernetes.NamespacesMustBeReady(t, suite.Client, suite.TimeoutConfig, []string{ns})

		gwAddr, hostnames := kubernetes.GatewayAndTLSRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN, "tls-terminate"), routeNN)
		require.Len(t, hostnames, 1, "expected exactly 1 hostname on TLSRoute")
		serverStr := string(hostnames[0])

		kubernetes.TLSRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustHaveAcceptedAndResolvedRefs(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN, gwNN)

		caConfigMap, err := kubernetes.GetConfigMapData(suite.Client, suite.TimeoutConfig, caCertNN)
		require.NoErrorf(t, err, "unexpected error finding TLS CA ConfigMap %s", caCertNN)
		require.Containsf(t, caConfigMap, "ca.crt", "ca.crt not found in ConfigMap %s", caCertNN)

		t.Run("Terminated TLS request should reach EndpointSelector XBackend pods over plaintext TCP", func(t *testing.T) {
			tcp.MakeTCPRequestAndExpectEventuallyValidResponse(t, suite.TimeoutConfig, gwAddr, []byte(caConfigMap["ca.crt"]), serverStr, true, tcp.ExpectedResponse{
				BackendIsTLS: false,
				Backend:      "xbackend-tls-terminate-echo",
				Namespace:    ns,
			})
		})
	},
}
