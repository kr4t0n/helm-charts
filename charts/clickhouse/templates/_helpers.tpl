{{/*
Image reference: common.image ("<repository>:<tag or appVersion>"), plus
"@<digest>" when image.digest is set.
*/}}
{{- define "clickhouse.image" -}}
{{- $ref := include "common.image" . -}}
{{- with .Values.image.digest -}}
{{- printf "%s@%s" $ref . -}}
{{- else -}}
{{- $ref -}}
{{- end -}}
{{- end }}

{{/*
Name of the Secret holding the admin password.
*/}}
{{- define "clickhouse.secretName" -}}
{{- required "clickhouse: set auth.existingSecret to a Secret holding the admin password" .Values.auth.existingSecret -}}
{{- end }}

{{/*
Admin login. The image's entrypoint writes it as an XML element name.
*/}}
{{- define "clickhouse.username" -}}
{{- if not (regexMatch "^[A-Za-z_][A-Za-z0-9_-]*$" .Values.auth.username) -}}
{{- fail "clickhouse: auth.username must start with a letter or underscore and hold only letters, digits, underscores and hyphens" -}}
{{- end -}}
{{- .Values.auth.username -}}
{{- end }}
