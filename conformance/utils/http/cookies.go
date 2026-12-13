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

package http //nolint:revive

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"sigs.k8s.io/gateway-api/conformance/utils/config"
	"sigs.k8s.io/gateway-api/conformance/utils/roundtripper"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
)

// ExtractResponseCookies parses ALL Set-Cookie headers from h and returns every
// cookie. Returns an error only when no cookies are present.
func ExtractResponseCookies(h http.Header) ([]*http.Cookie, error) {
	cookies := (&http.Response{Header: h}).Cookies()
	if len(cookies) == 0 {
		return nil, fmt.Errorf("no Set-Cookie header found in response")
	}
	return cookies, nil
}

// FindCookieByName returns the first cookie with the given name, or nil.
func FindCookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// FindStickyHTTPCookie probes each candidate cookie with nProbes requests and
// returns the first one for which all probes route to targetPod, confirming
// it as the session cookie. Returns nil if no candidate sticks.
func FindStickyHTTPCookie(t *testing.T, rt roundtripper.RoundTripper, baseReq roundtripper.Request, candidates []*http.Cookie, targetPod string, nProbes int) *http.Cookie {
	t.Helper()
	for _, c := range candidates {
		probeReq := baseReq
		headers := make(map[string][]string, len(baseReq.Headers)+1)
		for k, v := range baseReq.Headers {
			headers[k] = append([]string{}, v...)
		}
		headers["Cookie"] = []string{c.Name + "=" + c.Value}
		probeReq.Headers = headers
		sticks := true
		for i := 0; i < nProbes; i++ {
			cReq, cRes, err := rt.CaptureRoundTrip(probeReq)
			if err != nil || cRes.StatusCode != 200 || cReq.Pod == "" || cReq.Pod != targetPod {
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

// ExtractResponseCookie returns the first cookie from the response.
// Prefer ExtractResponseCookies when multiple Set-Cookie headers may be present.
func ExtractResponseCookie(h http.Header) (*http.Cookie, error) {
	cookies, err := ExtractResponseCookies(h)
	if err != nil {
		return nil, err
	}
	return cookies[0], nil
}

// AssertSessionAttributes verifies that the cookie conforms to GEP-1619 session
// cookie requirements: no Expires, no Max-Age, and Path=/.
func AssertSessionAttributes(t *testing.T, c *http.Cookie) {
	t.Helper()
	if !c.Expires.IsZero() {
		t.Errorf("session cookie must not have an Expires attribute, got %v", c.Expires)
	}
	if c.MaxAge != 0 {
		t.Errorf("session cookie must not have a Max-Age attribute, got %d", c.MaxAge)
	}
	if c.Path != "/" {
		t.Errorf("session cookie must have Path=/, got %q", c.Path)
	}
}

// AssertCookieExpiryInRange verifies that the cookie carries a Max-Age or Expires
// attribute whose value falls within [expectedSecs-toleranceSecs,
// expectedSecs+toleranceSecs]. It fails the test if neither attribute is present.
func AssertCookieExpiryInRange(t *testing.T, c *http.Cookie, expectedSecs, toleranceSecs int64) {
	t.Helper()
	lo := expectedSecs - toleranceSecs
	hi := expectedSecs + toleranceSecs

	if c.MaxAge != 0 {
		if c.MaxAge < 0 {
			t.Errorf("Max-Age must be positive for a permanent cookie, got %d", c.MaxAge)
			return
		}
		maxAge := int64(c.MaxAge)
		if maxAge < lo || maxAge > hi {
			t.Errorf("Max-Age must be between %d and %d, got %d", lo, hi, maxAge)
		}
		return
	}

	if !c.Expires.IsZero() {
		now := time.Now()
		loT := now.Add(time.Duration(lo) * time.Second)
		hiT := now.Add(time.Duration(hi) * time.Second)
		if c.Expires.Before(loT) || c.Expires.After(hiT) {
			t.Errorf("Expires must be between %v and %v, got %v", loT, hiT, c.Expires)
		}
		return
	}

	t.Errorf("permanent cookie must have a Max-Age or Expires attribute, got cookie: %v", c)
}

// AwaitHTTPResponseCookies drives AwaitConvergence until the response carries at
// least one Set-Cookie header, then returns ALL cookies and the backend pod name.
// Callers should use FindCookieByName or FindStickyHTTPCookie to identify the
// session persistence cookie.
func AwaitHTTPResponseCookies(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request) ([]*http.Cookie, string) {
	t.Helper()
	var cookies []*http.Cookie
	var pod string
	AwaitConvergence(t, timeoutConfig, func(elapsed time.Duration) bool {
		cReq, cRes, err := rt.CaptureRoundTrip(req)
		if err != nil {
			tlog.Logf(t, "request failed: %v (after %v)", err, elapsed)
			return false
		}
		if cRes.StatusCode != 200 {
			tlog.Logf(t, "expected status 200, got %d (after %v)", cRes.StatusCode, elapsed)
			return false
		}
		cs, err := ExtractResponseCookies(http.Header(cRes.Headers))
		if err != nil {
			tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
			return false
		}
		if cReq.Pod == "" {
			tlog.Logf(t, "empty pod identity in response (after %v)", elapsed)
			return false
		}
		cookies = cs
		pod = cReq.Pod
		tlog.Logf(t, "session established: %d cookie(s) pod=%s", len(cs), pod)
		return true
	})
	return cookies, pod
}

// AwaitHTTPResponseCookie is a convenience wrapper around AwaitHTTPResponseCookies
// for callers that use a known cookie name. If name is empty the first cookie is returned.
func AwaitHTTPResponseCookie(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request, name string) (*http.Cookie, string) {
	t.Helper()
	cookies, pod := AwaitHTTPResponseCookies(t, timeoutConfig, rt, req)
	if name != "" {
		if c := FindCookieByName(cookies, name); c != nil {
			return c, pod
		}
		return nil, pod
	}
	if len(cookies) > 0 {
		return cookies[0], pod
	}
	return nil, pod
}

// MustFindStickyHTTPCookie combines AwaitHTTPResponseCookies, FindStickyHTTPCookie,
// and a nil guard. It fails the test immediately if no cookie produces endpoint pinning.
func MustFindStickyHTTPCookie(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request, nProbes int) (*http.Cookie, string) {
	t.Helper()
	cookies, firstPod := AwaitHTTPResponseCookies(t, timeoutConfig, rt, req)
	cookie := FindStickyHTTPCookie(t, rt, req, cookies, firstPod, nProbes)
	if cookie == nil {
		t.Fatal("none of the response cookies produced endpoint pinning")
	}
	return cookie, firstPod
}

// AssertHTTPStickyRequests sends count requests using stickyReq and asserts
// that every response routes to firstPod. reason describes what session
// mechanism is under test (e.g. "session cookie", "session header").
func AssertHTTPStickyRequests(t *testing.T, rt roundtripper.RoundTripper, stickyReq roundtripper.Request, firstPod, reason string, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		cReq, cRes, err := rt.CaptureRoundTrip(stickyReq)
		if err != nil {
			t.Errorf("sticky request %d failed: %v", i+1, err)
			continue
		}
		if cRes.StatusCode != 200 {
			t.Errorf("sticky request %d: expected status 200, got %d", i+1, cRes.StatusCode)
			continue
		}
		if cReq.Pod == "" {
			t.Errorf("sticky request %d: empty pod identity", i+1)
			continue
		}
		tlog.Logf(t, "sticky request %d: pod=%s", i+1, cReq.Pod)
		if cReq.Pod != firstPod {
			t.Errorf("sticky request %d: expected pod %q, got %q (%s not honored)", i+1, firstPod, cReq.Pod, reason)
		}
	}
}
