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
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/conformance/utils/config"
)

func TestGatewayMustHaveConditionRetriesStaleStatus(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := gatewayv1.Install(scheme); err != nil {
		t.Fatal(err)
	}

	gateway := &gatewayv1.Gateway{
		ObjectMeta: metav1.ObjectMeta{Name: "gateway", Namespace: "default", Generation: 2},
		Status: gatewayv1.GatewayStatus{Conditions: []metav1.Condition{{
			Type:               "Accepted",
			Status:             metav1.ConditionTrue,
			ObservedGeneration: 1,
		}}},
	}

	// The status is stale on the first read and current afterwards.
	reads := 0
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(gateway).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				err := c.Get(ctx, key, obj, opts...)
				if gw, ok := obj.(*gatewayv1.Gateway); ok && err == nil {
					reads++
					if reads > 1 {
						gw.Status.Conditions[0].ObservedGeneration = gw.Generation
					}
				}
				return err
			},
		}).Build()

	timeoutConfig := config.TimeoutConfig{DefaultPollInterval: 10 * time.Millisecond, GatewayMustHaveCondition: 5 * time.Second}
	GatewayMustHaveCondition(t, fakeClient, timeoutConfig,
		types.NamespacedName{Name: "gateway", Namespace: "default"},
		metav1.Condition{Type: "Accepted", Status: metav1.ConditionTrue})
}
