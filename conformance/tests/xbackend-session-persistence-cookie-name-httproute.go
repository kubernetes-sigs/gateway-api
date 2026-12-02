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
	"net/url"
	"testing"

	"k8s.io/apimachinery/pkg/types"

	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/kubernetes"
	"sigs.k8s.io/gateway-api/conformance/utils/roundtripper"
	confsuite "sigs.k8s.io/gateway-api/conformance/utils/suite"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookieNameHTTPRoute)
}

// configuredCookieName matches the cookie.name set in the manifest.
const configuredCookieName = "my-session"

var XBackendSessionPersistenceCookieNameHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookieNameHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with cookie.name configured uses that exact name in the Set-Cookie header and routes all subsequent requests carrying that cookie to the same backend pod",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-name-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-name", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-name", Namespace: ns}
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
				Path:   "/xbackend-session-persistence-cookie-name",
			},
			Headers: map[string][]string{},
		}

		cookie, firstPod := httputils.AwaitHTTPResponseCookie(t, suite.TimeoutConfig, suite.RoundTripper, req)

		if cookie.Name != configuredCookieName {
			t.Errorf("expected cookie name %q, got %q", configuredCookieName, cookie.Name)
		}
		cookie.AssertSessionAttributes(t)

		stickyReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-cookie-name",
			},
			Headers: map[string][]string{
				"Cookie": {cookie.Name + "=" + cookie.Value},
			},
		}
		for i := 0; i < 50; i++ {
			cReq, _, err := suite.RoundTripper.CaptureRoundTrip(stickyReq)
			if err != nil {
				t.Errorf("sticky request %d failed: %v", i+1, err)
				continue
			}
			tlog.Logf(t, "sticky request %d: pod=%s", i+1, cReq.Pod)
			if cReq.Pod != firstPod {
				t.Errorf("sticky request %d: expected pod %q, got %q (session cookie not honored)", i+1, firstPod, cReq.Pod)
			}
		}
	},
}
