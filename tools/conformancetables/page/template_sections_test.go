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
