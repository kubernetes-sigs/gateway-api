/*
Copyright 2023 The Kubernetes Authors.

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
	"time"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestValidateGateway(t *testing.T) {
	ctx := context.Background()
	baseGateway := gatewayv1.Gateway{
		Name:      "foo",
		Namespace: metav1.NamespaceDefault,
		Spec: gatewayv1.GatewaySpec{
			GatewayClassName: "foo",
			Listeners: []gatewayv1.Listener{
				{
					Name:     gatewayv1.SectionName("http"),
					Protocol: gatewayv1.HTTPProtocolType,
					Port:     gatewayv1.PortNumber(80),
				},
			},
		},
	}

	testCases := []struct {
		desc         string
		mutate       func(gw *gatewayv1.Gateway)
		mutateStatus func(gw *gatewayv1.Gateway)
		wantErrors   []string
	}{
		{
			desc: "tls config present with http protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("http"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						TLS:      &gatewayv1.ListenerTLSConfig{},
					},
				}
			},
			wantErrors: []string{"tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		},
		{
			desc: "https protocol with Passthrough tls mode",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: new(gatewayv1.TLSModeType("Passthrough")),
						},
					},
				}
			},
			wantErrors: []string{"tls mode must be Terminate for protocol HTTPS"},
		},
		{
			desc: "tls mode not set with https protocol and tls config present",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						TLS: &gatewayv1.ListenerTLSConfig{
							CertificateRefs: []gatewayv1.SecretObjectReference{
								{Name: gatewayv1.ObjectName("foo")},
							},
						},
					},
				}
			},
		},
		{
			desc: "tls config present with tcp protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tcp"),
						Protocol: gatewayv1.TCPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						TLS:      &gatewayv1.ListenerTLSConfig{},
					},
				}
			},
			wantErrors: []string{"tls must not be specified for protocols ['HTTP', 'TCP', 'UDP']"},
		},
		{
			desc: "tls config not set with https protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
					},
				}
			},
		},
		{
			desc: "tls config not set with tls protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tls"),
						Protocol: gatewayv1.TLSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
					},
				}
			},
			wantErrors: []string{"tls mode must be set for protocol TLS"},
		},
		{
			desc: "tls config not set with http protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("http"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
					},
				}
			},
		},
		{
			desc: "tls config not set with tcp protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tcp"),
						Protocol: gatewayv1.TCPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
					},
				}
			},
		},
		{
			desc: "tls config not set with udp protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("udp"),
						Protocol: gatewayv1.UDPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
					},
				}
			},
		},
		{
			desc: "hostname present with tcp protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				hostname := gatewayv1.Hostname("foo")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tcp"),
						Protocol: gatewayv1.TCPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						Hostname: &hostname,
					},
				}
			},
			wantErrors: []string{"hostname must not be specified for protocols ['TCP', 'UDP']"},
		},
		{
			desc: "hostname present with udp protocol",
			mutate: func(gw *gatewayv1.Gateway) {
				hostname := gatewayv1.Hostname("foo")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("udp"),
						Protocol: gatewayv1.UDPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
						Hostname: &hostname,
					},
				}
			},
			wantErrors: []string{"hostname must not be specified for protocols ['TCP', 'UDP']"},
		},
		{
			desc: "certificateRefs not set with HTTPS protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
						},
					},
				}
			},
			wantErrors: []string{"certificateRefs or options must be specified when mode is Terminate"},
		},
		{
			desc: "certificateRefs not set with TLS protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tls"),
						Protocol: gatewayv1.TLSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
						},
					},
				}
			},
			wantErrors: []string{"certificateRefs or options must be specified when mode is Terminate"},
		},
		{
			desc: "certificateRefs set with HTTPS protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
							CertificateRefs: []gatewayv1.SecretObjectReference{
								{Name: gatewayv1.ObjectName("foo")},
							},
						},
					},
				}
			},
		},
		{
			desc: "certificateRefs set with TLS protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tls"),
						Protocol: gatewayv1.TLSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
							CertificateRefs: []gatewayv1.SecretObjectReference{
								{Name: gatewayv1.ObjectName("foo")},
							},
						},
					},
				}
			},
		},
		{
			desc: "options set with HTTPS protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("https"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
							Options: map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue{
								"networking.example.com/tls-version": "1.2",
							},
						},
					},
				}
			},
		},
		{
			desc: "options set with tls protocol and TLS terminate mode",
			mutate: func(gw *gatewayv1.Gateway) {
				tlsMode := gatewayv1.TLSModeType("Terminate")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("tls"),
						Protocol: gatewayv1.TLSProtocolType,
						Port:     gatewayv1.PortNumber(8443),
						TLS: &gatewayv1.ListenerTLSConfig{
							Mode: &tlsMode,
							Options: map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue{
								"networking.example.com/tls-version": "1.2",
							},
						},
					},
				}
			},
		},
		{
			desc: "names are not unique within the Gateway",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("http"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
					},
					{
						Name:     gatewayv1.SectionName("http"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8000),
					},
					{
						Name:     gatewayv1.SectionName("http"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
					},
				}
			},
			wantErrors: []string{"Listener name must be unique within the Gateway"},
		},
		{
			desc: "names are unique within the Gateway",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("http-1"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
					},
					{
						Name:     gatewayv1.SectionName("http-2"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8000),
					},
					{
						Name:     gatewayv1.SectionName("http-3"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8080),
					},
				}
			},
		},
		{
			desc: "combination of port, protocol, and hostname are not unique for each listener",
			mutate: func(gw *gatewayv1.Gateway) {
				hostnameFoo := gatewayv1.Hostname("foo.com")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameFoo,
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameFoo,
					},
				}
			},
			wantErrors: []string{"Combination of port, protocol and hostname must be unique for each listener"},
		},
		{
			desc: "combination of port and protocol are not unique for each listener when hostnames not set",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
					},
				}
			},
			wantErrors: []string{"Combination of port, protocol and hostname must be unique for each listener"},
		},
		{
			desc: "port is unique when protocol and hostname are the same",
			mutate: func(gw *gatewayv1.Gateway) {
				hostnameFoo := gatewayv1.Hostname("foo.com")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameFoo,
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8000),
						Hostname: &hostnameFoo,
					},
				}
			},
		},
		{
			desc: "hostname is unique when protocol and port are the same",
			mutate: func(gw *gatewayv1.Gateway) {
				hostnameFoo := gatewayv1.Hostname("foo.com")
				hostnameBar := gatewayv1.Hostname("bar.com")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameFoo,
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameBar,
					},
				}
			},
		},
		{
			desc: "one omitted hostname is unique when protocol and port are the same",
			mutate: func(gw *gatewayv1.Gateway) {
				hostnameFoo := gatewayv1.Hostname("foo.com")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
						Hostname: &hostnameFoo,
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(80),
					},
				}
			},
		},
		{
			desc: "protocol is unique when port and hostname are the same",
			mutate: func(gw *gatewayv1.Gateway) {
				hostnameFoo := gatewayv1.Hostname("foo.com")
				gw.Spec.Listeners = []gatewayv1.Listener{
					{
						Name:     gatewayv1.SectionName("foo"),
						Protocol: gatewayv1.HTTPProtocolType,
						Port:     gatewayv1.PortNumber(8000),
						Hostname: &hostnameFoo,
					},
					{
						Name:     gatewayv1.SectionName("bar"),
						Protocol: gatewayv1.HTTPSProtocolType,
						Port:     gatewayv1.PortNumber(8000),
						Hostname: &hostnameFoo,
						TLS: &gatewayv1.ListenerTLSConfig{
							CertificateRefs: []gatewayv1.SecretObjectReference{
								{Name: gatewayv1.ObjectName("foo")},
							},
						},
					},
				}
			},
		},
		{
			desc: "ip address and hostname in addresses are valid",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Addresses = []gatewayv1.GatewaySpecAddress{
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4",
					},
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1111:2222:3333:4444::",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "foo.bar",
					},
				}
			},
		},
		{
			desc: "ip address and hostname in addresses are invalid",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Addresses = []gatewayv1.GatewaySpecAddress{
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4:8080",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "*foo/bar",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "12:34:56::",
					},
				}
			},
			wantErrors: []string{"Invalid value: \"1.2.3.4:8080\": spec.addresses[0].value in body must be of type ipv4"},
		},
		{
			desc: "ip address and hostname in status addresses are valid",
			mutateStatus: func(gw *gatewayv1.Gateway) {
				gw.Status.Addresses = []gatewayv1.GatewayStatusAddress{
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4",
					},
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1111:2222:3333:4444::",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "foo.bar",
					},
				}
			},
		},
		{
			desc: "ip address and hostname in status addresses are invalid",
			mutateStatus: func(gw *gatewayv1.Gateway) {
				gw.Status.Addresses = []gatewayv1.GatewayStatusAddress{
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4:8080",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "*foo/bar",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "12:34:56::",
					},
				}
			},
			wantErrors: []string{"Invalid value: \"1.2.3.4:8080\": addresses[0].value in body must be of type ipv4"},
		},
		{
			desc: "duplicate ip address or hostname",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Addresses = []gatewayv1.GatewaySpecAddress{
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4",
					},
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "foo.bar",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "foo.bar",
					},
				}
			},
			wantErrors: []string{"IPAddress values must be unique", "Hostname values must be unique"},
		},
		{
			desc: "optional ip address or hostname values",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Addresses = []gatewayv1.GatewaySpecAddress{
					{
						Type: new(gatewayv1.IPAddressType),
					},
					{
						Type: new(gatewayv1.HostnameAddressType),
					},
				}
			},
		},
		{
			desc: "multiple optional ip address or hostname values alongside defined values",
			mutate: func(gw *gatewayv1.Gateway) {
				gw.Spec.Addresses = []gatewayv1.GatewaySpecAddress{
					{
						Type: new(gatewayv1.HostnameAddressType),
					},
					{
						Type: new(gatewayv1.IPAddressType),
					},
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "1.2.3.4",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "foo.bar",
					},
					{
						Type: new(gatewayv1.IPAddressType),
					},
					{
						Type: new(gatewayv1.HostnameAddressType),
					},
					{
						Type:  new(gatewayv1.IPAddressType),
						Value: "2.3.4.5",
					},
					{
						Type:  new(gatewayv1.HostnameAddressType),
						Value: "bar.bar",
					},
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			gw := baseGateway.DeepCopy()
			gw.Name = fmt.Sprintf("foo-%v", time.Now().UnixNano())

			if tc.mutate != nil {
				tc.mutate(gw)
			}
			err := k8sClient.Create(ctx, gw)

			if tc.mutateStatus != nil {
				tc.mutateStatus(gw)
				err = k8sClient.Status().Update(ctx, gw)
			}

			if (len(tc.wantErrors) != 0) != (err != nil) {
				t.Fatalf("Unexpected response while creating Gateway; got err=\n%v\n;want error=%v", err, tc.wantErrors != nil)
			}

			var missingErrorStrings []string
			for _, wantError := range tc.wantErrors {
				if !celErrorStringMatches(err.Error(), wantError) {
					missingErrorStrings = append(missingErrorStrings, wantError)
				}
			}
			if len(missingErrorStrings) != 0 {
				t.Errorf("Unexpected response while creating Gateway; got err=\n%v\n;missing strings within error=%q", err, missingErrorStrings)
			}
		})
	}
}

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
		{"mixed-case-duplicate-custom-protocol", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/foo", 80, nil, nil),
		}, "Combination of port, protocol and hostname must be unique for each listener"},
		{"distinct-custom-protocols", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/Bar", 80, nil, nil),
		}, ""},
		{"custom-protocols-with-core-name-suffix", []gatewayv1.Listener{
			listener("first", "example.com/tCp", 443, new(gatewayv1.Hostname("example.com")), tlsConfig),
			listener("second", "example.com/TLS", 8443, nil, nil),
		}, ""},
		{"case-variant-custom-protocols-distinct-ports", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/foo", 81, nil, nil),
		}, ""},
		{"case-variant-custom-protocols-distinct-hostnames", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, new(gatewayv1.Hostname("first.example.com")), nil),
			listener("second", "example.com/foo", 80, new(gatewayv1.Hostname("second.example.com")), nil),
		}, ""},
		{"exact-custom-protocol-duplicate", []gatewayv1.Listener{
			listener("first", "example.com/Foo", 80, nil, nil),
			listener("second", "example.com/Foo", 80, nil, nil),
		}, "Combination of port, protocol and hostname must be unique for each listener"},
	}
	maxListeners := make([]gatewayv1.Listener, 64)
	for i := range maxListeners {
		// Long, distinct custom names exercise the maximum listener count and
		// protocol length under case-insensitive comparison.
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
