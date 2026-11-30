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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute)
}

// absoluteTimeoutSeconds is the absoluteTimeout configured in the manifest (5m = 300s).
const absoluteTimeoutSeconds = 5 * 60

// absoluteTimeoutToleranceSeconds is the clock-skew/propagation tolerance for
// comparing Max-Age or Expires values against the configured absoluteTimeout.
const absoluteTimeoutToleranceSeconds = 60

var XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with Permanent cookie lifetime sets a cookie with an Expires or Max-Age attribute whose value corresponds to the configured absoluteTimeout (5m ≈ 300s, ±60s)",
	Manifests:   []string{"tests/xbackend-session-persistence-cookie-permanent-lifetime-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-permanent", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-permanent", Namespace: ns}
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
				Path:   "/xbackend-session-persistence-cookie-permanent",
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

		tolerance := time.Duration(absoluteTimeoutToleranceSeconds) * time.Second

		if maxAge, ok := cookie.GetMaxAge(); ok {
			lo := int64(absoluteTimeoutSeconds - absoluteTimeoutToleranceSeconds)
			hi := int64(absoluteTimeoutSeconds + absoluteTimeoutToleranceSeconds)
			if maxAge < lo || maxAge > hi {
				t.Errorf("Max-Age must be ~%d (±%d), got %d", absoluteTimeoutSeconds, absoluteTimeoutToleranceSeconds, maxAge)
			}
			return
		}

		if expires, ok := cookie.GetExpires(); ok {
			now := time.Now()
			lo := now.Add(time.Duration(absoluteTimeoutSeconds)*time.Second - tolerance)
			hi := now.Add(time.Duration(absoluteTimeoutSeconds)*time.Second + tolerance)
			if expires.Before(lo) || expires.After(hi) {
				t.Errorf("Expires must be within %v of now+%ds, got %v", tolerance, absoluteTimeoutSeconds, expires)
			}
			return
		}

		t.Errorf("permanent cookie must have a Max-Age or Expires attribute, got attributes: %v", cookie.Attributes)
	},
}
