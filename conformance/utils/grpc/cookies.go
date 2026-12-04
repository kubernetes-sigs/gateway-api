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

// AwaitGRPCResponseCookies drives AwaitConvergence until a gRPC response carries
// at least one set-cookie header, then returns ALL cookies and the backend pod name.
// Callers should use httputils.FindCookieByName to identify the session persistence
// cookie by its configured name.
func AwaitGRPCResponseCookies(t *testing.T, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration) ([]*httputils.CookieInfo, string) {
	t.Helper()
	var cookies []*httputils.CookieInfo
	var pod string
	httputils.AwaitConvergence(t, timeoutConfig, func(elapsed time.Duration) bool {
		c := &DefaultClient{}
		defer c.Close()
		resp, err := c.SendRPC(t, gwAddr, req, requestTimeout)
		if err != nil {
			tlog.Logf(t, "RPC failed: %v (after %v)", err, elapsed)
			return false
		}
		if resp.Code != codes.OK {
			tlog.Logf(t, "RPC returned non-OK status %s (after %v)", resp.Code, elapsed)
			return false
		}
		h := make(nethttp.Header)
		for k, v := range *resp.Headers {
			h[nethttp.CanonicalHeaderKey(k)] = v
		}
		cs, err := httputils.ExtractResponseCookies(h)
		if err != nil {
			tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
			return false
		}
		cookies = cs
		if resp.Response != nil &&
			resp.Response.GetAssertions() != nil &&
			resp.Response.GetAssertions().GetContext() != nil {
			pod = resp.Response.GetAssertions().GetContext().GetPod()
		}
		tlog.Logf(t, "session established: %d cookie(s) pod=%s", len(cs), pod)
		return true
	})
	return cookies, pod
}

// AwaitGRPCResponseCookie is a convenience wrapper around AwaitGRPCResponseCookies
// for callers that use a known cookie name configured via cookie.name on the XBackend.
func AwaitGRPCResponseCookie(t *testing.T, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration, name string) (*httputils.CookieInfo, string) {
	t.Helper()
	cookies, pod := AwaitGRPCResponseCookies(t, timeoutConfig, gwAddr, req, requestTimeout)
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
func MustFindStickyGRPCCookie(t *testing.T, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration, nProbes int) (*httputils.CookieInfo, string) {
	t.Helper()
	cookies, firstPod := AwaitGRPCResponseCookies(t, timeoutConfig, gwAddr, req, requestTimeout)
	cookie := FindStickyGRPCCookie(t, gwAddr, req, cookies, firstPod, requestTimeout, nProbes)
	if cookie == nil {
		t.Fatal("none of the response cookies produced endpoint pinning")
	}
	return cookie, firstPod
}

// AssertGRPCStickyRequests sends count requests using stickyReq and asserts
// that every response routes to firstPod. reason describes what session
// mechanism is under test (e.g. "session cookie", "session header").
func AssertGRPCStickyRequests(t *testing.T, gwAddr string, stickyReq ExpectedResponse, firstPod, reason string, count int, requestTimeout time.Duration) {
	t.Helper()
	for i := 0; i < count; i++ {
		cl := &DefaultClient{}
		resp, err := cl.SendRPC(t, gwAddr, stickyReq, requestTimeout)
		cl.Close()
		if err != nil {
			t.Errorf("sticky request %d failed: %v", i+1, err)
			continue
		}
		pod := PodFromResponse(resp)
		if pod == "" {
			t.Errorf("sticky request %d: empty response assertions", i+1)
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
func FindStickyGRPCCookie(t *testing.T, gwAddr string, baseReq ExpectedResponse, candidates []*httputils.CookieInfo, targetPod string, requestTimeout time.Duration, nProbes int) *httputils.CookieInfo {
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
			cl := &DefaultClient{}
			resp, err := cl.SendRPC(t, gwAddr, probeReq, requestTimeout)
			cl.Close()
			if err != nil ||
				resp.Response == nil ||
				resp.Response.GetAssertions() == nil ||
				resp.Response.GetAssertions().GetContext() == nil ||
				resp.Response.GetAssertions().GetContext().GetPod() != targetPod {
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
