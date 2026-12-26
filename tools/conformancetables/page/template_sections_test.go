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

package page

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
)

func TestTemplateSectionsAreIndependent(t *testing.T) {
	tmpl, err := template.New("page.md.tmpl").Delims("[[", "]]").ParseFS(templateFS, "templates/page.md.tmpl")
	if err != nil {
		t.Fatalf("parsing template: %v", err)
	}

	cases := []struct {
		name    string
		hasGRPC bool
		hasTLS  bool
	}{
		{"neither", false, false},
		{"grpc only", true, false},
		{"tls only", false, true},
		{"both", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := pageData{
				Title:       "v1.x",
				Weight:      10,
				HasGRPC:     tc.hasGRPC,
				HasTLS:      tc.hasTLS,
				GatewayHTTP: "HTTP_TABLE",
				GatewayGRPC: "GRPC_TABLE",
				GatewayTLS:  "TLS_TABLE",
				MeshHTTP:    "MESH_TABLE",
			}
			var buf bytes.Buffer
			if err := tmpl.Execute(&buf, data); err != nil {
				t.Fatalf("executing template: %v", err)
			}
			out := buf.String()

			check := func(label string, want bool, markers ...string) {
				for _, m := range markers {
					if got := strings.Contains(out, m); got != want {
						t.Errorf("%s: contains %q = %v, want %v", label, m, got, want)
					}
				}
			}
			check("GRPCRoute section", tc.hasGRPC, "### GRPCRoute", "GRPC_TABLE")
			check("TLSRoute section", tc.hasTLS, "### TLSRoute", "TLS_TABLE")
			check("always present", true, "HTTP_TABLE", "## Mesh Profile", "MESH_TABLE")

			if strings.Contains(out, "\n\n\n") {
				t.Errorf("output has 3+ consecutive newlines:\n%s", out)
			}
		})
	}
}
