{{- define "runwell.namespace" -}}
{{- .Values.namespace | default "runwell" -}}
{{- end -}}

{{- define "runwell.secretName" -}}
{{- if .Values.secrets.create -}}
runwell-secret
{{- else -}}
{{ .Values.secrets.existingSecret }}
{{- end -}}
{{- end -}}

{{- define "runwell.labels" -}}
app.kubernetes.io/part-of: runwell
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version }}
{{- end -}}
