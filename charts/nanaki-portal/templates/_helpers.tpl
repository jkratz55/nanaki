{{/* Labels of all objects. Call it with (dict "root" $ "component" "portal"). */}}
{{- define "nanaki-portal.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" }}
app.kubernetes.io/part-of: nanaki
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | replace "+" "_" | quote }}
{{ include "nanaki-portal.selector" . }}
{{- end }}

{{/* Labels that find the pods of a component. They can never change. */}}
{{- define "nanaki-portal.selector" -}}
app.kubernetes.io/name: nanaki-portal
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{- define "nanaki-portal.image" -}}
{{- if .Values.image.digest -}}
{{ .Values.image.repository }}@{{ .Values.image.digest }}
{{- else -}}
{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- end -}}
{{- end }}

{{/* What the pods of the Portal and of its Jobs have in common. */}}
{{- define "nanaki-portal.pod" -}}
# The Portal does not talk to Kubernetes (SPEC §17.9).
automountServiceAccountToken: false
enableServiceLinks: false
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  fsGroup: 65532
  fsGroupChangePolicy: OnRootMismatch
  seccompProfile: {type: RuntimeDefault}
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.priorityClassName }}
priorityClassName: {{ . }}
{{- end }}
{{- with .Values.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "nanaki-portal.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: {drop: [ALL]}
{{- end }}

{{/* The host in the public address. */}}
{{- define "nanaki-portal.publicHost" -}}
{{- $url := required "config.http.publicUrl is required, such as https://nanaki.example.com" (.Values.config.http).publicUrl -}}
{{- (urlParse $url).hostname -}}
{{- end }}

{{/* Whether changes go to Bitbucket, and not to the stand-in for development. */}}
{{- define "nanaki-portal.hasBitbucket" -}}
{{- if ne (dig "gitops" "provider" "bitbucket-datacenter" .Values.config) "local" }}true{{ end -}}
{{- end }}

{{/*
The Secrets that a container needs, as sources of a projected volume. Commands that only use
the database get only that one.
*/}}
{{- define "nanaki-portal.databaseSecret" -}}
- secret:
    name: {{ required "secrets.database.name is required: the Secret with the address of PostgreSQL" .Values.secrets.database.name }}
    items: [{key: {{ .Values.secrets.database.key | quote }}, path: database-url}]
{{- end }}

{{- define "nanaki-portal.allSecrets" -}}
{{- $secrets := .Values.secrets -}}
{{ include "nanaki-portal.databaseSecret" . }}
- secret:
    name: {{ required "secrets.oidcClientSecret.name is required: the Secret of the client at the identity provider" $secrets.oidcClientSecret.name }}
    items: [{key: {{ $secrets.oidcClientSecret.key | quote }}, path: oidc-client-secret}]
{{- if include "nanaki-portal.hasBitbucket" . }}
- secret:
    name: {{ required "secrets.bitbucketToken.name is required: the Secret with the token of the service user" $secrets.bitbucketToken.name }}
    items: [{key: {{ $secrets.bitbucketToken.key | quote }}, path: bitbucket-token}]
{{- with $secrets.bitbucketWebhookSecret.name }}
- secret:
    name: {{ . }}
    items: [{key: {{ $secrets.bitbucketWebhookSecret.key | quote }}, path: bitbucket-webhook-secret}]
{{- end }}
{{- end }}
{{- end }}

{{/*
A volume with the certificate authorities, and where to mount it. PostgreSQL may need them, so
the Jobs have them too.
*/}}
{{- define "nanaki-portal.caVolume" -}}
{{- with .Values.extraCa.configMapName }}
- name: ca
  configMap:
    name: {{ . }}
    items: [{key: {{ $.Values.extraCa.key | quote }}, path: ca.crt}]
{{- end }}
{{- end }}

{{- define "nanaki-portal.caMount" -}}
{{- if .Values.extraCa.configMapName }}
- {name: ca, mountPath: /etc/nanaki/ca, readOnly: true}
{{- end }}
{{- end }}

{{/* The pod of a command that only uses the database. Call it with
(dict "root" $ "component" ... "args" (list ...) "resources" ...). */}}
{{- define "nanaki-portal.databaseContainer" -}}
name: {{ .component }}
image: {{ include "nanaki-portal.image" .root }}
imagePullPolicy: {{ .root.Values.image.pullPolicy }}
args: {{ toJson .args }}
env:
  - {name: NANAKI_DB__URLFILE, value: /etc/nanaki/secrets/database-url}
resources: {{ toYaml .resources | nindent 2 }}
securityContext: {{ include "nanaki-portal.containerSecurityContext" .root | nindent 2 }}
{{- end }}
