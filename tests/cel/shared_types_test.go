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
	"encoding/json"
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

func TestValidatePreciseHostname(t *testing.T) {
	const maxDNSLabelLength = 63
	// The PreciseHostname pattern does not enforce the 63-character label limit of RFC 1123.
	labelExceedingRFCLimit := strings.Repeat("a", maxDNSLabelLength+1)
	maxValidHostname := strings.Repeat("a", 250) + ".io"
	tooLongHostname := strings.Repeat("a", 251) + ".io"

	patternError := `in body should match '^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$'`

	testCases := []validationTestCase[gatewayv1.PreciseHostname]{
		{
			desc:  "hostname with a label longer than 63 characters",
			value: gatewayv1.PreciseHostname(labelExceedingRFCLimit + ".example.com"),
		},
		{
			desc:  "hostname",
			value: "foo.example.com",
		},
		{
			desc:  "hostname with a single label",
			value: "foo",
		},
		{
			desc:  "hostname with a dash inside a label",
			value: "foo-bar.example.com",
		},
		{
			desc:  "hostname with a label that starts with a digit",
			value: "1a.example.com",
		},
		{
			desc:  "hostname with 253 characters",
			value: gatewayv1.PreciseHostname(maxValidHostname),
		},
		{
			desc:       "hostname with 254 characters",
			value:      gatewayv1.PreciseHostname(tooLongHostname),
			wantErrors: []string{"Too long: may not be more than 253"},
		},
		{
			desc:       "empty hostname",
			value:      "",
			wantErrors: []string{"Too short: must be at least 1 character"},
		},
		{
			desc:       "wildcard hostname",
			value:      "*.example.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "wildcard alone",
			value:      "*",
			wantErrors: []string{patternError},
		},
		{
			desc:       "uppercase hostname",
			value:      "Foo.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a leading dash in a label",
			value:      "-a.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dash in the first label",
			value:      "a-.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dash in the last label",
			value:      "foo.bar-",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with an empty label",
			value:      "foo..bar",
			wantErrors: []string{patternError},
		},
		{
			desc:       "hostname with a trailing dot",
			value:      "a.com.",
			wantErrors: []string{patternError},
		},
	}

	targets := []validationTarget[gatewayv1.PreciseHostname]{
		{
			name: "BackendTLSPolicy",
			build: func(h gatewayv1.PreciseHostname) client.Object {
				return &gatewayv1.BackendTLSPolicy{
					ObjectMeta: newObjectMeta(),
					Spec: gatewayv1.BackendTLSPolicySpec{
						TargetRefs: []gatewayv1.LocalPolicyTargetReferenceWithSectionName{{
							Kind: gatewayv1.Kind("Service"),
							Name: gatewayv1.ObjectName("example"),
						}},
						Validation: gatewayv1.BackendTLSPolicyValidation{
							WellKnownCACertificates: new(gatewayv1.WellKnownCACertificatesType("System")),
							Hostname:                h,
						},
					},
				}
			},
		},
		{
			name: "HTTPRouteRequestRedirect",
			build: func(h gatewayv1.PreciseHostname) client.Object {
				return &gatewayv1.HTTPRoute{
					ObjectMeta: newObjectMeta(),
					Spec: gatewayv1.HTTPRouteSpec{
						Rules: []gatewayv1.HTTPRouteRule{{
							Filters: []gatewayv1.HTTPRouteFilter{{
								Type: gatewayv1.HTTPRouteFilterRequestRedirect,
								RequestRedirect: &gatewayv1.HTTPRequestRedirectFilter{
									Hostname: &h,
								},
							}},
						}},
					},
				}
			},
		},
		{
			name: "HTTPRouteURLRewrite",
			build: func(h gatewayv1.PreciseHostname) client.Object {
				return &gatewayv1.HTTPRoute{
					ObjectMeta: newObjectMeta(),
					Spec: gatewayv1.HTTPRouteSpec{
						Rules: []gatewayv1.HTTPRouteRule{{
							Filters: []gatewayv1.HTTPRouteFilter{{
								Type: gatewayv1.HTTPRouteFilterURLRewrite,
								URLRewrite: &gatewayv1.HTTPURLRewriteFilter{
									Hostname: &h,
								},
							}},
						}},
					},
				}
			},
		},
	}

	runSharedTypeTests(t, "precise hostname", targets, testCases)
}

func TestValidateAbsoluteURI(t *testing.T) {
	// "https://" (8) + 242 'a's + ".io" (3) = 253
	maxValidURI := "https://" + strings.Repeat("a", 242) + ".io"
	tooLongURI := "https://" + strings.Repeat("a", 243) + ".io"

	patternError := `in body should match '^(([^:/?#]+):)(//([^/?#]*))([^?#]*)(\?([^#]*))?(#(.*))?'`

	testCases := []validationTestCase[gatewayv1.AbsoluteURI]{
		{
			desc:  "spiffe URI",
			value: "spiffe://mycluster.example.com/ns/myns/sa/svc1sa",
		},
		{
			desc:  "http URI",
			value: "http://example.com",
		},
		{
			desc:  "https URI with path, query, and fragment",
			value: "https://example.com/path?query=1#fragment",
		},
		{
			desc:  "URI with IP address host",
			value: "ftp://192.0.2.1/resource",
		},
		{
			desc:  "URI with 253 characters",
			value: gatewayv1.AbsoluteURI(maxValidURI),
		},
		{
			// Note: The current AbsoluteURI regex uses `[^/?#]*` for the authority,
			// so empty or malformed authorities are currently accepted.
			desc:  "URI with empty authority",
			value: "https://",
		},
		{
			desc:  "URI with empty authority and path",
			value: "https:///path",
		},
		{
			desc:  "URI with space in authority",
			value: "https://exa mple.com",
		},
		{
			desc:       "URI with 254 characters",
			value:      gatewayv1.AbsoluteURI(tooLongURI),
			wantErrors: []string{"Too long: may not be more than 253"},
		},
		{
			desc:       "hostname without scheme",
			value:      "foo.example.com",
			wantErrors: []string{patternError},
		},
		{
			desc:       "relative path",
			value:      "/foo/bar",
			wantErrors: []string{patternError},
		},
		{
			// Note: Although the AbsoluteURI doc describes RFC 3986 URIs with an optional authority,
			// the current regex requires `(//([^/?#]*))` so URIs without `//` are rejected.
			desc:       "scheme without authority",
			value:      "urn:example:animal",
			wantErrors: []string{patternError},
		},
		{
			desc:       "missing scheme",
			value:      "//example.com/path",
			wantErrors: []string{patternError},
		},
		{
			desc:       "empty scheme",
			value:      "://example.com",
			wantErrors: []string{patternError},
		},
	}

	targets := []validationTarget[gatewayv1.AbsoluteURI]{
		{
			name: "BackendTLSPolicy",
			build: func(u gatewayv1.AbsoluteURI) client.Object {
				return &gatewayv1.BackendTLSPolicy{
					ObjectMeta: newObjectMeta(),
					Spec: gatewayv1.BackendTLSPolicySpec{
						TargetRefs: []gatewayv1.LocalPolicyTargetReferenceWithSectionName{{
							Kind: gatewayv1.Kind("Service"),
							Name: gatewayv1.ObjectName("example"),
						}},
						Validation: gatewayv1.BackendTLSPolicyValidation{
							WellKnownCACertificates: new(gatewayv1.WellKnownCACertificatesType("System")),
							Hostname:                "foo.example.com",
							SubjectAltNames: []gatewayv1.SubjectAltName{{
								Type: gatewayv1.URISubjectAltNameType,
								URI:  u,
							}},
						},
					},
				}
			},
		},
	}

	runSharedTypeTests(t, "URI", targets, testCases)
}

func TestValidateAnnotationKey(t *testing.T) {
	formatError := "Annotation keys must be in the form of an optional DNS subdomain prefix followed by a required name segment of up to 63 characters."
	prefixLengthError := "If specified, the annotation key's prefix must be a DNS subdomain not longer than 253 characters in total."

	testCases := []validationTestCase[gatewayv1.AnnotationKey]{
		{
			desc:  "simple key",
			value: "example",
		},
		{
			desc:  "single character key",
			value: "a",
		},
		{
			desc:  "key with dots",
			value: "example.com",
		},
		{
			desc:  "key with DNS prefix and name",
			value: "example.com/path",
		},
		{
			desc:  "key with DNS prefix and dotted name",
			value: "example.com/path.html",
		},
		{
			desc:  "key with uppercase, underscore, dash, dot, and digits in name",
			value: "example.com/My_Key-1.0",
		},
		{
			desc:  "key with 63-character name segment",
			value: gatewayv1.AnnotationKey(strings.Repeat("a", 63)),
		},
		{
			desc:  "key with 252-character multi-label DNS prefix",
			value: gatewayv1.AnnotationKey(dnsSubdomainOfLength(252) + "/key"),
		},
		{
			// Note: The CEL rule on GatewayInfrastructure.Annotations uses `size() < 253`
			// instead of `<= 253`, so a 253-character prefix is currently rejected.
			desc:       "key with 253-character multi-label DNS prefix",
			value:      gatewayv1.AnnotationKey(dnsSubdomainOfLength(253) + "/key"),
			wantErrors: []string{prefixLengthError},
		},
		{
			desc:       "empty key",
			value:      "",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with invalid character",
			value:      "example~",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with trailing dot",
			value:      "example.com.",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with leading dot",
			value:      ".example",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with leading dash",
			value:      "-example",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with trailing dash",
			value:      "example-",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with uppercase DNS prefix",
			value:      "Example.com/key",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with empty name segment",
			value:      "example.com/",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with empty prefix",
			value:      "/key",
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with 64-character name segment",
			value:      gatewayv1.AnnotationKey(strings.Repeat("a", 64)),
			wantErrors: []string{formatError},
		},
		{
			desc:       "key with DNS prefix longer than 253 characters",
			value:      gatewayv1.AnnotationKey(dnsSubdomainOfLength(254) + "/key"),
			wantErrors: []string{prefixLengthError},
		},
	}

	// Note: ListenerTLSConfig.Options (tls.options) and BackendTLSPolicySpec.Options
	// do not currently have map key XValidation rules, so only GatewayInfrastructure.Annotations
	// is tested here.
	targets := []validationTarget[gatewayv1.AnnotationKey]{
		{
			name: "GatewayInfrastructureAnnotations",
			build: func(k gatewayv1.AnnotationKey) client.Object {
				return &gatewayv1.Gateway{
					ObjectMeta: newObjectMeta(),
					Spec: gatewayv1.GatewaySpec{
						GatewayClassName: "foo",
						Infrastructure: &gatewayv1.GatewayInfrastructure{
							Annotations: map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue{
								k: "value",
							},
						},
						Listeners: []gatewayv1.Listener{{
							Name:     gatewayv1.SectionName("http"),
							Protocol: gatewayv1.HTTPProtocolType,
							Port:     gatewayv1.PortNumber(80),
						}},
					},
				}
			},
		},
	}

	runSharedTypeTests(t, "annotation key", targets, testCases)
}

type validationTarget[T any] struct {
	name  string
	build func(val T) client.Object
}

type validationTestCase[T any] struct {
	desc       string
	value      T
	wantErrors []string
}

func formatTestValue[T any](val T) string {
	b, err := json.Marshal(val)
	if err != nil {
		return fmt.Sprintf("%+v", val)
	}
	return string(b)
}

func dnsSubdomainOfLength(length int) string {
	// Build a multi-label DNS subdomain using 60-character labels (<= 63 chars each).
	base := strings.Repeat("a", 60) + "." + strings.Repeat("b", 60) + "." + strings.Repeat("c", 60) + "." + strings.Repeat("d", 60) + "."
	if length < len(base) {
		panic(fmt.Sprintf("dnsSubdomainOfLength requires length >= %d, got %d", len(base), length))
	}
	return base + strings.Repeat("e", length-len(base))
}

func runSharedTypeTests[T any](t *testing.T, typeName string, targets []validationTarget[T], testCases []validationTestCase[T]) {
	t.Helper()
	ctx := context.Background()

	for _, target := range targets {
		t.Run(target.name, func(t *testing.T) {
			for _, tc := range testCases {
				t.Run(tc.desc, func(t *testing.T) {
					obj := target.build(tc.value)
					err := k8sClient.Create(ctx, obj)

					if (len(tc.wantErrors) != 0) != (err != nil) {
						t.Fatalf("Unexpected response while creating %s with %s %s; got err=\n%v\n;want errors=%v", target.name, typeName, formatTestValue(tc.value), err, tc.wantErrors)
					}

					var missingErrorStrings []string
					for _, wantError := range tc.wantErrors {
						if !celErrorStringMatches(err.Error(), wantError) {
							missingErrorStrings = append(missingErrorStrings, wantError)
						}
					}
					if len(missingErrorStrings) != 0 {
						t.Errorf("Unexpected response while creating %s with %s %s; got err=\n%v\n;missing strings within error=%q", target.name, typeName, formatTestValue(tc.value), err, missingErrorStrings)
					}
				})
			}
		})
	}
}

func newObjectMeta() metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:      fmt.Sprintf("foo-%v", time.Now().UnixNano()),
		Namespace: metav1.NamespaceDefault,
	}
}
