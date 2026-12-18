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
	"net/url"
	"testing"

	"k8s.io/apimachinery/pkg/types"

	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	"sigs.k8s.io/gateway-api/conformance/utils/roundtripper"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, BackendSessionPersistenceCookiePathHTTPRoute)
}

// expectedCookiePath matches the cookie.path configured in the manifest.
const expectedCookiePath = "/backend-session-persistence-cookie-path"

var BackendSessionPersistenceCookiePathHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "BackendSessionPersistenceCookiePathHTTPRoute",
	Description: "An HTTPRoute referencing a Backend with a configurable cookie Path sets the Path attribute on the Set-Cookie header to the configured value",
	Manifests:   []string{"tests/backend-session-persistence-cookie-path-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceCookiePath,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		const resourceName = "backend-session-persistence-cookie-path"
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: resourceName, Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.BackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, types.NamespacedName{Name: resourceName, Namespace: ns})

		req := roundtripper.Request{
			T:       t,
			Method:  "GET",
			URL:     url.URL{Scheme: "http", Host: httputils.CalculateHost(t, gwAddr, "http"), Path: expectedCookiePath},
			Headers: map[string][]string{},
		}

		cookie, _ := httputils.MustFindStickyHTTPCookie(t, suite.TimeoutConfig, suite.RoundTripper, req, 20)

		if cookie.Path != expectedCookiePath {
			t.Errorf("expected cookie Path=%q, got %q", expectedCookiePath, cookie.Path)
		}
	},
}
