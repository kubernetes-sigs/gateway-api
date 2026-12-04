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
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute)
}

// absoluteTimeoutSeconds is the absoluteTimeout configured in the manifest (5m = 300s).
// Also referenced by xbackend-session-persistence-cookie-permanent-lifetime-grpcroute.go.
const absoluteTimeoutSeconds int64 = 5 * 60

// absoluteTimeoutToleranceSeconds is the ±tolerance for Max-Age/Expires comparisons.
const absoluteTimeoutToleranceSeconds int64 = 60

var XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceCookiePermanentLifetimeHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with Permanent cookie lifetime sets a cookie with an Expires or Max-Age attribute whose value corresponds to the configured absoluteTimeout (5m = 300s, tolerance 60s)",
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
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendNN)

		req := roundtripper.Request{
			T:       t,
			Method:  "GET",
			URL:     url.URL{Scheme: "http", Host: httputils.CalculateHost(t, gwAddr, "http"), Path: "/xbackend-session-persistence-cookie-permanent"},
			Headers: map[string][]string{},
		}

		cookie, _ := httputils.MustFindStickyHTTPCookie(t, suite.TimeoutConfig, suite.RoundTripper, req, 20)
		cookie.AssertCookieExpiryInRange(t, absoluteTimeoutSeconds, absoluteTimeoutToleranceSeconds)
		if p, ok := cookie.Attributes["path"]; !ok || p != "/" {
			t.Errorf("permanent cookie must have Path=/, got attributes: %v", cookie.Attributes)
		}
	},
}
