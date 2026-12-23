{{/* Labels of all objects. Call it with (dict "root" $ "component" "controller"). */}}
{{- define "nanaki-cluster.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" }}
app.kubernetes.io/part-of: nanaki
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | replace "+" "_" | quote }}
{{- with get . "component" }}
app.kubernetes.io/component: {{ . }}
{{ include "nanaki-cluster.selector" $ }}
{{- end }}
{{- end }}

{{/* Labels that find the pods of a component. They can never change. */}}
{{- define "nanaki-cluster.selector" -}}
app.kubernetes.io/name: nanaki-{{ .component }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end }}

{{/* What must not disappear with the chart, because all instances would go with it. */}}
{{- define "nanaki-cluster.keep" -}}
helm.sh/resource-policy: keep
argocd.argoproj.io/sync-options: Prune=false,Delete=false
{{- end }}

{{/* The namespaces of the instances and the additional ones, as a list in JSON. */}}
{{- define "nanaki-cluster.namespaces" -}}
{{- $names := concat (list .root.Values.namespaces.redis.name .root.Values.namespaces.dragonfly.name) .values.extraNamespaces -}}
{{- $names | uniq | toJson -}}
{{- end }}

{{- define "nanaki-cluster.image" -}}
{{- if .image.digest -}}
{{ .image.repository }}@{{ .image.digest }}
{{- else -}}
{{ .image.repository }}:{{ .image.tag | default .root.Chart.AppVersion }}
{{- end -}}
{{- end }}

{{/* What every pod has in common. */}}
{{- define "nanaki-cluster.pod" -}}
serviceAccountName: {{ .values.serviceAccount.name }}
enableServiceLinks: false
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  fsGroup: 65532
  seccompProfile: {type: RuntimeDefault}
{{- with .root.Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .values.priorityClassName }}
priorityClassName: {{ . }}
{{- end }}
{{- with .values.nodeSelector }}
nodeSelector: {{ toYaml . | nindent 2 }}
{{- end }}
{{- with .values.tolerations }}
tolerations: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "nanaki-cluster.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: {drop: [ALL]}
{{- end }}

{{/*
The variables for a proxy. The clients of Kubernetes honour them too, so the API server has to
be an exception.
*/}}
{{- define "nanaki-cluster.proxy" -}}
{{- $proxy := .values.proxy -}}
{{- if or $proxy.httpsProxy $proxy.httpProxy }}
- {name: HTTPS_PROXY, value: {{ $proxy.httpsProxy | quote }}}
- {name: HTTP_PROXY, value: {{ $proxy.httpProxy | quote }}}
- name: NO_PROXY
  value: {{ list $proxy.noProxy "$(KUBERNETES_SERVICE_HOST)" "localhost" ".svc" (printf ".%s" .root.Values.clusterDomain) | compact | join "," | quote }}
{{- end }}
{{- end }}

{{/*
A configuration file: what the user has written, and what the chart knows better. Call it with
(dict "name" "controller" "config" ... "owned" ...). Setting the same in both places is refused,
because one of them would have no effect.
*/}}
{{- define "nanaki-cluster.config" -}}
{{- include "nanaki-cluster.refuseOwned" (dict "path" (printf "%s.config" .name) "config" .config "owned" .owned) -}}
{{- mergeOverwrite (deepCopy .config) .owned | toYaml -}}
{{- end }}

{{- define "nanaki-cluster.refuseOwned" -}}
{{- $path := .path -}}
{{- $config := .config -}}
{{- range $key, $value := .owned -}}
{{- if hasKey $config $key -}}
{{- if and (kindIs "map" $value) (kindIs "map" (get $config $key)) -}}
{{- include "nanaki-cluster.refuseOwned" (dict "path" (printf "%s.%s" $path $key) "config" (get $config $key) "owned" $value) -}}
{{- else -}}
{{- fail (printf "%s.%s is set by the chart, which has a value of its own for it" $path $key) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end }}
