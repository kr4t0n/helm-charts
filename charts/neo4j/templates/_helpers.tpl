{{/*
Image reference: common.image ("<repository>:<tag or appVersion>"), plus
"@<digest>" when image.digest is set.
*/}}
{{- define "neo4j.image" -}}
{{- $ref := include "common.image" . -}}
{{- with .Values.image.digest -}}
{{- printf "%s@%s" $ref . -}}
{{- else -}}
{{- $ref -}}
{{- end -}}
{{- end }}

{{/*
Name of the Secret holding the password.
*/}}
{{- define "neo4j.secretName" -}}
{{- required "neo4j: set auth.existingSecret to a Secret holding the password of the neo4j login" .Values.auth.existingSecret -}}
{{- end }}
