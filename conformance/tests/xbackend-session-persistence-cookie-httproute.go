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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookieHTTPRoute)
}

var XBackendSessionPersistenceCookieHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookieHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with cookie-based session persistence sets a session cookie (no Expires or Max-Age) and routes all subsequent requests carrying that cookie to the same backend pod",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie", Namespace: ns}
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
				Path:   "/xbackend-session-persistence-cookie",
			},
			Headers: map[string][]string{},
		}

		var cookie *httputils.CookieInfo
		var firstPod string
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			cReq, cRes, err := suite.RoundTripper.CaptureRoundTrip(req)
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
			firstPod = cReq.Pod
			tlog.Logf(t, "session established: Set-Cookie=%q pod=%s attributes=%v", cRes.Headers["Set-Cookie"], firstPod, cookie.Attributes)
			return true
		})

		if cookie.HasAttribute("Expires") {
			t.Errorf("session cookie must not have an Expires attribute, got attributes: %v", cookie.Attributes)
		}
		if cookie.HasAttribute("Max-Age") {
			t.Errorf("session cookie must not have a Max-Age attribute, got attributes: %v", cookie.Attributes)
		}

		stickyReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-cookie",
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
