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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStandardizePath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "standard gateway api type",
			in:   "sigs.k8s.io/gateway-api/apis/v1.Gateway",
			want: "io.k8s.networking.gateway.v1.Gateway",
		},
		{
			name: "experimental apisx type",
			in:   "sigs.k8s.io/gateway-api/apisx/v1alpha1.XBackendTrafficPolicy",
			want: "io.x-k8s.networking.gateway.v1alpha1.XBackendTrafficPolicy",
		},
		{
			name: "inference api type",
			in:   "sigs.k8s.io/gateway-api/apis/ai/inference/v1.InferencePool",
			want: "io.k8s.networking.inference.v1.InferencePool",
		},
		{
			name: "apimachinery meta type",
			in:   "k8s.io/apimachinery/pkg/apis/meta/v1.ObjectMeta",
			want: "io.k8s.apimachinery.pkg.apis.meta.v1.ObjectMeta",
		},
		{
			name: "apimachinery runtime type",
			in:   "k8s.io/apimachinery/pkg/runtime.RawExtension",
			want: "io.k8s.apimachinery.pkg.runtime.RawExtension",
		},
		{
			name: "unmatched path returned unchanged",
			in:   "example.com/pkg/v1.Custom",
			want: "example.com/pkg/v1.Custom",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, standardizePath(tc.in))
		})
	}
}
