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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceSessionCookieAbsoluteTimeoutHTTPRoute)
}

var XBackendSessionPersistenceSessionCookieAbsoluteTimeoutHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceSessionCookieAbsoluteTimeoutHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with a Session cookie and absoluteTimeout (30s) issues a new session cookie once the timeout has elapsed",
	Manifests:   []string{"tests/xbackend-session-persistence-session-cookie-absolute-timeout-httproute.yaml"},
	Provisional: true,
	Slow:        true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceSessionCookieAbsoluteTimeout,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		const (
			// Must match absoluteTimeout in the manifest.
			sessionAbsoluteTimeout = 30 * time.Second
			// Wait longer than the timeout so the gateway can expire the session.
			waitAfterTimeout = 45 * time.Second
		)

		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout", Namespace: ns}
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
				Path:   "/xbackend-session-persistence-cookie-abs-timeout",
			},
			Headers: map[string][]string{},
		}

		var firstCookie *httputils.CookieInfo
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
			firstCookie = c
			tlog.Logf(t, "initial session established: Set-Cookie=%q", cRes.Headers["Set-Cookie"])
			return true
		})

		if firstCookie.HasAttribute("Expires") {
			t.Errorf("session cookie with absoluteTimeout must not have an Expires attribute, got attributes: %v", firstCookie.Attributes)
		}
		if firstCookie.HasAttribute("Max-Age") {
			t.Errorf("session cookie with absoluteTimeout must not have a Max-Age attribute, got attributes: %v", firstCookie.Attributes)
		}

		tlog.Logf(t, "waiting %v for absoluteTimeout (%v) to elapse", waitAfterTimeout, sessionAbsoluteTimeout)
		time.Sleep(waitAfterTimeout)

		expiredCookieReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-cookie-abs-timeout",
			},
			Headers: map[string][]string{
				"Cookie": {firstCookie.Name + "=" + firstCookie.Value},
			},
		}

		var newCookie *httputils.CookieInfo
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			_, cRes, err := suite.RoundTripper.CaptureRoundTrip(expiredCookieReq)
			if err != nil {
				tlog.Logf(t, "post-timeout request failed: %v (after %v)", err, elapsed)
				return false
			}
			if cRes.StatusCode != 200 {
				tlog.Logf(t, "expected status 200, got %d (after %v)", cRes.StatusCode, elapsed)
				return false
			}
			c, err := httputils.ExtractResponseCookie(http.Header(cRes.Headers))
			if err != nil {
				tlog.Logf(t, "no Set-Cookie after timeout (after %v): %v", elapsed, err)
				return false
			}
			newCookie = c
			tlog.Logf(t, "post-timeout Set-Cookie=%q", cRes.Headers["Set-Cookie"])
			return true
		})

		if newCookie.Value == firstCookie.Value {
			t.Errorf("expected a new session cookie after absoluteTimeout, but got the same value %q", firstCookie.Value)
		}
	},
}
