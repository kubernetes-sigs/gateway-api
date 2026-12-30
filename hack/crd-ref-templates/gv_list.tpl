{{- define "gvList" -}}
{{- $groupVersions := . -}}
{{- $typeAnchors := dict -}}
{{- $unqualifiedOwner := dict -}}
{{- range $gv := $groupVersions -}}
{{- range $t := $gv.SortedTypes -}}
{{- if markdownShouldRenderType $t -}}
{{- $anchor := printf "%s-%s" $gv.GroupVersionString $t.Name | markdownSafeID -}}
{{- $_ := set $typeAnchors (printf "%s|%s" $t.Package $t.Name) $anchor -}}
{{- $short := lower $t.Name -}}
{{- if or (not (hasKey $unqualifiedOwner $short)) (eq $gv.GroupVersionString "gateway.networking.k8s.io/v1") -}}
{{- $_ := set $unqualifiedOwner $short $gv.GroupVersionString -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
---
title: "API Reference"
linkTitle: LINK_TITLE_PLACEHOLDER
weight: WEIGHT_PLACEHOLDER
---

{{- range $groupVersions }}
- {{ markdownRenderGVLink . }}
{{- end }}

{{ range $groupVersions }}
{{ template "gvDetails" (dict "gv" . "typeAnchors" $typeAnchors "unqualifiedOwner" $unqualifiedOwner) }}
{{ end }}

{{- end -}}