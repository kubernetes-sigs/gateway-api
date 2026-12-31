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

package roundtripper

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

func TestHTTP2Transports(t *testing.T) {
	for _, protocol := range []string{H2Protocol, H2CPriorKnowledgeProtocol} {
		t.Run(protocol, func(t *testing.T) {
			closed := make(chan struct{}, 1)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateClosed {
					closed <- struct{}{}
				}
			}

			request := Request{T: t, Protocol: protocol}
			if protocol == H2Protocol {
				server.EnableHTTP2 = true
				server.StartTLS()
				request.ServerName = "example.com"
				request.ServerCertificate = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
			} else {
				server.Config.Protocols = new(http.Protocols)
				server.Config.Protocols.SetUnencryptedHTTP2(true)
				server.Start()
			}
			defer server.Close()

			serverURL, err := url.Parse(server.URL)
			require.NoError(t, err)
			request.URL = *serverURL

			dialed := false
			roundTripper := &DefaultRoundTripper{
				TimeoutConfig: config.TimeoutConfig{RequestTimeout: 5 * time.Second},
				CustomDialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					dialed = true
					return (&net.Dialer{}).DialContext(ctx, network, address)
				},
			}

			_, response, err := roundTripper.CaptureRoundTrip(request)
			require.NoError(t, err)
			assert.Equal(t, "HTTP/2.0", response.Protocol)
			assert.True(t, dialed, "CustomDialContext was not used")

			select {
			case <-closed:
			case <-time.After(5 * time.Second):
				t.Error("connection was not closed after the request")
			}
		})
	}
}
