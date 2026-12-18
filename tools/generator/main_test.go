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
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	apiext "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-tools/pkg/crd"
	"sigs.k8s.io/controller-tools/pkg/loader"
	"sigs.k8s.io/controller-tools/pkg/markers"

	"sigs.k8s.io/gateway-api/pkg/consts"
)

func TestMarshalCRDManifestOmitsTopLevelStatus(t *testing.T) {
	t.Parallel()

	crd := apiext.CustomResourceDefinition{
		APIVersion: apiext.SchemeGroupVersion.String(),
		Kind:       "CustomResourceDefinition",
		Name:       "httproutes.gateway.networking.k8s.io",
		Spec: apiext.CustomResourceDefinitionSpec{
			Group: "gateway.networking.k8s.io",
			Names: apiext.CustomResourceDefinitionNames{
				Plural: "httproutes",
				Kind:   "HTTPRoute",
			},
			Scope: "Namespaced",
		},
		Status: apiext.CustomResourceDefinitionStatus{
			Conditions:     nil,
			StoredVersions: nil,
		},
	}

	out, err := marshalCRDManifest(crd)
	if err != nil {
		t.Fatalf("marshalCRDManifest returned error: %v", err)
	}

	yaml := string(out)
	if strings.Contains(yaml, "\nstatus:\n") || strings.HasPrefix(yaml, "status:\n") {
		t.Fatalf("expected top-level status to be omitted, got:\n%s", yaml)
	}
	if strings.Contains(yaml, "\nTypeMeta:\n") || strings.HasPrefix(yaml, "TypeMeta:\n") {
		t.Fatalf("expected type metadata to stay inlined, got:\n%s", yaml)
	}
	if !strings.Contains(yaml, "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata:\n") {
		t.Fatalf("expected top-level apiVersion/kind metadata, got:\n%s", yaml)
	}
	if !strings.Contains(yaml, "\nspec:\n") {
		t.Fatalf("expected spec to be present, got:\n%s", yaml)
	}
}

func TestGatewayValidationItemsMarkerGeneratesSchema(t *testing.T) {
	parser, pkg := newValidationTestParser(t)
	info := parser.LookupType(pkg, "HTTPRouteSpec")
	if info == nil {
		t.Fatal("HTTPRouteSpec was not loaded")
	}
	for i := range info.Fields {
		if info.Fields[i].Name == "Hostnames" {
			info.Fields[i].Doc += "\n<gateway:experimental:validation:items:MaxLength=88>"
		}
	}

	if err := applyGatewayTypeValidations(parser, "experimental"); err != nil {
		t.Fatalf("apply Gateway validations: %v", err)
	}
	ident := crd.TypeIdent{Package: pkg, Name: "HTTPRouteSpec"}
	schema := parser.Schemata[ident]
	hostnames := schema.Properties["hostnames"]
	if hostnames.Items == nil || hostnames.Items.Schema == nil {
		t.Fatal("expected hostnames item schema")
	}
	if got := hostnames.Items.Schema.MaxLength; got == nil || *got != 88 {
		t.Fatalf("expected hostnames item maxLength 88, got %v", got)
	}
}

func TestGatewayValidationTypeMarkerGeneratesSchemaForItsChannel(t *testing.T) {
	for _, tc := range []struct {
		channel string
		want    int64
	}{
		{channel: "standard", want: 77},
		{channel: "experimental", want: 88},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			parser, pkg := newValidationTestParser(t)
			info := parser.LookupType(pkg, "Hostname")
			if info == nil {
				t.Fatal("Hostname was not loaded")
			}
			info.Doc += "\n<gateway:standard:validation:MaxLength=77>" +
				"\n<gateway:experimental:validation:MaxLength=88>"

			if err := applyGatewayTypeValidations(parser, tc.channel); err != nil {
				t.Fatalf("apply Gateway validations: %v", err)
			}
			schema := parser.Schemata[crd.TypeIdent{Package: pkg, Name: "Hostname"}]
			if got := schema.MaxLength; got == nil || *got != tc.want {
				t.Fatalf("expected %s channel maxLength %d, got %v", tc.channel, tc.want, got)
			}
		})
	}
}

func TestGatewayExactlyOneOfGeneratesTypeValidation(t *testing.T) {
	parser, pkg := newValidationTestParser(t)
	info := parser.LookupType(pkg, "GatewaySpecAddress")
	if info == nil {
		t.Fatal("GatewaySpecAddress was not loaded")
	}
	info.Doc += "\n<gateway:experimental:validation:ExactlyOneOf=type;value>"

	if err := applyGatewayTypeValidations(parser, "experimental"); err != nil {
		t.Fatalf("apply Gateway validations: %v", err)
	}
	schema := parser.Schemata[crd.TypeIdent{Package: pkg, Name: "GatewaySpecAddress"}]
	for _, validation := range schema.XValidations {
		if validation.Message == "exactly one of the fields in [type value] must be set" &&
			strings.Contains(validation.Rule, "has(self.type)") && strings.Contains(validation.Rule, "has(self.value)") {
			return
		}
	}
	t.Fatalf("expected ExactlyOneOf validation in schema, got %+v", schema.XValidations)
}

func TestGatewayValidationRejectsUnterminatedTag(t *testing.T) {
	parser, pkg := newValidationTestParser(t)
	info := parser.LookupType(pkg, "Hostname")
	if info == nil {
		t.Fatal("Hostname was not loaded")
	}
	info.Doc += "\n<gateway:experimental:validation:MaxLength=88"

	if err := applyGatewayTypeValidations(parser, "experimental"); err == nil || !strings.Contains(err.Error(), "unterminated validation tag") {
		t.Fatalf("expected unterminated validation tag error, got %v", err)
	}
}

func newValidationTestParser(t *testing.T) (*crd.Parser, *loader.Package) {
	t.Helper()
	roots, err := loader.LoadRoots("sigs.k8s.io/gateway-api/apis/v1")
	if err != nil {
		t.Fatalf("load API package: %v", err)
	}
	generator := &crd.Generator{}
	parser := &crd.Parser{
		Collector: &markers.Collector{Registry: &markers.Registry{}},
		Checker: &loader.TypeChecker{
			NodeFilters: []loader.NodeFilter{generator.CheckFilter()},
		},
	}
	if err := generator.RegisterMarkers(parser.Collector.Registry); err != nil {
		t.Fatalf("register CRD markers: %v", err)
	}
	crd.AddKnownTypes(parser)
	parser.NeedPackage(roots[0])
	return parser, roots[0]
}

// vapFixture mimics the structure of the hand-maintained VAP manifests: the
// bundle-version annotation appears on annotation lines in two documents and
// inside a CEL expression, and the standard-channel prohibition pattern
// matches versions up to v1.4.x.
const vapFixture = `apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  annotations:
    gateway.networking.k8s.io/bundle-version: v0.0.0-dev
  name: safe-upgrades.gateway.networking.k8s.io
spec:
  validations:
    - expression: "!matches(object.metadata.annotations['gateway.networking.k8s.io/bundle-version'], 'v1.[0-4].\\\\d+')"
      message: "Installing CRDs matching v1.[0-4]. is prohibited."
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  annotations:
    gateway.networking.k8s.io/bundle-version: v0.0.0-dev
  name: safe-upgrades.gateway.networking.k8s.io
`

func TestUpdateVAPManifestStandardChannel(t *testing.T) {
	t.Parallel()

	manifest, err := updateVAPManifest(vapFixture, "standard", "v1.6.0")
	if err != nil {
		t.Fatalf("updateVAPManifest returned error: %v", err)
	}

	annotationLine := fmt.Sprintf("%s: v1.6.0", consts.BundleVersionAnnotation)
	if got := strings.Count(manifest, annotationLine); got != 2 {
		t.Errorf("expected annotation to be updated in both documents, found %d occurrences of %q in:\n%s", got, annotationLine, manifest)
	}
	if strings.Contains(manifest, "v0.0.0-dev") {
		t.Errorf("expected all placeholder versions to be replaced, got:\n%s", manifest)
	}
	if strings.Contains(manifest, "v1.[0-4].") {
		t.Errorf("expected prohibition range v1.[0-4]. to be bumped, got:\n%s", manifest)
	}
	if got := strings.Count(manifest, "v1.[0-5]."); got != 2 {
		t.Errorf("expected prohibition range v1.[0-5]. in expression and message, found %d occurrences in:\n%s", got, manifest)
	}
}

func TestUpdateVAPManifestExperimentalChannelLeavesProhibitionUntouched(t *testing.T) {
	t.Parallel()

	manifest, err := updateVAPManifest(vapFixture, "experimental", "v1.6.0")
	if err != nil {
		t.Fatalf("updateVAPManifest returned error: %v", err)
	}

	annotationLine := fmt.Sprintf("%s: v1.6.0", consts.BundleVersionAnnotation)
	if got := strings.Count(manifest, annotationLine); got != 2 {
		t.Errorf("expected annotation to be updated in both documents, found %d occurrences of %q in:\n%s", got, annotationLine, manifest)
	}
	if got := strings.Count(manifest, "v1.[0-4]."); got != 2 {
		t.Errorf("expected prohibition range to be left untouched on experimental channel, found %d occurrences of v1.[0-4]. in:\n%s", got, manifest)
	}
}

func TestUpdateVAPManifestDoesNotTouchCELAnnotationKey(t *testing.T) {
	t.Parallel()

	manifest, err := updateVAPManifest(vapFixture, "standard", "v1.6.0")
	if err != nil {
		t.Fatalf("updateVAPManifest returned error: %v", err)
	}

	// The annotation key inside the CEL expression must survive as a map
	// lookup, not be rewritten like an annotation line.
	celLookup := fmt.Sprintf("object.metadata.annotations['%s']", consts.BundleVersionAnnotation)
	if !strings.Contains(manifest, celLookup) {
		t.Errorf("expected CEL annotation lookup %q to be preserved, got:\n%s", celLookup, manifest)
	}
}

func TestUpdateVAPManifestSkipsDevBundleVersion(t *testing.T) {
	t.Parallel()

	manifest, err := updateVAPManifest(vapFixture, "standard", "v0.0.0-dev")
	if err != nil {
		t.Fatalf("expected dev bundle version to be skipped, got error: %v", err)
	}
	if manifest != vapFixture {
		t.Errorf("expected manifest to be unchanged for dev bundle version, got:\n%s", manifest)
	}
}

func TestShouldGenerateCRD(t *testing.T) {
	t.Parallel()

	inferencePool := schema.GroupKind{Group: "inference.networking.k8s.io", Kind: "InferencePool"}
	aiPolicy := schema.GroupKind{Group: "ai.gateway.networking.k8s.io", Kind: "AccessPolicy"}
	aiGatewayCollision := schema.GroupKind{Group: "ai.gateway.networking.k8s.io", Kind: "Gateway"}
	httpRoute := schema.GroupKind{Group: "gateway.networking.k8s.io", Kind: "HTTPRoute"}
	xBackend := schema.GroupKind{Group: "gateway.networking.x-k8s.io", Kind: "XBackend"}

	tests := []struct {
		name      string
		channel   string
		withAI    bool
		groupKind schema.GroupKind
		want      bool
	}{
		{name: "InferencePool excluded from standard", channel: "standard", withAI: false, groupKind: inferencePool, want: false},
		{name: "InferencePool included in standard-with-ai", channel: "standard", withAI: true, groupKind: inferencePool, want: true},
		{name: "InferencePool excluded from experimental", channel: "experimental", withAI: false, groupKind: inferencePool, want: false},
		{name: "InferencePool included in experimental-with-ai", channel: "experimental", withAI: true, groupKind: inferencePool, want: true},
		{name: "experimental AI CRD excluded from standard", channel: "standard", withAI: false, groupKind: aiPolicy, want: false},
		{name: "experimental AI CRD excluded from standard-with-ai", channel: "standard", withAI: true, groupKind: aiPolicy, want: false},
		{name: "experimental AI CRD excluded from experimental", channel: "experimental", withAI: false, groupKind: aiPolicy, want: false},
		{name: "experimental AI CRD included in experimental-with-ai", channel: "experimental", withAI: true, groupKind: aiPolicy, want: true},
		{name: "AI CRD colliding with core standard Kind excluded from standard-with-ai", channel: "standard", withAI: true, groupKind: aiGatewayCollision, want: false},
		{name: "HTTPRoute included in standard", channel: "standard", withAI: false, groupKind: httpRoute, want: true},
		{name: "HTTPRoute included in standard-with-ai", channel: "standard", withAI: true, groupKind: httpRoute, want: true},
		{name: "HTTPRoute included in experimental", channel: "experimental", withAI: false, groupKind: httpRoute, want: true},
		{name: "HTTPRoute included in experimental-with-ai", channel: "experimental", withAI: true, groupKind: httpRoute, want: true},
		{name: "XBackend excluded from standard", channel: "standard", withAI: false, groupKind: xBackend, want: false},
		{name: "XBackend excluded from standard-with-ai", channel: "standard", withAI: true, groupKind: xBackend, want: false},
		{name: "XBackend included in experimental", channel: "experimental", withAI: false, groupKind: xBackend, want: true},
		{name: "XBackend included in experimental-with-ai", channel: "experimental", withAI: true, groupKind: xBackend, want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldGenerateCRD(tc.channel, tc.withAI, tc.groupKind); got != tc.want {
				t.Errorf("shouldGenerateCRD(%q, %t, %v) = %t, want %t", tc.channel, tc.withAI, tc.groupKind, got, tc.want)
			}
		})
	}
}

func TestDiffCRDManifests(t *testing.T) {
	t.Parallel()

	base := map[string][]byte{
		"gateway.networking.k8s.io_gateways.yaml":   []byte("same"),
		"gateway.networking.k8s.io_httproutes.yaml": []byte("base-httproute"),
		"gateway.networking.k8s.io_onlybase.yaml":   []byte("base-only"),
	}
	overlay := map[string][]byte{
		"gateway.networking.k8s.io_gateways.yaml":         []byte("same"),
		"gateway.networking.k8s.io_httproutes.yaml":       []byte("ai-httproute"),
		"inference.networking.k8s.io_inferencepools.yaml": []byte("inferencepool"),
	}

	got := diffCRDManifests(base, overlay)
	if len(got) != 2 {
		t.Fatalf("len(diffCRDManifests) = %d, want 2 (keys: %v)", len(got), slices.Sorted(maps.Keys(got)))
	}
	if _, exists := got["gateway.networking.k8s.io_gateways.yaml"]; exists {
		t.Errorf("unchanged core CRD should be omitted from diff")
	}
	if _, exists := got["gateway.networking.k8s.io_onlybase.yaml"]; exists {
		t.Errorf("base-only CRD should not appear in diff")
	}
	if string(got["gateway.networking.k8s.io_httproutes.yaml"]) != "ai-httproute" {
		t.Errorf("overridden core CRD = %q, want %q", got["gateway.networking.k8s.io_httproutes.yaml"], "ai-httproute")
	}
	if string(got["inference.networking.k8s.io_inferencepools.yaml"]) != "inferencepool" {
		t.Errorf("new AI CRD = %q, want %q", got["inference.networking.k8s.io_inferencepools.yaml"], "inferencepool")
	}
}

func TestWriteCRDManifests(t *testing.T) {
	t.Parallel()

	t.Run("prunes stale overlay CRDs while preserving non-CRD files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		preserved := map[string]string{
			"OWNERS":             "approvers:\n- gateway-api-ai-leads\n",
			"kustomization.yaml": "resources: []\n",
			"gateway.networking.k8s.io_vap_custom.yaml": "kind: ValidatingAdmissionPolicy\n",
		}
		for name, body := range preserved {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatalf("seed %s: %v", name, err)
			}
		}
		staleFile := filepath.Join(dir, "gateway.networking.k8s.io_httproutes.yaml")
		if err := os.WriteFile(staleFile, []byte("stale-override"), 0o600); err != nil {
			t.Fatalf("seed stale file: %v", err)
		}

		manifests := map[string][]byte{
			"inference.networking.k8s.io_inferencepools.yaml": []byte("inferencepool"),
		}
		if err := writeCRDManifests(dir, "v1.8.0", manifests, true); err != nil {
			t.Fatalf("writeCRDManifests returned error: %v", err)
		}

		if _, err := os.Stat(staleFile); !os.IsNotExist(err) {
			t.Errorf("expected stale file %s to be removed, stat err = %v", staleFile, err)
		}
		for name := range preserved {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Errorf("expected %s to be preserved, stat err = %v", name, err)
			}
		}
		got, err := os.ReadFile(filepath.Join(dir, "inference.networking.k8s.io_inferencepools.yaml"))
		if err != nil {
			t.Fatalf("read written CRD: %v", err)
		}
		if string(got) != "inferencepool" {
			t.Errorf("written CRD = %q, want %q", got, "inferencepool")
		}
	})

	t.Run("keeps existing files when pruneStale is false", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		existing := filepath.Join(dir, "gateway.networking.k8s.io_extra.yaml")
		if err := os.WriteFile(existing, []byte("existing"), 0o600); err != nil {
			t.Fatalf("seed existing file: %v", err)
		}

		manifests := map[string][]byte{
			"gateway.networking.k8s.io_gateways.yaml": []byte("gateway"),
		}
		if err := writeCRDManifests(dir, "v1.8.0", manifests, false); err != nil {
			t.Fatalf("writeCRDManifests returned error: %v", err)
		}
		if _, err := os.Stat(existing); err != nil {
			t.Errorf("expected %s to remain when pruneStale=false, stat err = %v", existing, err)
		}
	})
}

func TestSetCRDAnnotations(t *testing.T) {
	t.Parallel()

	const gieApproval = "https://github.com/kubernetes-sigs/gateway-api-inference-extension/pull/1173"

	t.Run("uses group bundle-version, omits gateway channel annotations, and preserves API approval link on AI CRDs", func(t *testing.T) {
		t.Parallel()
		c := &apiext.CustomResourceDefinition{
			Spec: apiext.CustomResourceDefinitionSpec{
				Group: "inference.networking.k8s.io",
			},
		}
		c.Annotations = map[string]string{
			apiext.KubeAPIApprovedAnnotation: gieApproval,
			consts.BundleVersionAnnotation:   "v0.0.0-stale",
			consts.ChannelAnnotation:         "standard",
		}
		setCRDAnnotations(c, "standard", "v1.8.0")
		if got := c.Annotations["inference.networking.k8s.io/bundle-version"]; got != "v1.8.0" {
			t.Errorf("inference.networking.k8s.io/bundle-version = %q, want %q", got, "v1.8.0")
		}
		if _, exists := c.Annotations[consts.BundleVersionAnnotation]; exists {
			t.Errorf("unexpected %s annotation on AI CRD", consts.BundleVersionAnnotation)
		}
		if _, exists := c.Annotations[consts.ChannelAnnotation]; exists {
			t.Errorf("unexpected %s annotation on AI CRD", consts.ChannelAnnotation)
		}
		if got := c.Annotations[apiext.KubeAPIApprovedAnnotation]; got != gieApproval {
			t.Errorf("api-approved = %q, want %q", got, gieApproval)
		}
	})

	t.Run("defaults API approval link and sets group bundle-version on new AI groups", func(t *testing.T) {
		t.Parallel()
		for _, annotations := range []map[string]string{
			nil,
			{apiext.KubeAPIApprovedAnnotation: ""},
		} {
			c := &apiext.CustomResourceDefinition{
				Spec: apiext.CustomResourceDefinitionSpec{
					Group: "ai.gateway.networking.k8s.io",
				},
			}
			c.Annotations = annotations
			setCRDAnnotations(c, "experimental", "v1.8.0")
			if got := c.Annotations["ai.gateway.networking.k8s.io/bundle-version"]; got != "v1.8.0" {
				t.Errorf("ai.gateway.networking.k8s.io/bundle-version = %q, want %q", got, "v1.8.0")
			}
			if got := c.Annotations[apiext.KubeAPIApprovedAnnotation]; got != consts.ApprovalLink {
				t.Errorf("api-approved = %q, want %q", got, consts.ApprovalLink)
			}
		}
	})

	t.Run("sets gateway annotations and overwrites API approval link on core CRDs", func(t *testing.T) {
		t.Parallel()
		c := &apiext.CustomResourceDefinition{
			Spec: apiext.CustomResourceDefinitionSpec{
				Group: "gateway.networking.k8s.io",
			},
		}
		c.Annotations = map[string]string{
			apiext.KubeAPIApprovedAnnotation: gieApproval,
		}
		setCRDAnnotations(c, "standard", "v1.8.0")
		if got := c.Annotations[consts.BundleVersionAnnotation]; got != "v1.8.0" {
			t.Errorf("bundle-version = %q, want %q", got, "v1.8.0")
		}
		if got := c.Annotations[consts.ChannelAnnotation]; got != "standard" {
			t.Errorf("channel = %q, want %q", got, "standard")
		}
		if got := c.Annotations[apiext.KubeAPIApprovedAnnotation]; got != consts.ApprovalLink {
			t.Errorf("api-approved = %q, want %q", got, consts.ApprovalLink)
		}
	})
}
