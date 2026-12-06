{{/*
jop.validate fails the render on values JOP can't start or run safely with.
*/}}
{{- define "jop.validate" -}}
{{- $secret := .Values.existingSecret | default dict -}}
{{- $names := list -}}
{{- range .Values.extraEnvs -}}
{{- $names = append $names .name -}}
{{- end -}}
{{- if has "JOP_PORT" $names -}}
{{- fail "jop: JOP_PORT is set by the chart from service.port and can't go in extraEnvs" -}}
{{- end -}}
{{- if and $secret.enabled (not $secret.name) -}}
{{- fail "jop: existingSecret.enabled needs existingSecret.name" -}}
{{- end -}}
{{- if not (or $secret.enabled (has "JOP_TOKEN" $names)) -}}
{{- fail "jop: JOP exits at startup without JOP_TOKEN (24+ characters). Set existingSecret.enabled and existingSecret.name to a Secret holding it, or add JOP_TOKEN to extraEnvs." -}}
{{- end -}}
{{- if gt (int (.Values.replicaCount | default 1)) 1 -}}
{{- fail "jop: replicaCount must be 0 or 1. JOP runs one server process per SQLite database." -}}
{{- end -}}
{{- end }}
