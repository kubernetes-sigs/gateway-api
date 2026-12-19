{{- /*
Emits the generated manifests of one channel, verbatim, so tools/generator
stays the source of truth. The core files are everything named gateway*.yaml;
the safe-upgrades policy and the AI files are switched by values.
*/ -}}
{{- $paths := list }}
{{- range $path, $_ := .Files.Glob (printf "%s/gateway*.yaml" .Values.channel) }}
  {{- if or $.Values.safeUpgrades (not (contains "_vap_" $path)) }}
    {{- $paths = append $paths $path }}
  {{- end }}
{{- end }}
{{- if .Values.ai }}
  {{- $ai := list }}
  {{- range $path, $_ := .Files.Glob (printf "%s/inference*.yaml" $.Values.channel) }}
    {{- $ai = append $ai $path }}
  {{- end }}
  {{- if not $ai }}
    {{- fail (printf "ai is enabled but there are no AI manifests in the %s channel" $.Values.channel) }}
  {{- end }}
  {{- $paths = concat $paths $ai }}
{{- end }}
#
# Gateway API {{ title .Values.channel }} channel install
#
{{- range $paths }}
---
#
# config/crd/{{ . }}
#
{{ $.Files.Get . | trim }}
{{- end }}
