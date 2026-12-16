{{- define "nexus-hilbert-edge.name" -}}
{{- $architecture := default "" .Values.image.architecture -}}
{{- if and $architecture (ne $architecture "amd64") (ne $architecture "arm64") -}}
{{- fail "image.architecture must be empty, amd64, or arm64" -}}
{{- end -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "nexus-hilbert-edge.fullname" -}}
{{- printf "%s" (include "nexus-hilbert-edge.name" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.labels" -}}
app.kubernetes.io/name: {{ include "nexus-hilbert-edge.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
nexus-hilbert.io/k8s-mode: {{ .Values.mode | quote }}
nexus-hilbert.io/cluster-id: {{ .Values.enrollment.clusterID | quote }}
{{- end -}}

{{- define "nexus-hilbert-edge.nodeServiceAccount" -}}
{{- default (printf "%s-node" (include "nexus-hilbert-edge.fullname" .)) .Values.node.serviceAccountName -}}
{{- end -}}

{{- define "nexus-hilbert-edge.controllerServiceAccount" -}}
{{- default (printf "%s-controller" (include "nexus-hilbert-edge.fullname" .)) .Values.controller.serviceAccountName -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryGatewayServiceAccount" -}}
{{- $gw := default dict .Values.telemetryGateway -}}
{{- default (printf "%s-telemetry-gateway" (include "nexus-hilbert-edge.fullname" .)) $gw.serviceAccountName -}}
{{- end -}}

{{- define "nexus-hilbert-edge.metricsScraperServiceAccount" -}}
{{- $metrics := default dict .Values.kubernetesMetrics -}}
{{- default (printf "%s-metrics-scraper" (include "nexus-hilbert-edge.fullname" .)) $metrics.serviceAccountName -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubeStateMetricsName" -}}
{{- printf "%s-kube-state-metrics" (include "nexus-hilbert-edge.fullname" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryGatewayName" -}}
{{- printf "%s-telemetry-gateway" (include "nexus-hilbert-edge.fullname" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryBackendLabel" -}}
nexus-hilbert.io/telemetry-backend
{{- end -}}

{{- define "nexus-hilbert-edge.upgradeHookServiceAccount" -}}
{{- printf "%s-upgrade-preflight" (include "nexus-hilbert-edge.fullname" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.controllerCredentialSecretName" -}}
{{- printf "%s-controller-credentials" (include "nexus-hilbert-edge.fullname" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryCredentialSecretName" -}}
{{- printf "%s-telemetry-credentials" (include "nexus-hilbert-edge.fullname" .) -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryGatewayMode" -}}
{{- $gw := default dict .Values.telemetryGateway -}}
{{- $mode := default "deployment" $gw.mode -}}
{{- if and (ne $mode "embedded") (ne $mode "deployment") -}}
{{- fail "telemetryGateway.mode must be embedded or deployment" -}}
{{- end -}}
{{- $mode -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubernetesMetricsMode" -}}
{{- $metrics := default dict .Values.kubernetesMetrics -}}
{{- $mode := default "scraper" $metrics.mode -}}
{{- if and (ne $mode "controller") (ne $mode "scraper") -}}
{{- fail "kubernetesMetrics.mode must be controller or scraper" -}}
{{- end -}}
{{- $mode -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubernetesMetricsEnabled" -}}
{{- $metrics := default dict .Values.kubernetesMetrics -}}
{{- $controllerMetrics := default dict .Values.controller.metrics -}}
{{- if kindIs "bool" $metrics.enabled -}}
{{- if $metrics.enabled -}}true{{- else -}}false{{- end -}}
{{- else if or $metrics.endpoint (default false $controllerMetrics.enabled) (eq (include "nexus-hilbert-edge.kubeStateMetricsEnabled" .) "true") (eq (include "nexus-hilbert-edge.kubernetesAppMetricsDiscoveryEnabled" .) "true") -}}
true
{{- else -}}
false
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubernetesAppMetricsDiscoveryEnabled" -}}
{{- $metrics := default dict .Values.kubernetesMetrics -}}
{{- $app := default dict $metrics.appDiscovery -}}
{{- $controllerMetrics := default dict .Values.controller.metrics -}}
{{- $legacyApp := default dict $controllerMetrics.appDiscovery -}}
{{- if kindIs "bool" $app.enabled -}}
{{- if $app.enabled -}}true{{- else -}}false{{- end -}}
{{- else if kindIs "bool" $legacyApp.enabled -}}
{{- if $legacyApp.enabled -}}true{{- else -}}false{{- end -}}
{{- else -}}
true
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.memoryQuantityMiB" -}}
{{- $raw := toString . -}}
{{- if regexMatch "^[1-9][0-9]*Mi$" $raw -}}
{{- trimSuffix "Mi" $raw -}}
{{- else if regexMatch "^[1-9][0-9]*Gi$" $raw -}}
{{- mul (int (trimSuffix "Gi" $raw)) 1024 -}}
{{- else -}}
{{- fail (printf "telemetryGateway.resources.limits.memory must be a whole Mi or Gi quantity, got %q" $raw) -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.durationSeconds" -}}
{{- $raw := toString . -}}
{{- if regexMatch "^[1-9][0-9]*s$" $raw -}}
{{- trimSuffix "s" $raw -}}
{{- else if regexMatch "^[1-9][0-9]*m$" $raw -}}
{{- mul (int (trimSuffix "m" $raw)) 60 -}}
{{- else if regexMatch "^[1-9][0-9]*h$" $raw -}}
{{- mul (int (trimSuffix "h" $raw)) 3600 -}}
{{- else -}}
{{- fail (printf "upgrade.migrationHook.timeout must be a whole second, minute, or hour duration, got %q" $raw) -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.telemetryGatewayEnabled" -}}
{{- $gw := default dict .Values.telemetryGateway -}}
{{- if kindIs "bool" $gw.enabled -}}
{{- if $gw.enabled -}}true{{- else -}}false{{- end -}}
{{- else -}}
true
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.upgradeMigrationHookEnabled" -}}
{{- $upgrade := default dict .Values.upgrade -}}
{{- $hook := default dict $upgrade.migrationHook -}}
{{- if kindIs "bool" $hook.enabled -}}
{{- if $hook.enabled -}}true{{- else -}}false{{- end -}}
{{- else -}}
true
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubeStateMetricsEnabled" -}}
{{- $ksm := default dict .Values.kubeStateMetrics -}}
{{- if kindIs "bool" $ksm.enabled -}}
{{- if $ksm.enabled -}}true{{- else -}}false{{- end -}}
{{- else -}}
true
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubeStateMetricsServiceAccount" -}}
{{- $ksm := default dict .Values.kubeStateMetrics -}}
{{- default (include "nexus-hilbert-edge.kubeStateMetricsName" .) $ksm.serviceAccountName -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubeStateMetricsEndpoint" -}}
{{- $ksm := default dict .Values.kubeStateMetrics -}}
{{- $port := default 8080 $ksm.port -}}
{{- printf "http://%s.%s.svc:%v/metrics" (include "nexus-hilbert-edge.kubeStateMetricsName" .) .Release.Namespace $port -}}
{{- end -}}

{{- define "nexus-hilbert-edge.k8sMetricsEndpoint" -}}
{{- $controllerMetrics := default dict .Values.controller.metrics -}}
{{- if $controllerMetrics.endpoint -}}
{{- $controllerMetrics.endpoint -}}
{{- else if eq (include "nexus-hilbert-edge.kubeStateMetricsEnabled" .) "true" -}}
{{- include "nexus-hilbert-edge.kubeStateMetricsEndpoint" . -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubernetesMetricsEndpoint" -}}
{{- $metrics := default dict .Values.kubernetesMetrics -}}
{{- $controllerMetrics := default dict .Values.controller.metrics -}}
{{- if $metrics.endpoint -}}
{{- $metrics.endpoint -}}
{{- else if $controllerMetrics.endpoint -}}
{{- $controllerMetrics.endpoint -}}
{{- else if eq (include "nexus-hilbert-edge.kubeStateMetricsEnabled" .) "true" -}}
{{- include "nexus-hilbert-edge.kubeStateMetricsEndpoint" . -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.k8sMetricsEnabled" -}}
{{- $controllerMetrics := default dict .Values.controller.metrics -}}
{{- if and (eq (include "nexus-hilbert-edge.kubernetesMetricsEnabled" .) "true") (eq (include "nexus-hilbert-edge.kubernetesMetricsMode" .) "controller") (or (default false $controllerMetrics.enabled) (eq (include "nexus-hilbert-edge.kubeStateMetricsEnabled" .) "true") (eq (include "nexus-hilbert-edge.kubernetesAppMetricsDiscoveryEnabled" .) "true")) -}}true{{- else -}}false{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.kubeStateMetricsResources" -}}
{{- $ksm := default dict .Values.kubeStateMetrics -}}
{{- if $ksm.collectors -}}
{{- join "," $ksm.collectors -}}
{{- else -}}
{{- "pods,deployments,statefulsets,daemonsets,replicasets,jobs,cronjobs,services,nodes,namespaces" -}}
{{- end -}}
{{- end -}}

{{- define "nexus-hilbert-edge.image" -}}
{{- $repo := default "harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-edge" .Values.image.repository -}}
{{- printf "%s:%s" $repo (default .Chart.AppVersion .Values.image.tag) -}}
{{- end -}}
