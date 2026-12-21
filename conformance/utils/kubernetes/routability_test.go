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
	"context"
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
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

func TestServiceCIDRPrefixes(t *testing.T) {
	want := []netip.Prefix{netip.MustParsePrefix("10.96.0.0/12"), netip.MustParsePrefix("fd00::/108")}
	require.Equal(t, want, ServiceCIDRPrefixes(t, nil, []string{"10.96.0.0/12", "fd00::/108"}))
	cs := clientsetfake.NewClientset(
		&networkingv1.ServiceCIDR{Name: "kubernetes", Spec: networkingv1.ServiceCIDRSpec{CIDRs: []string{"10.96.0.0/12", "fd00::/108"}}},
		&networkingv1.ServiceCIDR{Name: "extra", Spec: networkingv1.ServiceCIDRSpec{CIDRs: []string{"10.200.0.0/16"}}},
	)
	require.ElementsMatch(t, append(want, netip.MustParsePrefix("10.200.0.0/16")), ServiceCIDRPrefixes(t, cs, nil))
}

func TestAddressesMatchEntries(t *testing.T) {
	address := func(value string) gatewayv1.GatewayStatusAddress {
		return gatewayv1.GatewayStatusAddress{Type: ptr.To(gatewayv1.IPAddressType), Value: value}
	}
	statusAddresses := func(addresses ...gatewayv1.GatewayStatusAddress) []gatewayv1.GatewayStatusAddress { return addresses }
	requirements := func(entries ...GatewayAddressRequirement) []GatewayAddressRequirement { return entries }
	v4, v4Other, v6 := netip.MustParsePrefix("10.96.0.0/12"), netip.MustParsePrefix("10.200.0.0/16"), netip.MustParsePrefix("fd00::/108")
	cidrs := []netip.Prefix{v4, v4Other, v6}
	ip4, ip4b, ip4Other, ip6 := address("10.96.0.1"), address("10.96.0.2"), address("10.200.0.1"), address("fd00::1")
	cluster4 := routabilityTestAddress(ip4.Value, gatewayv1.GatewayAddressRoutabilityCluster)
	cluster4b := routabilityTestAddress(ip4b.Value, gatewayv1.GatewayAddressRoutabilityCluster)
	clusterOther := routabilityTestAddress(ip4Other.Value, gatewayv1.GatewayAddressRoutabilityCluster)
	default4 := routabilityTestAddress(ip4b.Value, gatewayv1.GatewayAddressRoutabilityDefault)
	cluster6, cluster6b := routabilityTestAddress(ip6.Value, gatewayv1.GatewayAddressRoutabilityCluster), routabilityTestAddress("fd00::2", gatewayv1.GatewayAddressRoutabilityCluster)
	any := func(gatewayv1.GatewayStatusAddress) bool { return true }
	cluster := func(a gatewayv1.GatewayStatusAddress) bool {
		return GatewayAddressMatchesRoutability(a, gatewayv1.GatewayAddressRoutabilityCluster, cidrs)
	}
	defaultOrCluster := func(a gatewayv1.GatewayStatusAddress) bool {
		return GatewayAddressMatchesDefault(a, true, cidrs)
	}
	req := func(match func(gatewayv1.GatewayStatusAddress) bool, families ...netip.Prefix) GatewayAddressRequirement {
		return GatewayAddressRequirement{Match: match, RequiredFamilies: families}
	}
	exact := func(value string) GatewayAddressRequirement {
		return req(func(a gatewayv1.GatewayStatusAddress) bool { return a.Value == value })
	}
	flexible := []GatewayAddressRequirement{req(any)}
	clusterV4, clusterDual := []GatewayAddressRequirement{req(cluster, v4)}, []GatewayAddressRequirement{req(cluster, cidrs...)}
	tests := []struct {
		name         string
		addresses    []gatewayv1.GatewayStatusAddress
		requirements []GatewayAddressRequirement
		want         bool
	}{
		{"one address", []gatewayv1.GatewayStatusAddress{ip4}, flexible, true},
		{"flexible dual-stack", []gatewayv1.GatewayStatusAddress{ip4, ip6}, flexible, true},
		{"one entry cannot use two of one family", []gatewayv1.GatewayStatusAddress{ip4, ip4Other}, flexible, false},
		{"duplicate IP", statusAddresses(ip4, ip4), requirements(req(any), req(any)), false},
		{"invalid IP", []gatewayv1.GatewayStatusAddress{address("not-an-ip")}, flexible, false},
		{"non-IP type", []gatewayv1.GatewayStatusAddress{{Type: ptr.To(gatewayv1.HostnameAddressType), Value: "gw.example.com"}}, flexible, false},
		{"unset type is IP", []gatewayv1.GatewayStatusAddress{{Value: ip4.Value}}, flexible, true},
		{"order-independent exact entries", statusAddresses(ip4b, ip4), requirements(exact(ip4.Value), exact(ip4b.Value)), true},
		{"unmatched status address", statusAddresses(ip4, ip4Other), requirements(exact(ip4.Value), exact("192.0.2.1")), false},
		{"Cluster rejects default routability", []gatewayv1.GatewayStatusAddress{default4}, clusterV4, false},
		{"Cluster rejects unconfigured family", []gatewayv1.GatewayStatusAddress{cluster6}, clusterV4, false},
		{"dual-stack Cluster requires both families", []gatewayv1.GatewayStatusAddress{cluster4}, clusterDual, false},
		{"dual-stack Cluster accepts one address per family", []gatewayv1.GatewayStatusAddress{cluster4, cluster6}, clusterDual, true},
		{"same-family ServiceCIDRs require one address", statusAddresses(clusterOther), requirements(req(cluster, v4, v4Other)), true},
		{"two distinct dual-stack entries", statusAddresses(cluster4, cluster6, cluster4b, cluster6b), requirements(clusterDual[0], clusterDual[0]), true},
		{"mixed flexible entry with dual-stack Cluster", statusAddresses(cluster6, default4, cluster4), requirements(req(defaultOrCluster), clusterDual[0]), true},
		{"mixed flexible entry before dual-stack Cluster", statusAddresses(default4, cluster6, cluster4), requirements(req(defaultOrCluster), clusterDual[0]), true},
		{"static exact address needs no second family", statusAddresses(cluster4), requirements(exact(ip4.Value)), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, addressesMatchEntries(tc.addresses, tc.requirements...))
		})
	}
	var got bool
	require.NotPanics(t, func() {
		got = addressesMatchEntries([]gatewayv1.GatewayStatusAddress{ip4}, GatewayAddressRequirement{})
	})
	require.False(t, got)
}

func TestGatewayAddressConditionHelpers(t *testing.T) {
	const generation = int64(2)
	cidrs := []netip.Prefix{netip.MustParsePrefix("10.96.0.0/12")}
	assignedReason := string(gatewayv1.GatewayReasonAddressesAssigned)
	notAssigned := string(gatewayv1.GatewayReasonAddressesNotAssigned)
	outside := routabilityTestAddress("203.0.113.9", gatewayv1.GatewayAddressRoutabilityDefault)
	rejection := GatewayStatusRequirement{
		AddressesAssignedStatus: metav1.ConditionFalse, AddressesAssignedReason: notAssigned,
		ProgrammedFalseReasons: []string{string(gatewayv1.GatewayReasonAddressNotAssigned), string(gatewayv1.GatewayReasonAddressNotUsable)},
	}
	cluster := routabilityTestAddress("10.96.0.1", gatewayv1.GatewayAddressRoutabilityCluster)
	defaultStatus := func(clusterClaimed bool) GatewayStatusRequirement {
		return GatewayStatusRequirement{
			AddressesAssignedStatus: metav1.ConditionTrue, AddressesAssignedReason: assignedReason,
			MatchStatusAddresses: func(addresses []gatewayv1.GatewayStatusAddress) bool {
				return len(addresses) == 1 && GatewayAddressMatchesDefault(addresses[0], clusterClaimed, cidrs)
			},
		}
	}
	assigned := func(addresses ...gatewayv1.GatewayStatusAddress) *gatewayv1.Gateway {
		return routabilityGateway(generation, generation, metav1.ConditionTrue, assignedReason, addresses...)
	}
	require.False(t, gatewayStatusMatches(routabilityRejection(generation, metav1.ConditionTrue, string(gatewayv1.GatewayReasonAddressNotAssigned)), rejection))
	require.False(t, gatewayStatusMatches(routabilityRejection(generation, metav1.ConditionFalse, "OtherReason"), rejection))
	require.True(t, gatewayStatusMatches(routabilityRejection(generation, metav1.ConditionFalse, string(gatewayv1.GatewayReasonAddressNotAssigned)), rejection))
	require.True(t, gatewayStatusMatches(routabilityRejection(generation, metav1.ConditionFalse, string(gatewayv1.GatewayReasonAddressNotUsable)), rejection))
	require.False(t, gatewayStatusMatches(assigned(), defaultStatus(true)))
	require.True(t, gatewayStatusMatches(assigned(outside), defaultStatus(true)))
	require.True(t, gatewayStatusMatches(assigned(cluster), defaultStatus(true)))
	require.False(t, gatewayStatusMatches(assigned(cluster), defaultStatus(false)))
}

func TestGatewayMustHaveStatusUsesOneFreshSnapshot(t *testing.T) {
	const generation = int64(2)
	cidrs := []netip.Prefix{netip.MustParsePrefix("10.96.0.0/12")}
	assignedReason := string(gatewayv1.GatewayReasonAddressesAssigned)
	partialReason := string(gatewayv1.GatewayReasonAddressesPartiallyAssigned)
	notAssignedReason := string(gatewayv1.GatewayReasonAddressesNotAssigned)
	expected := routabilityTestAddress("203.0.113.9", gatewayv1.GatewayAddressRoutabilityDefault)
	snapshots := []*gatewayv1.Gateway{
		routabilityGateway(generation, generation-1, metav1.ConditionTrue, assignedReason, expected),
		routabilityGateway(generation, generation, metav1.ConditionFalse, notAssignedReason, expected),
		routabilityGateway(generation, generation, metav1.ConditionFalse, partialReason,
			routabilityTestAddress("203.0.113.8", gatewayv1.GatewayAddressRoutabilityCluster)),
		routabilityGateway(generation, generation, metav1.ConditionFalse, partialReason,
			routabilityTestAddress(expected.Value, "example.com/unsupported")),
		routabilityGateway(generation, generation, metav1.ConditionFalse, partialReason, expected),
	}
	assigned := GatewayStatusRequirement{
		AddressesAssignedStatus: metav1.ConditionTrue, AddressesAssignedReason: assignedReason,
		MatchStatusAddresses: func(addresses []gatewayv1.GatewayStatusAddress) bool {
			return len(addresses) == 1 && GatewayAddressMatchesDefault(addresses[0], true, cidrs) && addresses[0].Value == expected.Value
		},
	}
	partial := GatewayStatusRequirement{
		AddressesAssignedStatus: metav1.ConditionFalse, AddressesAssignedReason: partialReason,
		AddressRequirements: []GatewayAddressRequirement{{Match: func(address gatewayv1.GatewayStatusAddress) bool {
			return GatewayAddressMatchesDefault(address, true, cidrs)
		}}},
	}
	scheme := runtime.NewScheme()
	require.NoError(t, gatewayv1.Install(scheme))
	reads := 0
	c := fake.NewClientBuilder().WithScheme(scheme).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(_ context.Context, _ client.WithWatch, _ client.ObjectKey, object client.Object, _ ...client.GetOption) error {
				index := min(reads, len(snapshots)-1)
				*object.(*gatewayv1.Gateway) = *snapshots[index]
				reads++
				return nil
			},
		}).Build()
	timeouts := config.TimeoutConfig{GatewayMustHaveAddress: time.Second, DefaultPollInterval: time.Millisecond}
	GatewayMustHaveStatus(t, c, timeouts, types.NamespacedName{Namespace: "default", Name: "gateway"}, "waiting for a coherent assignment", assigned, partial)
	require.Equal(t, len(snapshots), reads)
}

func routabilityTestAddress(value string, routability gatewayv1.GatewayAddressRoutabilityType) gatewayv1.GatewayStatusAddress {
	return gatewayv1.GatewayStatusAddress{
		Type: ptr.To(gatewayv1.IPAddressType), Value: value, Routability: ptr.To(routability),
	}
}

func routabilityGateway(generation, observed int64, status metav1.ConditionStatus, reason string, addresses ...gatewayv1.GatewayStatusAddress) *gatewayv1.Gateway {
	return &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "gateway", Namespace: "default", Generation: generation},
		Status: gatewayv1.GatewayStatus{
			Conditions: []metav1.Condition{{Type: string(gatewayv1.GatewayConditionAddressesAssigned), Status: status, Reason: reason, ObservedGeneration: observed}},
			Addresses:  addresses,
		},
	}
}

func routabilityRejection(generation int64, programmedStatus metav1.ConditionStatus, reason string) *gatewayv1.Gateway {
	gw := routabilityGateway(generation, generation, metav1.ConditionFalse, string(gatewayv1.GatewayReasonAddressesNotAssigned))
	gw.Status.Conditions = append(gw.Status.Conditions, metav1.Condition{
		Type: string(gatewayv1.GatewayConditionProgrammed), Status: programmedStatus, Reason: reason, ObservedGeneration: generation,
	})
	return gw
}
