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

// sessionAbsoluteTimeout and waitAfterTimeout match the absoluteTimeout
// configured in the abs-timeout manifests. Shared with the GRPCRoute variant.
const (
	sessionAbsoluteTimeout = 30 * time.Second
	waitAfterTimeout       = 45 * time.Second
)

var XBackendSessionPersistenceSessionCookieAbsoluteTimeoutHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceSessionCookieAbsoluteTimeoutHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with a Session cookie and absoluteTimeout (30s) issues a new session cookie once the timeout has elapsed",
	Manifests:   []string{"tests/xbackend-session-persistence-session-cookie-absolute-timeout-httproute.yaml"},
	Provisional: true,
	Slow:        true,
	Parallel:    true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
		features.SupportBackendSessionPersistenceSessionCookieAbsoluteTimeout,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-cookie-abs-timeout", Namespace: ns}
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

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

		firstCookies, firstPod := httputils.AwaitHTTPResponseCookies(t, suite.TimeoutConfig, suite.RoundTripper, req)
		firstCookie := httputils.FindStickyHTTPCookie(t, suite.RoundTripper, req, firstCookies, firstPod, 20)
		if firstCookie == nil {
			t.Fatal("none of the response cookies produced endpoint pinning")
		}
		httputils.AssertSessionAttributes(t, firstCookie)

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

		newCookie, _ := httputils.AwaitHTTPResponseCookie(t, suite.TimeoutConfig, suite.RoundTripper, expiredCookieReq, firstCookie.Name)
		if newCookie == nil {
			t.Fatalf("no cookie named %q found after absoluteTimeout; gateway may not have issued a new session", firstCookie.Name)
		}

		if newCookie.Value == firstCookie.Value {
			t.Errorf("expected a new session cookie after absoluteTimeout, but got the same value %q", firstCookie.Value)
		}
		httputils.AssertSessionAttributes(t, newCookie)
	},
}
