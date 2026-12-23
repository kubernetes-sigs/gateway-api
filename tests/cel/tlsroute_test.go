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
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

func TestValidateTLSRouteHostnames(t *testing.T) {
	ctx := context.Background()
	baseTLSRoute := gatewayv1.TLSRoute{
		Name:      "foo",
		Namespace: metav1.NamespaceDefault,
		Spec: gatewayv1.TLSRouteSpec{
			Rules: []gatewayv1.TLSRouteRule{{
				BackendRefs: []gatewayv1.BackendRef{{
					Name: gatewayv1.ObjectName("backend"),
					Port: new(gatewayv1.PortNumber(443)),
				}},
			}},
		},
	}

	patternError := `in body should match '^(\*\.)?[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$'`
	ipError := "Hostnames cannot contain an IP"
	rfc1123Error := "Hostnames must be valid based on RFC-1123"
	wildcardError := "Wildcards on hostnames must be the first label, and the rest of hostname must be valid based on RFC-1123"

	testCases := []struct {
		desc       string
		hostnames  []gatewayv1.Hostname
		wantErrors []string
	}{
		{
			desc:      "hostname",
			hostnames: []gatewayv1.Hostname{"foo.example.com"},
		},
		{
			desc:      "wildcard hostname",
			hostnames: []gatewayv1.Hostname{"*.example.com"},
		},
		{
			desc:      "multiple valid hostnames",
			hostnames: []gatewayv1.Hostname{"foo.example.com", "*.example.com", "bar"},
		},
		{
			desc:      "hostname with a numeric label",
			hostnames: []gatewayv1.Hostname{"123.example.com"},
		},
		{
			desc:       "IP address",
			hostnames:  []gatewayv1.Hostname{"1.2.3.4"},
			wantErrors: []string{ipError},
		},
		{
			desc:       "IP address among valid hostnames",
			hostnames:  []gatewayv1.Hostname{"foo.example.com", "1.2.3.4"},
			wantErrors: []string{ipError},
		},
		{
			desc:       "uppercase hostname",
			hostnames:  []gatewayv1.Hostname{"Foo.com"},
			wantErrors: []string{patternError, rfc1123Error},
		},
		{
			desc:       "hostname with a leading dash in a label",
			hostnames:  []gatewayv1.Hostname{"-a.com"},
			wantErrors: []string{patternError, rfc1123Error},
		},
		{
			desc:       "hostname with a trailing dash in a label",
			hostnames:  []gatewayv1.Hostname{"a-.com"},
			wantErrors: []string{patternError, rfc1123Error},
		},
		{
			desc:       "hostname with an empty label",
			hostnames:  []gatewayv1.Hostname{"foo..bar"},
			wantErrors: []string{patternError, rfc1123Error},
		},
		{
			desc:       "hostname with a trailing dot",
			hostnames:  []gatewayv1.Hostname{"a.com."},
			wantErrors: []string{patternError, rfc1123Error},
		},
		{
			desc:       "wildcard not in the first label",
			hostnames:  []gatewayv1.Hostname{"foo.*.bar"},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard as part of the first label",
			hostnames:  []gatewayv1.Hostname{"*foo.bar"},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard alone",
			hostnames:  []gatewayv1.Hostname{"*"},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard with nothing after it",
			hostnames:  []gatewayv1.Hostname{"*."},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard hostname with an uppercase label",
			hostnames:  []gatewayv1.Hostname{"*.Foo.com"},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard hostname with a leading dash in a label",
			hostnames:  []gatewayv1.Hostname{"*.-a.com"},
			wantErrors: []string{patternError, wildcardError},
		},
		{
			desc:       "wildcard hostname with an empty label",
			hostnames:  []gatewayv1.Hostname{"*.foo..bar"},
			wantErrors: []string{patternError, wildcardError},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			route := baseTLSRoute.DeepCopy()
			route.Name = fmt.Sprintf("foo-%v", time.Now().UnixNano())
			route.Spec.Hostnames = tc.hostnames

			err := k8sClient.Create(ctx, route)

			if (len(tc.wantErrors) != 0) != (err != nil) {
				t.Fatalf("Unexpected response while creating TLSRoute; got err=\n%v\n;want errors=%v", err, tc.wantErrors)
			}

			var missingErrorStrings []string
			for _, wantError := range tc.wantErrors {
				if !celErrorStringMatches(err.Error(), wantError) {
					missingErrorStrings = append(missingErrorStrings, wantError)
				}
			}
			if len(missingErrorStrings) != 0 {
				t.Errorf("Unexpected response while creating TLSRoute; got err=\n%v\n;missing strings within error=%q", err, missingErrorStrings)
			}
		})
	}
}
