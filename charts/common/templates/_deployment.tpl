{{/*
common.deployment — the standard single-container Deployment used by every
application chart. Per-app variation is driven entirely by values:

  image.{repository,tag,pullPolicy}   container image
  replicaCount                        replica count (default 1)
  strategy                            verbatim update strategy (see below)
  service.port                        primary container port (named "http")
  service.hostPort                    when true, also bind http on the host
  service.hostIP                      with hostPort, bind only this host address
  extraPorts                          additional container ports (list)
  workingDir                          optional container workingDir
  resources                           optional resource requests/limits
  existingSecret.{enabled,name}       optional envFrom secretRef
  extraEnvs                           optional env list
  probes.{startup,liveness,readiness} verbatim container probes (see below)
  podSecurityContext                  pod-level securityContext
  securityContext                     container-level securityContext
  persistence.{enabled,volumes}       map of named PVC-backed volumes
  extraVolumes / extraVolumeMounts    free-form additions
  extraInitContainers                 free-form initContainers (list)
  extraContainers                     free-form sidecar containers (list)
  command / args                      optional container command / args
  hostNetwork / dnsPolicy             optional pod networking
  shareProcessNamespace               optional; lets sidecars signal the app
  priorityClassName                   optional pod priority class
  automountServiceAccountToken        optional; false keeps the API token out
  podAnnotations / imagePullSecrets   optional pod-level settings
  nodeSelector / tolerations / affinity

Probes are passed through verbatim, so any probe kind works (httpGet, exec,
tcpSocket, grpc) without this template knowing about it. Each of the three is
independently optional; a chart that sets no `probes` renders exactly as before
they existed.

`podSecurityContext` lands on the pod (`spec.template.spec.securityContext`) and
`securityContext` on the container — the two are separate API objects with
different fields, following the `helm create` naming convention. Both are
verbatim and independently optional.

`strategy` is likewise verbatim. Leave it unset for the Kubernetes default
(RollingUpdate 25%/25%); set `type: Recreate` for a singleton app on a
ReadWriteOnce volume or a hostPort. At replicaCount 1 the default rounds to
maxSurge 1 / maxUnavailable 0, i.e. "create the replacement before retiring the
old pod" — which deadlocks against a volume the old pod still holds, or silently
runs two instances against the same state if both land on one node.

Define `startup` whenever `liveness` is set on an app with a slow first boot.
Without it, liveness starts counting immediately and will kill a container that
is still migrating a database or building an index — turning a slow start into
a crash loop against half-applied state.
*/}}
{{- define "common.deployment" -}}
apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "common.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "common.labels" . | nindent 4 }}
spec:
  {{- /* `default` would turn replicaCount 0 into 1. */}}
  replicas: {{ if kindIs "invalid" .Values.replicaCount }}1{{ else }}{{ .Values.replicaCount }}{{ end }}
  {{- with .Values.strategy }}
  strategy:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  selector:
    matchLabels:
      {{- include "common.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "common.labels" . | nindent 8 }}
      {{- with .Values.podAnnotations }}
      annotations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
    spec:
      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.podSecurityContext }}
      securityContext:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- /* `if` or `with` would drop false, the value this is set for. */}}
      {{- if hasKey .Values "automountServiceAccountToken" }}
      {{- $automount := .Values.automountServiceAccountToken }}
      {{- if kindIs "bool" $automount }}
      automountServiceAccountToken: {{ $automount }}
      {{- else if not (kindIs "invalid" $automount) }}
      {{- fail "automountServiceAccountToken must be true or false, or unset for the Kubernetes default" }}
      {{- end }}
      {{- end }}
      {{- with .Values.priorityClassName }}
      priorityClassName: {{ . }}
      {{- end }}
      {{- if .Values.hostNetwork }}
      hostNetwork: true
      {{- end }}
      {{- with .Values.dnsPolicy }}
      dnsPolicy: {{ . }}
      {{- end }}
      {{- if .Values.shareProcessNamespace }}
      shareProcessNamespace: true
      {{- end }}
      {{- with .Values.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.extraInitContainers }}
      initContainers:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ include "common.name" . }}
          image: {{ include "common.image" . | quote }}
          imagePullPolicy: {{ .Values.image.pullPolicy | default .Values.imagePullPolicy | default "IfNotPresent" }}
          {{- with .Values.securityContext }}
          securityContext:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .Values.workingDir }}
          workingDir: {{ . }}
          {{- end }}
          {{- with .Values.command }}
          command:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .Values.args }}
          args:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          ports:
            - name: http
              containerPort: {{ .Values.service.port }}
              protocol: TCP
              {{- if .Values.service.hostPort }}
              hostPort: {{ .Values.service.port }}
              {{- with .Values.service.hostIP }}
              hostIP: {{ . | quote }}
              {{- end }}
              {{- else if .Values.service.hostIP }}
              {{- fail "service.hostIP is set but service.hostPort is off: set service.hostPort: true to bind http on that address, or unset service.hostIP" }}
              {{- end }}
            {{- with .Values.extraPorts }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- with .Values.resources }}
          resources:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- if and .Values.existingSecret .Values.existingSecret.enabled }}
          envFrom:
            - secretRef:
                name: {{ .Values.existingSecret.name }}
          {{- end }}
          {{- with .Values.extraEnvs }}
          env:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .Values.probes }}
          {{- with .startup }}
          startupProbe:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .liveness }}
          livenessProbe:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .readiness }}
          readinessProbe:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- end }}
          {{- if or (and .Values.persistence .Values.persistence.enabled .Values.persistence.volumes) .Values.extraVolumeMounts }}
          volumeMounts:
            {{- if and .Values.persistence .Values.persistence.enabled }}
            {{- range $key, $cfg := .Values.persistence.volumes }}
            {{- range ($cfg.mounts | default (list $cfg)) }}
            - name: {{ $key }}-volume
              mountPath: {{ .mountPath }}
              {{- with .subPath }}
              subPath: {{ . }}
              {{- end }}
            {{- end }}
            {{- end }}
            {{- end }}
            {{- with .Values.extraVolumeMounts }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- end }}
        {{- with .Values.extraContainers }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- if or (and .Values.persistence .Values.persistence.enabled .Values.persistence.volumes) .Values.extraVolumes }}
      volumes:
        {{- if and .Values.persistence .Values.persistence.enabled }}
        {{- range $key, $cfg := .Values.persistence.volumes }}
        - name: {{ $key }}-volume
          persistentVolumeClaim:
            claimName: {{ include "common.pvcName" (dict "ctx" $ "key" $key "cfg" $cfg) }}
        {{- end }}
        {{- end }}
        {{- with .Values.extraVolumes }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- end }}
      {{- with .Values.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}
