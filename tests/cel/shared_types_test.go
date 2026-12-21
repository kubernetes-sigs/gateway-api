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
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func TestValidateHostname(t *testing.T) {
	ctx := context.Background()

	const maxDNSLabelLength = 63
	// The Hostname pattern does not enforce the 63-character label limit of RFC 1123.
	labelExceedingRFCLimit := strings.Repeat("a", maxDNSLabelLength+1)
	maxValidHostname := strings.Repeat("a", 250) + ".io"
	tooLongHostname := strings.Repeat("a", 251) + ".io"

	patternError := `in body should match '^(\*\.)?[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$'`

	testCases := []struct {
		desc       string
		hostname   gatewayv1.Hostname
		wantErrors []string
	}{
		{
			desc:     "hostname with a label longer than 63 characters",
			hostname: gatewayv1.Hostname(labelExceedingRFCLimit + ".example.com"),
		},
		{
			desc:     "wildcard hostname with a label longer than 63 characters",
			hostname: gatewayv1.Hostname("*." + labelExceedingRFCLimit + ".example.com"),
		},
		{
			desc:     "hostname",
			hostname: "foo.example.com",
		},
		{
			desc:     "wildcard hostname",
			hostname: "*.example.com",
		},
		{
			desc:     "hostname with a single label",
			hostname: "foo",
		},
		{
			desc:     "hostname with a dash inside a label",
			hostname: "foo-bar.example.com",
		},
		{
			desc:     "hostname with a label that starts with a digit",
			hostname: "1a.example.com",
		},
		{
			desc:     "hostname with 253 characters",
			hostname: gatewayv1.Hostname(maxValidHostname),
		},
		{
			desc:     "wildcard hostname with 253 characters",
			hostname: gatewayv1.Hostname("*." + maxValidHostname[2:]),
		},
		{
			desc:       "hostname with 254 characters",
			hostname:   gatewayv1.Hostname(tooLongHostname),
			wantErrors: []string{"Too long: may not be more than 253"},
		},
		{
			desc:       "uppercase hostname",
			hostname:   "Foo.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a leading dash in a label",
			hostname:   "-a.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dash in the first label",
			hostname:   "a-.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dash in the last label",
			hostname:   "foo.bar-",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with an empty label",
			hostname:   "foo..bar",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dot",
			hostname:   "a.com.",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard not in the first label",
			hostname:   "foo.*.bar",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard as part of the first label",
			hostname:   "*foo.bar",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard alone",
			hostname:   "*",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard with nothing after it",
			hostname:   "*.",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard hostname with an uppercase label",
			hostname:   "*.Foo.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard hostname with a leading dash in a label",
			hostname:   "*.-a.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard hostname with an empty label",
			hostname:   "*.foo..bar",
			wantErrors: []string{patternError},
		},
	}

	objectMeta := func() metav1.ObjectMeta {
		return metav1.ObjectMeta{
			Name:      fmt.Sprintf("foo-%v", time.Now().UnixNano()),
			Namespace: metav1.NamespaceDefault,
		}
	}

	targets := []struct {
		name  string
		build func(h gatewayv1.Hostname) client.Object
	}{
		{
			name: "Gateway",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.Gateway{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.GatewaySpec{
						GatewayClassName: "foo",
						Listeners: []gatewayv1.Listener{{
							Name:     gatewayv1.SectionName("http"),
							Protocol: gatewayv1.HTTPProtocolType,
							Port:     gatewayv1.PortNumber(80),
							Hostname: &h,
						}},
					},
				}
			},
		},
		{
			name: "ListenerSet",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.ListenerSet{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.ListenerSetSpec{
						ParentRef: gatewayv1.ParentGatewayReference{
							Kind: new(gatewayv1.Kind("Gateway")),
							Name: gatewayv1.ObjectName("example"),
						},
						Listeners: []gatewayv1.ListenerEntry{{
							Name:     gatewayv1.SectionName("http"),
							Protocol: gatewayv1.HTTPProtocolType,
							Port:     gatewayv1.PortNumber(80),
							Hostname: &h,
						}},
					},
				}
			},
		},
		{
			name: "HTTPRoute",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.HTTPRoute{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.HTTPRouteSpec{
						Hostnames: []gatewayv1.Hostname{h},
					},
				}
			},
		},
		{
			name: "GRPCRoute",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.GRPCRoute{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.GRPCRouteSpec{
						Hostnames: []gatewayv1.Hostname{h},
					},
				}
			},
		},
		{
			name: "TLSRoute",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.TLSRoute{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.TLSRouteSpec{
						Hostnames: []gatewayv1.Hostname{h},
						Rules: []gatewayv1.TLSRouteRule{{
							BackendRefs: []gatewayv1.BackendRef{{
								Name: gatewayv1.ObjectName("backend"),
								Port: new(gatewayv1.PortNumber(443)),
							}},
						}},
					},
				}
			},
		},
		{
			name: "BackendTLSPolicy",
			build: func(h gatewayv1.Hostname) client.Object {
				return &gatewayv1.BackendTLSPolicy{
					ObjectMeta: objectMeta(),
					Spec: gatewayv1.BackendTLSPolicySpec{
						TargetRefs: []gatewayv1.LocalPolicyTargetReferenceWithSectionName{{
							Kind: gatewayv1.Kind("Service"),
							Name: gatewayv1.ObjectName("example"),
						}},
						Validation: gatewayv1.BackendTLSPolicyValidation{
							WellKnownCACertificates: new(gatewayv1.WellKnownCACertificatesType("System")),
							Hostname:                "foo.example.com",
							SubjectAltNames: []gatewayv1.SubjectAltName{{
								Type:     gatewayv1.HostnameSubjectAltNameType,
								Hostname: h,
							}},
						},
					},
				}
			},
		},
	}

	for _, target := range targets {
		t.Run(target.name, func(t *testing.T) {
			for _, tc := range testCases {
				t.Run(tc.desc, func(t *testing.T) {
					obj := target.build(tc.hostname)
					err := k8sClient.Create(ctx, obj)

					if (len(tc.wantErrors) != 0) != (err != nil) {
						t.Fatalf("Unexpected response while creating %s with hostname %q; got err=\n%v\n;want errors=%v", target.name, tc.hostname, err, tc.wantErrors)
					}

					var missingErrorStrings []string
					for _, wantError := range tc.wantErrors {
						if !celErrorStringMatches(err.Error(), wantError) {
							missingErrorStrings = append(missingErrorStrings, wantError)
						}
					}
					if len(missingErrorStrings) != 0 {
						t.Errorf("Unexpected response while creating %s with hostname %q; got err=\n%v\n;missing strings within error=%q", target.name, tc.hostname, err, missingErrorStrings)
					}
				})
			}
		})
	}
}
