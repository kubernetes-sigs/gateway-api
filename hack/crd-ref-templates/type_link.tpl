{{- define "type_link" -}}
{{- $t := .type -}}
{{- $typeAnchors := .typeAnchors -}}
{{- $rendered := markdownRenderTypeLink $t -}}
{{- $anchor := get $typeAnchors (printf "%s|%s" $t.Package $t.Name) -}}
{{- if and $anchor (contains "](#" $rendered) -}}
[{{ $t.Name }}](#{{ $anchor }})
{{- else -}}
{{- $rendered -}}
{{- end -}}
{{- end -}}

{{- define "type_ref" -}}
{{- $t := .type -}}
{{- $typeAnchors := .typeAnchors -}}
{{- $str := $t.String -}}
{{- if hasPrefix "map[" $str -}}
object (keys:{{ template "type_ref" (dict "type" $t.KeyType "typeAnchors" $typeAnchors) }}, values:{{ template "type_ref" (dict "type" $t.ValueType "typeAnchors" $typeAnchors) }})
{{- else if hasPrefix "[]" $str -}}
{{ template "type_ref" (dict "type" $t.UnderlyingType "typeAnchors" $typeAnchors) }} array
{{- else -}}
{{ template "type_link" (dict "type" $t "typeAnchors" $typeAnchors) }}
{{- end -}}
{{- end -}}
