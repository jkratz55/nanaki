{{/*
Lets a component do something in the namespaces that it watches, or everywhere. Call it with
(dict "root" $ "component" "agent" "values" ... "rules" ...), the rules being text.
*/}}
{{- define "nanaki-cluster.access" -}}
{{- $name := printf "nanaki-%s" .component }}
{{- $labels := include "nanaki-cluster.labels" (dict "root" .root "component" .component) }}
{{- $subject := printf "{kind: ServiceAccount, name: %s, namespace: %s}" .values.serviceAccount.name .root.Release.Namespace }}
{{- if .values.watchAllNamespaces }}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: {{ $name }}
  labels: {{ $labels | nindent 4 }}
rules: {{ .rules | nindent 2 }}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: {{ $name }}
  labels: {{ $labels | nindent 4 }}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: {{ $name }}}
subjects:
  - {{ $subject }}
{{- else }}
{{- range include "nanaki-cluster.namespaces" . | fromJsonArray }}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: {{ $name }}
  namespace: {{ . }}
  labels: {{ $labels | nindent 4 }}
rules: {{ $.rules | nindent 2 }}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: {{ $name }}
  namespace: {{ . }}
  labels: {{ $labels | nindent 4 }}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: {{ $name }}}
subjects:
  - {{ $subject }}
{{- end }}
{{- end }}
{{- end }}
