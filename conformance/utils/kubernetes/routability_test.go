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

package kubernetes

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientsetfake "k8s.io/client-go/kubernetes/fake"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

func TestServiceCIDRPrefixes(t *testing.T) {
	t.Run("configured CIDRs skip discovery", func(t *testing.T) {
		got := ServiceCIDRPrefixes(t, nil, []string{"10.96.0.0/12", "fd00::/108"})
		require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.96.0.0/12"), netip.MustParsePrefix("fd00::/108")}, got)
	})

	t.Run("discovers CIDRs from every ServiceCIDR", func(t *testing.T) {
		cs := clientsetfake.NewClientset(
			&networkingv1.ServiceCIDR{Name: "kubernetes", Spec: networkingv1.ServiceCIDRSpec{CIDRs: []string{"10.96.0.0/12", "fd00::/108"}}},
			&networkingv1.ServiceCIDR{Name: "extra", Spec: networkingv1.ServiceCIDRSpec{CIDRs: []string{"10.200.0.0/16"}}},
		)
		got := ServiceCIDRPrefixes(t, cs, nil)
		require.ElementsMatch(t, []netip.Prefix{
			netip.MustParsePrefix("10.96.0.0/12"), netip.MustParsePrefix("fd00::/108"), netip.MustParsePrefix("10.200.0.0/16"),
		}, got)
	})
}

func TestAddressInPrefixes(t *testing.T) {
	prefixes := []netip.Prefix{netip.MustParsePrefix("10.96.0.0/12"), netip.MustParsePrefix("fd00::/108")}
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "IPv4 inside", value: "10.96.0.100", want: true},
		{name: "IPv6 inside", value: "fd00::1", want: true},
		{name: "IPv4 outside", value: "192.0.2.20"},
		{name: "IPv6 outside", value: "2001:db8::1"},
		{name: "hostname", value: "example.com"},
		{name: "empty", value: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, AddressInPrefixes(tc.value, prefixes))
		})
	}
}

func TestAddressesMatchEntries(t *testing.T) {
	addrs := func(values ...string) []gatewayv1.GatewayStatusAddress {
		var addresses []gatewayv1.GatewayStatusAddress
		for _, value := range values {
			addresses = append(addresses, gatewayv1.GatewayStatusAddress{Type: ptr.To(gatewayv1.IPAddressType), Value: value})
		}
		return addresses
	}
	inPrefix := func(p string) func(gatewayv1.GatewayStatusAddress) bool {
		return func(a gatewayv1.GatewayStatusAddress) bool {
			return netip.MustParsePrefix(p).Contains(netip.MustParseAddr(a.Value))
		}
	}

	tests := []struct {
		name      string
		addresses []gatewayv1.GatewayStatusAddress
		entries   int // entries that accept any address, used when accepts is nil
		accepts   []func(gatewayv1.GatewayStatusAddress) bool
		want      bool
	}{
		{name: "one address for one entry", addresses: addrs("10.96.0.1"), entries: 1, want: true},
		{name: "dual-stack pair for one entry", addresses: addrs("10.96.0.1", "fd00::1"), entries: 1, want: true},
		{name: "two addresses of one family for one entry", addresses: addrs("10.96.0.1", "10.96.0.2"), entries: 1},
		{name: "no addresses", entries: 1},
		{name: "entry without an address", addresses: addrs("10.96.0.1"), entries: 2},
		{name: "more than one address per family and entry", addresses: addrs("10.96.0.1", "fd00::1", "10.96.0.2"), entries: 1},
		{name: "duplicate address", addresses: addrs("10.96.0.1", "10.96.0.1"), entries: 2},
		{name: "unparseable IP", addresses: addrs("not-an-ip"), entries: 1},
		{name: "non-IP address type", addresses: []gatewayv1.GatewayStatusAddress{{Type: ptr.To(gatewayv1.HostnameAddressType), Value: "example.com"}}, entries: 1},
		{name: "unset type is an IP address", addresses: []gatewayv1.GatewayStatusAddress{{Value: "10.96.0.1"}}, entries: 1, want: true},
		{
			name:      "list order does not matter",
			addresses: addrs("192.0.2.1", "10.96.0.1"),
			accepts:   []func(gatewayv1.GatewayStatusAddress) bool{inPrefix("10.96.0.0/12"), inPrefix("192.0.2.0/24")},
			want:      true,
		},
		{
			name:      "address matching no entry",
			addresses: addrs("10.96.0.1", "10.96.0.2"),
			accepts:   []func(gatewayv1.GatewayStatusAddress) bool{inPrefix("10.96.0.0/12"), inPrefix("192.0.2.0/24")},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			accepts := tc.accepts
			for range tc.entries {
				accepts = append(accepts, func(gatewayv1.GatewayStatusAddress) bool { return true })
			}
			require.Equal(t, tc.want, addressesMatchEntries(tc.addresses, accepts...))
		})
	}
}

func TestGatewayAddressConditionHelpers(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, gatewayv1.Install(scheme))
	timeouts := config.TimeoutConfig{GatewayMustHaveCondition: 5 * time.Second, GatewayMustHaveAddress: 5 * time.Second, LatestObservedGenerationSet: 5 * time.Second, DefaultPollInterval: time.Millisecond}

	gateway := func(name string, conditions ...metav1.Condition) *gatewayv1.Gateway {
		return &gatewayv1.Gateway{
			Name: name, Namespace: "default", Generation: 1,
			Status: gatewayv1.GatewayStatus{Conditions: conditions},
		}
	}
	withAddresses := func(gw *gatewayv1.Gateway, values ...string) *gatewayv1.Gateway {
		for _, value := range values {
			gw.Status.Addresses = append(gw.Status.Addresses, gatewayv1.GatewayStatusAddress{Type: ptr.To(gatewayv1.IPAddressType), Value: value})
		}
		return gw
	}
	condition := func(conditionType gatewayv1.GatewayConditionType, status metav1.ConditionStatus, reason string) metav1.Condition {
		return metav1.Condition{Type: string(conditionType), Status: status, Reason: reason, ObservedGeneration: 1}
	}

	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		gateway("assigned", condition(gatewayv1.GatewayConditionAddressesAssigned, metav1.ConditionTrue, string(gatewayv1.GatewayReasonAddressesAssigned))),
		gateway("not-assigned", condition(gatewayv1.GatewayConditionProgrammed, metav1.ConditionFalse, string(gatewayv1.GatewayReasonAddressNotAssigned))),
		gateway("not-usable", condition(gatewayv1.GatewayConditionProgrammed, metav1.ConditionFalse, string(gatewayv1.GatewayReasonAddressNotUsable))),
		withAddresses(gateway("addressed"), "10.96.0.1"),
	).Build()

	t.Run("AddressesAssigned condition is found", func(t *testing.T) {
		GatewayMustHaveAddressesAssigned(t, c, timeouts, types.NamespacedName{Namespace: "default", Name: "assigned"},
			metav1.ConditionTrue, string(gatewayv1.GatewayReasonAddressesAssigned))
	})
	for _, name := range []string{"not-assigned", "not-usable"} {
		t.Run("Programmed=False accepts reason of "+name, func(t *testing.T) {
			GatewayMustNotBeProgrammedForAddresses(t, c, timeouts, types.NamespacedName{Namespace: "default", Name: name})
		})
	}
	t.Run("the reason found is returned", func(t *testing.T) {
		reason := GatewayMustHaveConditionReasonIn(t, c, timeouts, types.NamespacedName{Namespace: "default", Name: "not-usable"},
			gatewayv1.GatewayConditionProgrammed, metav1.ConditionFalse,
			string(gatewayv1.GatewayReasonAddressNotAssigned), string(gatewayv1.GatewayReasonAddressNotUsable))
		require.Equal(t, string(gatewayv1.GatewayReasonAddressNotUsable), reason)
	})

	t.Run("matching status addresses are returned with the Gateway", func(t *testing.T) {
		gw := GatewayMustHaveStatusAddresses(t, c, timeouts, types.NamespacedName{Namespace: "default", Name: "addressed"}, "waiting for addresses",
			func(address gatewayv1.GatewayStatusAddress) bool { return address.Value == "10.96.0.1" })
		require.Equal(t, "addressed", gw.Name)
		require.Len(t, gw.Status.Addresses, 1)
	})
}
