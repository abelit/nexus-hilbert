{{- define "nexus-hilbert.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "nexus-hilbert.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert.namespace" -}}
{{- $namespace := .Release.Namespace -}}
{{- if .Values.namespaceOverride -}}
{{- $namespace = .Values.namespaceOverride -}}
{{- else if eq $namespace "default" -}}
{{- $namespace = "cgzair-aiops" -}}
{{- end -}}
{{- $namespace -}}
{{- end -}}

{{- define "nexus-hilbert.componentName" -}}
{{- $root := .root -}}
{{- printf "%s-%s" (include "nexus-hilbert.fullname" $root) .component | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "nexus-hilbert.secretName" -}}
{{- if .Values.secrets.existingSecret -}}
{{- .Values.secrets.existingSecret -}}
{{- else -}}
{{- printf "%s-secrets" (include "nexus-hilbert.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert.labels" -}}
app.kubernetes.io/name: {{ include "nexus-hilbert.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- if eq .Release.Service "Helm" }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end -}}

{{- define "nexus-hilbert.selectorLabels" -}}
app.kubernetes.io/name: {{ include "nexus-hilbert.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "nexus-hilbert.componentLabels" -}}
{{- $root := .root -}}
{{- include "nexus-hilbert.selectorLabels" $root }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "nexus-hilbert.image" -}}
{{- $root := .root -}}
{{- $spec := index $root.Values.image .component -}}
{{- $registry := default "" $root.Values.image.registry -}}
{{- $tag := $spec.tag | default $root.Values.image.tag | default $root.Chart.AppVersion -}}
{{- if $registry -}}
{{- printf "%s/%s:%s" $registry $spec.repository $tag -}}
{{- else -}}
{{- printf "%s:%s" $spec.repository $tag -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert.prometheusURL" -}}
{{- if .Values.prometheus.enabled -}}
{{- printf "http://%s:9090/prometheus" (include "nexus-hilbert.componentName" (dict "root" . "component" "prometheus")) -}}
{{- else -}}
{{- default "" .Values.prometheus.external.url -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert.qdrantURL" -}}
{{- if .Values.qdrant.enabled -}}
{{- printf "http://%s:6333" (include "nexus-hilbert.componentName" (dict "root" . "component" "qdrant")) -}}
{{- else -}}
{{- default "" .Values.qdrant.external.url -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert.managerDataClaim" -}}
{{- default (printf "%s-data" (include "nexus-hilbert.componentName" (dict "root" . "component" "manager"))) .Values.manager.persistence.existingClaim -}}
{{- end -}}

{{- define "nexus-hilbert.cmdbFilesClaim" -}}
{{- default (printf "%s-files" (include "nexus-hilbert.componentName" (dict "root" . "component" "cmdb"))) .Values.cmdb.persistence.existingClaim -}}
{{- end -}}

{{- define "nexus-hilbert.mysqlDataClaim" -}}
{{- default (printf "%s-data" (include "nexus-hilbert.componentName" (dict "root" . "component" "mysql"))) .Values.mysql.persistence.existingClaim -}}
{{- end -}}

{{- define "nexus-hilbert.prometheusDataClaim" -}}
{{- default (printf "%s-data" (include "nexus-hilbert.componentName" (dict "root" . "component" "prometheus"))) .Values.prometheus.persistence.existingClaim -}}
{{- end -}}

{{- define "nexus-hilbert.qdrantDataClaim" -}}
{{- default (printf "%s-data" (include "nexus-hilbert.componentName" (dict "root" . "component" "qdrant"))) .Values.qdrant.persistence.existingClaim -}}
{{- end -}}
