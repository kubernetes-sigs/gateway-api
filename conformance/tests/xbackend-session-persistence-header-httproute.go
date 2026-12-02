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
	ConformanceTests = append(ConformanceTests, XBackendSessionPersistenceHeaderHTTPRoute)
}

// sessionHeaderName matches the header.name configured in the manifest.
const sessionHeaderName = "x-session-id"

var XBackendSessionPersistenceHeaderHTTPRoute = confsuite.ConformanceTest{
	ShortName:   "XBackendSessionPersistenceHeaderHTTPRoute",
	Description: "An HTTPRoute referencing an XBackend with header-based session persistence injects a session identity header and routes all subsequent requests carrying that header to the same backend pod",
	Manifests:   []string{"tests/xbackend-session-persistence-header-httproute.yaml"},
	Provisional: true,
	Features: []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportBackend,
		features.SupportBackendSessionPersistenceHeader,
	},
	Test: func(t *testing.T, suite *confsuite.ConformanceTestSuite) {
		ns := confsuite.InfrastructureNamespace
		routeNN := types.NamespacedName{Name: "xbackend-session-persistence-header", Namespace: ns}
		backendNN := types.NamespacedName{Name: "xbackend-session-persistence-header", Namespace: ns}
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
				Path:   "/xbackend-session-persistence-header",
			},
			Headers: map[string][]string{},
		}

		var sessionID string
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
			vals := http.Header(cRes.Headers).Values(sessionHeaderName)
			if len(vals) == 0 {
				tlog.Logf(t, "no %q header in response (after %v)", sessionHeaderName, elapsed)
				return false
			}
			sessionID = vals[0]
			firstPod = cReq.Pod
			tlog.Logf(t, "session established: %s=%q pod=%s", sessionHeaderName, sessionID, firstPod)
			return true
		})

		stickyReq := roundtripper.Request{
			T:      t,
			Method: "GET",
			URL: url.URL{
				Scheme: "http",
				Host:   httputils.CalculateHost(t, gwAddr, "http"),
				Path:   "/xbackend-session-persistence-header",
			},
			Headers: map[string][]string{
				sessionHeaderName: {sessionID},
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
				t.Errorf("sticky request %d: expected pod %q, got %q (session header not honored)", i+1, firstPod, cReq.Pod)
			}
		}
	},
}
