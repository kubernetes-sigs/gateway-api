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
	"fmt"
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
	"sigs.k8s.io/gateway-api/conformance/utils/weight"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func init() {
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceTrafficSplittingHTTPRoute)
}

var XBackendSessionPersistenceTrafficSplittingHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceTrafficSplittingHTTPRoute",
	Description: "An HTTPRoute with two weighted XBackends (70/30) maintains the weight distribution even when requests carry session cookies; session persistence then pins each session to a specific endpoint within its own backend without overriding traffic splitting",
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
		gwNN := types.NamespacedName{Name: confsuite.SameNamespaceGatewayName, Namespace: ns}
		gwAddr := kubernetes.GatewayAndHTTPRoutesMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, kubernetes.NewGatewayRef(gwNN), routeNN)
		kubernetes.HTTPRouteMustHaveResolvedRefsConditionsTrue(t, suite.Client, suite.TimeoutConfig, routeNN, gwNN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendV1NN)
		kubernetes.XBackendMustBeAccepted(t, suite.Client, suite.TimeoutConfig, suite.ControllerName, backendV2NN)

		cookielessReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-traffic-split",
			},
			Headers: map[string][]string{},
		}

		// Phase 1: establish one session per backend by sending cookieless requests
		// until the gateway has assigned sessions from both infra-backend-v1 and
		// infra-backend-v2. The explicit cookie.name in the manifest guarantees
		// distinct names (session-split-v1 / session-split-v2), so the client can
		// carry both simultaneously without a naming collision.
		var (
			cookieV1 *httputils.CookieInfo
			cookieV2 *httputils.CookieInfo
			podV1    string
			podV2    string
		)
		httputils.AwaitConvergence(t, suite.TimeoutConfig, func(elapsed time.Duration) bool {
			cReq, cRes, err := suite.RoundTripper.CaptureRoundTrip(cookielessReq)
			if err != nil {
				tlog.Logf(t, "request failed: %v (after %v)", err, elapsed)
				return false
			}
			if cRes.StatusCode != 200 {
				tlog.Logf(t, "expected status 200, got %d (after %v)", cRes.StatusCode, elapsed)
				return false
			}
			cs, err := httputils.ExtractResponseCookies(http.Header(cRes.Headers))
			if err != nil {
				tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
				return false
			}
			switch {
			case strings.HasPrefix(cReq.Pod, confsuite.InfraBackendServiceNameV1) && cookieV1 == nil:
				if c := httputils.FindCookieByName(cs, "session-split-v1"); c != nil {
					cookieV1 = c
					podV1 = cReq.Pod
					tlog.Logf(t, "v1 session: pod=%s cookie=%s", podV1, c.Name+"="+c.Value)
				}
			case strings.HasPrefix(cReq.Pod, confsuite.InfraBackendServiceNameV2) && cookieV2 == nil:
				if c := httputils.FindCookieByName(cs, "session-split-v2"); c != nil {
					cookieV2 = c
					podV2 = cReq.Pod
					tlog.Logf(t, "v2 session: pod=%s cookie=%s", podV2, c.Name+"="+c.Value)
				}
			}
			return cookieV1 != nil && cookieV2 != nil
		})

		if cookieV1 == nil {
			t.Fatal("timed out before establishing a session with infra-backend-v1")
		}
		if cookieV2 == nil {
			t.Fatal("timed out before establishing a session with infra-backend-v2")
		}
		cookieV1.AssertSessionAttributes(t)
		cookieV2.AssertSessionAttributes(t)

		// Phase 2+3: send 500 requests carrying both session cookies simultaneously.
		// AssertStickyWeightedDistribution verifies that traffic is still
		// distributed 70/30 (session persistence MUST NOT override traffic
		// splitting) and that all requests reaching a given backend pin to the
		// same pod (session persistence within the backend is honoured).
		bothCookies := cookieV1.Name + "=" + cookieV1.Value + "; " +
			cookieV2.Name + "=" + cookieV2.Value

		bothReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-traffic-split",
			},
			Headers: map[string][]string{
				"Cookie": {bothCookies},
			},
		}

		weight.AssertStickyWeightedDistribution(t,
			func() (string, error) {
				cReq, cRes, err := suite.RoundTripper.CaptureRoundTrip(bothReq)
				if err != nil {
					return "", fmt.Errorf("roundtrip failed: %w", err)
				}
				if cRes.StatusCode != 200 {
					return "", fmt.Errorf("expected status 200, got %d", cRes.StatusCode)
				}
				if cReq.Pod == "" {
					return "", fmt.Errorf("empty pod identity")
				}
				return cReq.Pod, nil
			},
			map[string]float64{
				confsuite.InfraBackendServiceNameV1: 0.7,
				confsuite.InfraBackendServiceNameV2: 0.3,
			},
			map[string]string{
				confsuite.InfraBackendServiceNameV1: podV1,
				confsuite.InfraBackendServiceNameV2: podV2,
			},
		)
	},
}
