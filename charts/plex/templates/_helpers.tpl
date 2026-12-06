{{/*
plex.validateMetrics — validate the `metrics` values when `metrics.enabled` is
true. A sidecar that fails to start or exits 2 on bad config marks the whole
pod not Ready and removes Plex from its Service and Ingress, so catch invalid
settings at render time.
*/}}
{{- define "plex.validateMetrics" -}}
{{- $m := .Values.metrics | default dict -}}
{{- if $m.enabled -}}
{{- $token := $m.token | default dict -}}
{{- $secret := $token.existingSecret -}}
{{- if not $secret -}}
{{- fail "plex: set metrics.token.existingSecret to a Secret holding the server's X-Plex-Token when metrics.enabled is true (separate from existingSecret)" -}}
{{- end -}}
{{- $secretKey := $token.existingSecretKey -}}
{{- if not $secretKey -}}
{{- fail "plex: metrics.token.existingSecretKey must not be empty when metrics.enabled is true" -}}
{{- end -}}
{{- if and .Values.existingSecret .Values.existingSecret.enabled (eq (toString $secret) (toString .Values.existingSecret.name)) -}}
{{- fail "plex: metrics.token.existingSecret must be a Secret of its own, not existingSecret.name (which is loaded into Plex's environment via envFrom)" -}}
{{- end -}}
{{- $img := $m.image | default dict -}}
{{- if not $img.repository -}}
{{- fail "plex: metrics.image.repository must not be empty when metrics.enabled is true" -}}
{{- end -}}
{{- if not $img.tag -}}
{{- fail "plex: metrics.image.tag must not be empty when metrics.enabled is true" -}}
{{- end -}}
{{- $portStr := toString $m.port -}}
{{- if not (and (regexMatch "^[1-9][0-9]*$" $portStr) (le (int $m.port) 65535)) -}}
{{- fail (printf "plex: metrics.port must be an integer between 1 and 65535, got %v" $m.port) -}}
{{- end -}}
{{- $port := int $m.port -}}
{{- if eq $port (int .Values.service.port) -}}
{{- fail (printf "plex: metrics.port (%d) collides with service.port (%d)" $port (int .Values.service.port)) -}}
{{- end -}}
{{- range (.Values.extraPorts | default list) -}}
{{- if and (eq (upper (default "TCP" .protocol)) "TCP") (eq (int .containerPort) $port) -}}
{{- fail (printf "plex: metrics.port (%d) collides with extraPorts TCP port %d" $port (int .containerPort)) -}}
{{- end -}}
{{- end -}}
{{- $svc := .Values.service | default dict -}}
{{- range ($svc.extraPorts | default list) -}}
{{- if eq (toString .name) "metrics" -}}
{{- fail "plex: service.extraPorts already defines a port named \"metrics\"; remove it or disable metrics" -}}
{{- end -}}
{{- if and (eq (upper (default "TCP" .protocol)) "TCP") (eq (int .port) $port) -}}
{{- fail (printf "plex: metrics.port (%d) collides with service.extraPorts TCP port %d" $port (int .port)) -}}
{{- end -}}
{{- end -}}
{{- range (.Values.extraContainers | default list) -}}
{{- if eq (toString .name) "plex-exporter" -}}
{{- fail "plex: extraContainers already defines a container named \"plex-exporter\"; rename it or disable metrics" -}}
{{- end -}}
{{- end -}}
{{- $interval := toString $m.refreshInterval -}}
{{- if not (and (regexMatch "^\\+?(([0-9]+(\\.[0-9]*)?|\\.[0-9]+)(ns|us|ms|s|m|h))+$" $interval) (regexMatch "[1-9]" $interval)) -}}
{{- fail (printf "plex: metrics.refreshInterval must be a positive Go duration with a unit, such as 30s or 60s, got %q" $interval) -}}
{{- end -}}
{{- end -}}
{{- end -}}
