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

package grpc

import (
	nethttp "net/http"
	"testing"
	"time"

	"google.golang.org/grpc/codes"

	"sigs.k8s.io/gateway-api/conformance/utils/config"
	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
)

// NewPerRequestClient returns the injected client unchanged (with a no-op
// closer), or creates a fresh DefaultClient (with its Close as the closer).
func NewPerRequestClient(injected Client) (Client, func()) {
	if injected != nil {
		return injected, func() {}
	}
	dc := &DefaultClient{}
	return dc, dc.Close
}

// AwaitGRPCResponseCookies drives AwaitConvergence until a gRPC response carries
// at least one set-cookie header, then returns ALL cookies and the backend pod name.
// Callers should use httputils.FindCookieByName to identify the session persistence
// cookie by its configured name. Pass suite.GRPCClient so that implementations
// whose Gateway is not directly dialable can still run this test.
func AwaitGRPCResponseCookies(t *testing.T, suiteClient Client, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration) ([]*nethttp.Cookie, string) {
	t.Helper()
	var cookies []*nethttp.Cookie
	var pod string
	httputils.AwaitConvergence(t, timeoutConfig, func(elapsed time.Duration) bool {
		cl, closeCl := NewPerRequestClient(suiteClient)
		resp, err := cl.SendRPC(t, gwAddr, req, requestTimeout)
		closeCl()
		if err != nil {
			tlog.Logf(t, "RPC failed: %v (after %v)", err, elapsed)
			return false
		}
		if resp.Code != codes.OK {
			tlog.Logf(t, "RPC returned non-OK status %s (after %v)", resp.Code, elapsed)
			return false
		}
		cs, err := httputils.ExtractResponseCookies(ResponseHTTPHeader(resp))
		if err != nil {
			tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
			return false
		}
		p := PodFromResponse(resp)
		if p == "" {
			tlog.Logf(t, "empty pod identity in response (after %v)", elapsed)
			return false
		}
		cookies = cs
		pod = p
		tlog.Logf(t, "session established: %d cookie(s) pod=%s", len(cs), pod)
		return true
	})
	return cookies, pod
}

// AwaitGRPCResponseCookie is a convenience wrapper around AwaitGRPCResponseCookies
// for callers that use a known cookie name configured via cookie.name on the XBackend.
func AwaitGRPCResponseCookie(t *testing.T, suiteClient Client, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration, name string) (*nethttp.Cookie, string) {
	t.Helper()
	cookies, pod := AwaitGRPCResponseCookies(t, suiteClient, timeoutConfig, gwAddr, req, requestTimeout)
	if c := httputils.FindCookieByName(cookies, name); c != nil {
		return c, pod
	}
	return nil, pod
}

// ResponseHTTPHeader converts a gRPC response's metadata headers into a
// canonical net/http.Header map, suitable for passing to cookie extraction
// helpers. gRPC sends headers in lowercase; CanonicalHeaderKey normalises them.
func ResponseHTTPHeader(resp *Response) nethttp.Header {
	h := make(nethttp.Header)
	if resp.Headers == nil {
		return h
	}
	for k, v := range *resp.Headers {
		h[nethttp.CanonicalHeaderKey(k)] = v
	}
	return h
}

// PodFromResponse returns the pod name from the gRPC echo response assertions,
// or "" if the assertions are absent.
func PodFromResponse(resp *Response) string {
	if resp.Response == nil || resp.Response.GetAssertions() == nil || resp.Response.GetAssertions().GetContext() == nil {
		return ""
	}
	return resp.Response.GetAssertions().GetContext().GetPod()
}

// MustFindStickyGRPCCookie combines AwaitGRPCResponseCookies, FindStickyGRPCCookie,
// and a nil guard. It fails the test immediately if no cookie produces pinning.
// Pass suite.GRPCClient so implementations with non-directly-dialable Gateways work.
func MustFindStickyGRPCCookie(t *testing.T, suiteClient Client, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration, nProbes int) (*nethttp.Cookie, string) {
	t.Helper()
	cookies, firstPod := AwaitGRPCResponseCookies(t, suiteClient, timeoutConfig, gwAddr, req, requestTimeout)
	cookie := FindStickyGRPCCookie(t, suiteClient, gwAddr, req, cookies, firstPod, requestTimeout, nProbes)
	if cookie == nil {
		t.Fatal("none of the response cookies produced endpoint pinning")
	}
	return cookie, firstPod
}

// AssertGRPCStickyRequests sends count requests using stickyReq and asserts
// that every response routes to firstPod. reason describes what session
// mechanism is under test (e.g. "session cookie", "session header").
// Pass suite.GRPCClient so implementations with non-directly-dialable Gateways work.
func AssertGRPCStickyRequests(t *testing.T, suiteClient Client, gwAddr string, stickyReq ExpectedResponse, firstPod, reason string, count int, requestTimeout time.Duration) {
	t.Helper()
	for i := 0; i < count; i++ {
		cl, closeCl := NewPerRequestClient(suiteClient)
		resp, err := cl.SendRPC(t, gwAddr, stickyReq, requestTimeout)
		closeCl()
		if err != nil {
			t.Errorf("sticky request %d failed: %v", i+1, err)
			continue
		}
		if resp.Code != codes.OK {
			t.Errorf("sticky request %d: expected OK, got %s", i+1, resp.Code)
			continue
		}
		pod := PodFromResponse(resp)
		if pod == "" {
			t.Errorf("sticky request %d: empty pod identity", i+1)
			continue
		}
		tlog.Logf(t, "sticky request %d: pod=%s", i+1, pod)
		if pod != firstPod {
			t.Errorf("sticky request %d: expected pod %q, got %q (%s not honored)", i+1, firstPod, pod, reason)
		}
	}
}

// FindStickyGRPCCookie probes each candidate cookie with nProbes gRPC requests and
// returns the first one for which all probes route to targetPod, confirming it as
// the session persistence cookie. Returns nil if no candidate sticks.
// Pass suite.GRPCClient so implementations with non-directly-dialable Gateways work.
func FindStickyGRPCCookie(t *testing.T, suiteClient Client, gwAddr string, baseReq ExpectedResponse, candidates []*nethttp.Cookie, targetPod string, requestTimeout time.Duration, nProbes int) *nethttp.Cookie {
	t.Helper()
	for _, c := range candidates {
		metadata := make(map[string]string)
		if baseReq.RequestMetadata != nil {
			for k, v := range baseReq.RequestMetadata.Metadata {
				metadata[k] = v
			}
		}
		metadata["cookie"] = c.Name + "=" + c.Value
		probeReq := baseReq
		probeReq.RequestMetadata = &RequestMetadata{Metadata: metadata}

		sticks := true
		for i := 0; i < nProbes; i++ {
			cl, closeCl := NewPerRequestClient(suiteClient)
			resp, err := cl.SendRPC(t, gwAddr, probeReq, requestTimeout)
			closeCl()
			pod := PodFromResponse(resp)
			if err != nil || resp.Code != codes.OK || pod == "" || pod != targetPod {
				sticks = false
				break
			}
		}
		if sticks {
			return c
		}
	}
	return nil
}
