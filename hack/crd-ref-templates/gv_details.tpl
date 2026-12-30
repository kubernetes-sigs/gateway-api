{{- define "gvDetails" -}}
{{- $gv := .gv -}}
{{- $typeAnchors := .typeAnchors -}}
{{- $unqualifiedOwner := .unqualifiedOwner -}}

## {{ $gv.GroupVersionString }}

{{ $gv.Doc }}

{{- if $gv.Kinds  }}
### Resource Types
{{- range $gv.SortedKinds }}
- {{ template "type_link" (dict "type" ($gv.TypeForKind .) "typeAnchors" $typeAnchors) }}
{{- end }}
{{ end }}

{{ range $gv.SortedTypes }}
{{ template "type" (dict "type" . "gv" $gv "typeAnchors" $typeAnchors "unqualifiedOwner" $unqualifiedOwner) }}
{{ end }}

{{- end -}}
