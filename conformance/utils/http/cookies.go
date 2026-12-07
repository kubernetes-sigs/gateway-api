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

package http //nolint:revive

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/gateway-api/conformance/utils/config"
	"sigs.k8s.io/gateway-api/conformance/utils/roundtripper"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
)

// CookieInfo holds the parsed name, value, and attributes of a Set-Cookie header.
type CookieInfo struct {
	Name       string
	Value      string
	Attributes map[string]string
}

// parseSingleCookie parses one raw Set-Cookie value into a CookieInfo.
func parseSingleCookie(raw string) (*CookieInfo, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty Set-Cookie value")
	}

	parts := strings.Split(raw, ";")

	// First part is cookie-name=value.
	pair := strings.TrimSpace(parts[0])
	nv := strings.SplitN(pair, "=", 2)
	if len(nv) != 2 {
		return nil, fmt.Errorf("malformed Set-Cookie (no name=value): %q", raw)
	}

	name := strings.TrimSpace(nv[0])
	value := strings.TrimSpace(nv[1])
	if name == "" || value == "" {
		return nil, fmt.Errorf("malformed Set-Cookie (empty name or value): %q", raw)
	}

	attrs := make(map[string]string)
	for _, p := range parts[1:] {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		kv := strings.SplitN(p, "=", 2)
		key := strings.ToLower(strings.TrimSpace(kv[0]))
		val := ""
		if len(kv) == 2 {
			val = strings.TrimSpace(kv[1])
		}
		attrs[key] = val
	}

	return &CookieInfo{Name: name, Value: value, Attributes: attrs}, nil
}

// ExtractResponseCookies parses ALL Set-Cookie headers from the response and
// returns every cookie. Malformed individual values are skipped. Returns an
// error only when no Set-Cookie headers are present at all.
func ExtractResponseCookies(h http.Header) ([]*CookieInfo, error) {
	values := h.Values("Set-Cookie")
	if len(values) == 0 {
		return nil, fmt.Errorf("no Set-Cookie header found in response")
	}
	var cookies []*CookieInfo
	for _, raw := range values {
		c, err := parseSingleCookie(raw)
		if err != nil {
			continue
		}
		cookies = append(cookies, c)
	}
	if len(cookies) == 0 {
		return nil, fmt.Errorf("no valid cookies in Set-Cookie headers")
	}
	return cookies, nil
}

// FindCookieByName returns the first cookie with the given name, or nil.
func FindCookieByName(cookies []*CookieInfo, name string) *CookieInfo {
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
func FindStickyHTTPCookie(t *testing.T, rt roundtripper.RoundTripper, baseReq roundtripper.Request, candidates []*CookieInfo, targetPod string, nProbes int) *CookieInfo {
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
func ExtractResponseCookie(h http.Header) (*CookieInfo, error) {
	cookies, err := ExtractResponseCookies(h)
	if err != nil {
		return nil, err
	}
	return cookies[0], nil
}

// HasAttribute reports whether the cookie has the given attribute (case-insensitive).
func (c *CookieInfo) HasAttribute(attr string) bool {
	_, ok := c.Attributes[strings.ToLower(attr)]
	return ok
}

// GetMaxAge returns the Max-Age value in seconds if the attribute is present
// and parseable. The second return value reports whether the attribute was found.
func (c *CookieInfo) GetMaxAge() (int64, bool) {
	v, ok := c.Attributes["max-age"]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// GetExpires returns the parsed Expires time if the attribute is present and
// parseable as an HTTP date. The second return value reports whether the
// attribute was found and successfully parsed.
func (c *CookieInfo) GetExpires() (time.Time, bool) {
	v, ok := c.Attributes["expires"]
	if !ok {
		return time.Time{}, false
	}
	t, err := http.ParseTime(v)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// AssertSessionAttributes verifies that the cookie conforms to GEP-1619 session
// cookie requirements: no Expires attribute, no Max-Age attribute, and Path=/.
func (c *CookieInfo) AssertSessionAttributes(t *testing.T) {
	t.Helper()
	if c.HasAttribute("Expires") {
		t.Errorf("session cookie must not have an Expires attribute, got attributes: %v", c.Attributes)
	}
	if c.HasAttribute("Max-Age") {
		t.Errorf("session cookie must not have a Max-Age attribute, got attributes: %v", c.Attributes)
	}
	if p, ok := c.Attributes["path"]; !ok || p != "/" {
		t.Errorf("session cookie must have Path=/, got attributes: %v", c.Attributes)
	}
}

// AssertCookieExpiryInRange verifies that the cookie carries a Max-Age or Expires
// attribute whose value falls within [expectedSecs-toleranceSecs,
// expectedSecs+toleranceSecs]. It fails the test if neither attribute is present.
func (c *CookieInfo) AssertCookieExpiryInRange(t *testing.T, expectedSecs, toleranceSecs int64) {
	t.Helper()
	lo := expectedSecs - toleranceSecs
	hi := expectedSecs + toleranceSecs

	if maxAge, ok := c.GetMaxAge(); ok {
		if maxAge < lo || maxAge > hi {
			t.Errorf("Max-Age must be between %d and %d, got %d", lo, hi, maxAge)
		}
		return
	}

	if expires, ok := c.GetExpires(); ok {
		now := time.Now()
		loT := now.Add(time.Duration(lo) * time.Second)
		hiT := now.Add(time.Duration(hi) * time.Second)
		if expires.Before(loT) || expires.After(hiT) {
			t.Errorf("Expires must be between %v and %v, got %v", loT, hiT, expires)
		}
		return
	}

	t.Errorf("permanent cookie must have a Max-Age or Expires attribute, got attributes: %v", c.Attributes)
}

// AwaitHTTPResponseCookies drives AwaitConvergence until the response carries at
// least one Set-Cookie header, then returns ALL cookies and the backend pod name.
// Callers should use FindCookieByName or FindStickyHTTPCookie to identify which
// cookie is the session persistence cookie.
func AwaitHTTPResponseCookies(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request) ([]*CookieInfo, string) {
	t.Helper()
	var cookies []*CookieInfo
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
// for callers that use a known cookie name and only need the named cookie.
// name is the cookie.name configured on the XBackend; if empty the first cookie is returned.
func AwaitHTTPResponseCookie(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request, name string) (*CookieInfo, string) {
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
// and a nil guard into a single call. It fails the test immediately if no cookie
// in the response produces endpoint pinning.
func MustFindStickyHTTPCookie(t *testing.T, timeoutConfig config.TimeoutConfig, rt roundtripper.RoundTripper, req roundtripper.Request, nProbes int) (*CookieInfo, string) {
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
		cReq, _, err := rt.CaptureRoundTrip(stickyReq)
		if err != nil {
			t.Errorf("sticky request %d failed: %v", i+1, err)
			continue
		}
		tlog.Logf(t, "sticky request %d: pod=%s", i+1, cReq.Pod)
		if cReq.Pod != firstPod {
			t.Errorf("sticky request %d: expected pod %q, got %q (%s not honored)", i+1, firstPod, cReq.Pod, reason)
		}
	}
}
