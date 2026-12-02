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

	httputils "sigs.k8s.io/gateway-api/conformance/utils/http"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
	"sigs.k8s.io/gateway-api/conformance/utils/tlog"
)

// AwaitGRPCResponseCookie drives AwaitConvergence until a gRPC response carries
// a set-cookie header, then returns the parsed cookie and the backend pod name.
// If the response does not carry pod assertions the pod is returned as "".
func AwaitGRPCResponseCookie(t *testing.T, timeoutConfig config.TimeoutConfig, gwAddr string, req ExpectedResponse, requestTimeout time.Duration) (*httputils.CookieInfo, string) {
	t.Helper()
	var cookie *httputils.CookieInfo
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
		ci, err := httputils.ExtractResponseCookie(h)
		if err != nil {
			tlog.Logf(t, "no session cookie in response (after %v): %v", elapsed, err)
			return false
		}
		cookie = ci
		if resp.Response != nil &&
			resp.Response.GetAssertions() != nil &&
			resp.Response.GetAssertions().GetContext() != nil {
			pod = resp.Response.GetAssertions().GetContext().GetPod()
		}
		return true
	})
	return cookie, pod
}
