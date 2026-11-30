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
	"net/url"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"

	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	"sigs.k8s.io/gateway-api/conformance/utils/roundtripper"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookiePathHTTPRoute)
}

// expectedCookiePath matches the cookie.path configured in the manifest.
const expectedCookiePath = "/xbackend-session-persistence-cookie-path"

var XBackendSessionPersistenceCookiePathHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookiePathHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with a configurable cookie Path sets the Path attribute on the Set-Cookie header to the configured value",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-path-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceCookiePath,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-path", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-path", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, backendNN)

		req := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-cookie-path",
			},
			Headers: map[string][]string{},
		}

		var cookie *httputils.CookieInfo
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			_, cRes, err := suite.RoundTripper.CaptureRoundTrip(req)
			if err != nil {
				tlog.Logf(t, "request failed: %v (after %v)", err, elapsed)
				return false
			}
			if cRes.StatusCode != 200 {
				tlog.Logf(t, "expected status 200, got %d (after %v)", cRes.StatusCode, elapsed)
				return false
			}
			c, err := httputils.ExtractResponseCookie(http.Header(cRes.Headers))
			if err != nil {
				tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
				return false
			}
			cookie = c
			tlog.Logf(t, "received Set-Cookie: %q attributes=%v", cRes.Headers["Set-Cookie"], cookie.Attributes)
			return true
		})

		pathVal, ok := cookie.Attributes["path"]
		if !ok {
			t.Errorf("session cookie must have a Path attribute, got attributes: %v", cookie.Attributes)
			return
		}
		if !strings.EqualFold(pathVal, expectedCookiePath) {
			t.Errorf("expected cookie Path=%q, got %q", expectedCookiePath, pathVal)
		}
	},
}
