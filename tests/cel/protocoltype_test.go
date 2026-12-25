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

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func TestProtocolTypeCaseInsensitive(t *testing.T) {
	tlsConfig := &gatewayv1.ListenerTLSConfig{Mode: new(gatewayv1.TLSModePassthrough)}
	terminatedTLS := &gatewayv1.ListenerTLSConfig{
		Mode:            new(gatewayv1.TLSModeTerminate),
		CertificateRefs: []gatewayv1.SecretObjectReference{{Name: "example"}},
	}
	listener := func(name gatewayv1.SectionName, protocol gatewayv1.ProtocolType, port gatewayv1.PortNumber, hostname *gatewayv1.Hostname, tls *gatewayv1.ListenerTLSConfig) gatewayv1.Listener {
		return gatewayv1.Listener{Name: name, Protocol: protocol, Port: port, Hostname: hostname, TLS: tls}
	}

	// The same scenarios exercise the real API validation for both resources.
	objectMeta := metav1.ObjectMeta{Name: "protocol-case", Namespace: metav1.NamespaceDefault}
	resources := []struct {
		name      string
		newObject func([]gatewayv1.Listener) client.Object
	}{
		{"Gateway", func(listeners []gatewayv1.Listener) client.Object {
			return &gatewayv1.Gateway{
				ObjectMeta: objectMeta,
				Spec:       gatewayv1.GatewaySpec{GatewayClassName: "example", Listeners: listeners},
			}
		}},
		{"ListenerSet", func(listeners []gatewayv1.Listener) client.Object {
			entries := make([]gatewayv1.ListenerEntry, 0, len(listeners))
			for _, l := range listeners {
				entries = append(entries, gatewayv1.ListenerEntry{
					Name: l.Name, Port: l.Port, Protocol: l.Protocol, Hostname: l.Hostname, TLS: l.TLS,
				})
			}
			return &gatewayv1.ListenerSet{
				ObjectMeta: objectMeta,
				Spec: gatewayv1.ListenerSetSpec{
					ParentRef: gatewayv1.ParentGatewayReference{Kind: new(gatewayv1.Kind("Gateway")), Name: "example"},
					Listeners: entries,
				},
			}
		}},
	}

	testCases := []struct {
		name      string
		listeners []gatewayv1.Listener
		wantError string
	}{
		{"lowercase-http-with-tls", []gatewayv1.Listener{listener("first", "http", 80, nil, tlsConfig)}, "tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		{"mixed-case-http-with-tls", []gatewayv1.Listener{listener("first", "hTtP", 80, nil, tlsConfig)}, "tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		{"lowercase-tcp-with-tls", []gatewayv1.Listener{listener("first", "tcp", 80, nil, tlsConfig)}, "tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		{"mixed-case-udp-with-tls", []gatewayv1.Listener{listener("first", "uDp", 80, nil, tlsConfig)}, "tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		{"mixed-case-https-passthrough", []gatewayv1.Listener{listener("first", "hTtPs", 443, nil, tlsConfig)}, "tls mode must be Terminate for protocol HTTPS"},
		{"lowercase-tls-without-mode", []gatewayv1.Listener{listener("first", "tls", 443, nil, nil)}, "tls mode must be set for protocol TLS"},
		{"lowercase-tcp-with-hostname", []gatewayv1.Listener{listener("first", "tcp", 80, new(gatewayv1.Hostname("example.com")), nil)}, "hostname must not be specified for protocols ['TCP', 'UDP']"},
		{"mixed-case-udp-with-hostname", []gatewayv1.Listener{listener("first", "uDp", 80, new(gatewayv1.Hostname("example.com")), nil)}, "hostname must not be specified for protocols ['TCP', 'UDP']"},
		{"mixed-case-duplicate-core-protocol", []gatewayv1.Listener{
			listener("first", "HTTP", 80, nil, nil),
			listener("second", "hTtP", 80, nil, nil),
		}, "Combination of port, protocol and hostname must be unique for each listener"},
		{"distinct-hostnames", []gatewayv1.Listener{
			listener("first", "HTTP", 80, new(gatewayv1.Hostname("first.example.com")), nil),
			listener("second", "http", 80, new(gatewayv1.Hostname("second.example.com")), nil),
		}, ""},
		{"distinct-ports", []gatewayv1.Listener{
			listener("first", "HTTP", 80, nil, nil),
			listener("second", "http", 81, nil, nil),
		}, ""},
		{"distinct-protocols", []gatewayv1.Listener{
			listener("first", "tcp", 80, nil, nil),
			listener("second", "UDP", 80, nil, nil),
		}, ""},
		{"valid-lowercase-and-mixed-case", []gatewayv1.Listener{
			listener("lowercase-http", "http", 80, nil, nil),
			listener("mixed-case-https", "HtTpS", 443, nil, terminatedTLS),
			listener("mixed-case-tls", "tLs", 8443, nil, tlsConfig),
			listener("lowercase-tcp", "tcp", 81, nil, nil),
			listener("mixed-case-udp", "uDp", 82, nil, nil),
		}, ""},
		{"custom-protocols-unchanged", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/foo", 80, nil, nil),
		}, ""},
		{"exact-custom-protocol-duplicate", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/Foo", 80, nil, nil),
		}, "Combination of port, protocol and hostname must be unique for each listener"},
	}
	maxListeners := make([]gatewayv1.Listener, 64)
	for i := range maxListeners {
		// Long, distinct custom names exercise the existing listener count and
		// string-length limits without making their comparison case-insensitive.
		protocol := gatewayv1.ProtocolType("example.com/" + strings.Repeat("a", 241) + fmt.Sprintf("%02d", i))
		maxListeners[i] = listener(gatewayv1.SectionName(fmt.Sprintf("listener-%d", i)), protocol, 80, nil, nil)
	}
	testCases = append(testCases, struct {
		name      string
		listeners []gatewayv1.Listener
		wantError string
	}{"maximum-listeners-and-protocol-length", maxListeners, ""})

	for _, resource := range resources {
		t.Run(resource.name, func(t *testing.T) {
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					err := k8sClient.Create(context.Background(), resource.newObject(tc.listeners), client.DryRunAll)
					if tc.wantError == "" {
						if err != nil {
							t.Fatalf("unexpected error: %v", err)
						}
					} else if err == nil || !celErrorStringMatches(err.Error(), tc.wantError) {
						t.Fatalf("got error %v, want %q", err, tc.wantError)
					}
				})
			}
		})
	}
}
