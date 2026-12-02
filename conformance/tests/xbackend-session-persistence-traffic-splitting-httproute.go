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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceTrafficSplittingHTTPRoute)
}

var XBackendSessionPersistenceTrafficSplittingHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceTrafficSplittingHTTPRoute",
	Description: "An HTTPRoute with two equally-weighted XBackends distributes initial traffic across both backends; session persistence then pins each session within its own backend without overriding traffic splitting",
	Manifests:   []string{"tests/xbackend-session-persistence-traffic-splitting-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceCookie,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split", Namespace: ns}
		backendV1NN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split-v1", Namespace: ns}
		backendV2NN := types.NamespacedName{Name: "xbackend-session-persistence-traffic-split-v2", Namespace: ns}
		gwNN := types.NamespacedName{Name: "same-namespace", Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, backendV1NN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, backendV2NN)

		req := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-traffic-split",
			},
			Headers: map[string][]string{},
		}

		// Send requests without a cookie until we have established a session with
		// each backend. Pod names are prefixed with their deployment name
		// (infra-backend-v1-* / infra-backend-v2-*) so we can tell them apart.
		var (
			cookieV1 *httputils.CookieInfo
			cookieV2 *httputils.CookieInfo
			podV1    string
			podV2    string
		)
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
			switch {
			case strings.HasPrefix(cReq.Pod, "infra-backend-v1") && cookieV1 == nil:
				cookieV1 = c
				podV1 = cReq.Pod
				tlog.Logf(t, "v1 session established: pod=%s Set-Cookie=%q", podV1, cRes.Headers["Set-Cookie"])
			case strings.HasPrefix(cReq.Pod, "infra-backend-v2") && cookieV2 == nil:
				cookieV2 = c
				podV2 = cReq.Pod
				tlog.Logf(t, "v2 session established: pod=%s Set-Cookie=%q", podV2, cRes.Headers["Set-Cookie"])
			}
			return cookieV1 != nil && cookieV2 != nil
		})

		if cookieV1 == nil {
			t.Fatal("timed out before establishing a session with infra-backend-v1")
		}
		if cookieV2 == nil {
			t.Fatal("timed out before establishing a session with infra-backend-v2")
		}

		// Session persistence must pin each session to its exact endpoint.
		stickyV1 := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-traffic-split",
			},
			Headers: map[string][]string{
				"Cookie": {cookieV1.Name + "=" + cookieV1.Value},
			},
		}
		for i := 0; i < 20; i++ {
			cReq, _, err := suite.RoundTripper.CaptureRoundTrip(stickyV1)
			if err != nil {
				t.Errorf("v1 sticky request %d failed: %v", i+1, err)
				continue
			}
			tlog.Logf(t, "v1 sticky request %d: pod=%s", i+1, cReq.Pod)
			if cReq.Pod != podV1 {
				t.Errorf("v1 sticky request %d: expected pod %q, got %q (session persistence not honored)", i+1, podV1, cReq.Pod)
			}
		}

		// With the v2 session cookie, every request must land on an infra-backend-v2 pod.
		stickyV2 := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-traffic-split",
			},
			Headers: map[string][]string{
				"Cookie": {cookieV2.Name + "=" + cookieV2.Value},
			},
		}
		for i := 0; i < 20; i++ {
			cReq, _, err := suite.RoundTripper.CaptureRoundTrip(stickyV2)
			if err != nil {
				t.Errorf("v2 sticky request %d failed: %v", i+1, err)
				continue
			}
			tlog.Logf(t, "v2 sticky request %d: pod=%s", i+1, cReq.Pod)
			if cReq.Pod != podV2 {
				t.Errorf("v2 sticky request %d: expected pod %q, got %q (session persistence not honored)", i+1, podV2, cReq.Pod)
			}
		}
	},
}
