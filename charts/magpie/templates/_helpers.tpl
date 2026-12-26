{{/*
magpie.validate fails the render on values magpie can't run safely with.
*/}}
{{- define "magpie.validate" -}}
{{- $secret := .Values.existingSecret | default dict -}}
{{- $names := list -}}
{{- range .Values.extraEnvs -}}
{{- $names = append $names .name -}}
{{- end -}}
{{- if and $secret.enabled (not $secret.name) -}}
{{- fail "magpie: existingSecret.enabled needs existingSecret.name" -}}
{{- end -}}
{{- if not (or $secret.enabled (has "MAGPIE_WEB_KEY" $names)) -}}
{{- fail "magpie: the browser UI needs MAGPIE_WEB_KEY (16+ characters). Set existingSecret.enabled and existingSecret.name to a Secret holding it, or add MAGPIE_WEB_KEY to extraEnvs." -}}
{{- end -}}
{{- if gt (int (.Values.replicaCount | default 1)) 1 -}}
{{- fail "magpie: replicaCount must be 0 or 1. One magpie runs on the /config volume." -}}
{{- end -}}
{{- end }}
