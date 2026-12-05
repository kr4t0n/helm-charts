{{/*
wxdl.validate fails the render on values that would undo the chart's guards.
*/}}
{{- define "wxdl.validate" -}}
{{- $cookie := .Values.sphCookie | default dict -}}
{{- $token := .Values.token | default dict -}}
{{- $_ := required "wxdl: set sphCookie.existingSecret to a Secret holding the Yuanbao web cookie under sphCookie.key (default cookie). Without it every share link fails." $cookie.existingSecret -}}
{{- if .Values.hostNetwork -}}
{{- fail "wxdl: hostNetwork must stay off. Upstream's API listens on 127.0.0.1 with no authentication, and on the node's network every process and hostNetwork pod on that node could reach it." -}}
{{- end -}}
{{- if or .Values.command .Values.args -}}
{{- fail "wxdl: command and args replace the gateway, which keeps upstream's API on loopback; unset them" -}}
{{- end -}}
{{- $managed := list "WXDL_LISTEN" "WXDL_DATA_DIR" "WXDL_SPH_COOKIE_FILE" "WXDL_TOKEN_FILE" -}}
{{- range .Values.extraEnvs -}}
{{- if has .name $managed -}}
{{- fail (printf "wxdl: %s is set by the chart and can't go in extraEnvs" .name) -}}
{{- end -}}
{{- end -}}
{{- if not $token.existingSecret -}}
{{- $why := "every caller resolves links on the cookie owner's Yuanbao account, which upstream warns may get it restricted; set token.existingSecret" -}}
{{- if and .Values.ingress .Values.ingress.enabled -}}
{{- fail (printf "wxdl: an ingress needs the gateway's token: %s" $why) -}}
{{- end -}}
{{- if not (eq (toString (.Values.service.type | default "ClusterIP")) "ClusterIP") -}}
{{- fail (printf "wxdl: a %s Service needs the gateway's token: %s" .Values.service.type $why) -}}
{{- end -}}
{{- if .Values.service.hostPort -}}
{{- fail (printf "wxdl: service.hostPort needs the gateway's token: %s" $why) -}}
{{- end -}}
{{- end -}}
{{- end }}
