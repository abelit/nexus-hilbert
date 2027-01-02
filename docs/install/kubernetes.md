# Kubernetes 部署说明

Nexus Hilbert 云端控制面提供两种 Kubernetes 部署方式，默认参数一致：

- **Helm Chart**：`deploy/kubernetes/nexus-hilbert`，推荐用于持续升级和差异化配置。
- **原生 Kubernetes 清单**：`deploy/kubernetes/nexus-hilbert/manifests`，可用 `kubectl apply -k` 直接应用，适合不想引入 Helm 的集群。

两种方式的默认约定：

| 项 | 默认值 |
| --- | --- |
| 命名空间 | `cgzair-aiops` |
| 域名 / Public URL | `https://nxhilbert.aiops.cgzair.com` |
| Web Ingress | 默认启用，host 为 `nxhilbert.aiops.cgzair.com` |
| 镜像仓库 | `harbor.aiops.cgzair.com/aiopsnexusnova` |
| 集群 Prometheus | `https://prom.aiops.cgzair.com`（默认外部数据源） |
| 集群 Grafana | `https://grafana.aiops.cgzair.com`（默认外部 Grafana） |
| Edge 隧道端口 | `40012`（需额外暴露） |

`nexus-hilbert` 控制面 Chart 和面向被监控集群的 `nexus-hilbert-edge` Chart 是两个独立制品：

- `nexus-hilbert`：部署控制面（本文）。
- `nexus-hilbert-edge`：部署到被监控集群的 Edge Agent / Controller / Telemetry Gateway（见 [Kubernetes Edge](../rfc/RFC-001-kubernetes-edge-adaptation.md) 及相关安装说明）。

## 包含的组件

| 组件 | 默认状态 | 说明 |
| --- | --- | --- |
| `nexus-hilbert-manager` | 启用 | 核心 API、设备/告警/AIOps、Edge 隧道控制面。单副本，Recreate 策略 |
| `nexus-hilbert-cmdb` | 启用 | 独立 CMDB API，与 manager 共享数据库和 JWT 密钥 |
| `nexus-hilbert-web` | 启用 | SPA 静态资源 + nginx 反向代理，ConfigMap 内配置 `nginx.conf` |
| `nexus-hilbert-kkfileview` | 启用 | 内置 kkFileView 文件预览服务，web nginx 将 `/file-preview/` 代理到该服务；设置 `kkfileview.enabled=false` 后可改用外部预览服务 |
| `nexus-hilbert-mysql` | 启用 | 单实例 MySQL 8.0，适合简单部署；也可关闭并连接外部 MySQL |
| `nexus-hilbert-frontier` | 启用 | Edge 隧道 broker（内部 40011，Edge 接入 40012） |
| `nexus-hilbert-prometheus` | 关闭（可选） | Chart 内置单副本 Prometheus；默认改用集群已有的 kube-prometheus-stack `https://prom.aiops.cgzair.com`，设置 `prometheus.enabled=true` 可启用内置实例 |
| `nexus-hilbert-qdrant` | 启用 | 知识库/向量检索存储 |

kkFileView 默认随 Chart / 清单内置部署，web nginx 将 `/file-preview/` 反向代理到 `nexus-hilbert-kkfileview:8012`，CMDB 默认预览地址为 `/file-preview/onlinePreview`、内部探测地址为 `http://nexus-hilbert-kkfileview:8012`。如需使用外部预览服务，设置 `kkfileview.enabled=false`，再用 `config.cmdb.filePreviewURL` / `filePreviewInternalURL` 指定外部地址；此时 nginx 不再生成 `/file-preview/` 路由。 Chart / 清单同时创建 `nxpreview.aiops.cgzair.com` 的预览 Ingress（`/file-preview` 转发到 web nginx，TLS 复用 `aiops-wildcard-tls`）；在「设置 → 文件预览」选择自定义服务并填写预览服务地址 `https://nxpreview.aiops.cgzair.com/file-preview/onlinePreview`、文件访问地址 `http://nexus-hilbert-cmdb:8082` 即可使用该域名。该域名的 DNS 记录需在 `cgzair-devops` 的 CoreDNS `custom.hosts` 中指向入口地址 `172.30.6.220`。

以下 Compose 安装中的可选服务**没有**内置到 Chart/清单中，可通过外部服务和 `config` 中的地址接入：

- Loki / Tempo / Pyroscope / profiles-gateway：查询地址用 `config.logsQueryURL`、`config.tracesQueryURL`、`config.profilesQueryURL` 配置（默认 `off`）；Edge 数据面推送路由可通过 `config.ingest.*Upstream` 配置到 nginx。
- Grafana：默认指向集群已有 Grafana `https://grafana.aiops.cgzair.com`（`config.grafanaInternalURL`），首次启动写入 `system_settings`；需在「设置 → 集成」配置 Grafana Service Account Token 后才能测试和同步。
- RustFS 或其他 S3：CMDB 文件存储可在首次部署后通过管理页「设置 → 文件存储」配置；默认使用本地 PVC（`cmdb-files`）。
- SearXNG：在管理页「设置 → 网页搜索」配置地址。
- pcap-parser：通过 `config.packetParser.*` 配置地址、回调地址和私钥文件路径；需要自行提供私钥卷并挂载（`manager.extraVolumes` / `manager.extraVolumeMounts`）。

## 前置条件

- Kubernetes 1.24+。当前 `aiops` 集群没有 StorageClass，默认使用静态本地 PV（节点 `aiops-node-172030006099`，目录 `/data/k8s/nexus-hilbert`）；使用动态供给或接管已有 PVC 时关闭 `storage.localPV.enabled` 并配置 `storageClass` / `existingClaim`。
- Helm 3.x（Helm 方式）或 `kubectl`（清单方式）。
- 节点可以拉取 `harbor.aiops.cgzair.com/aiopsnexusnova` 下的镜像，或通过 `image.registry` / 清单中的 image 指向镜像仓库。原生清单中的 `nexus-hilbert` 与 `nexus-hilbert-web` 固定为 `v0.27.11`（网页搜索新增 DeepSeek 来源）；`nexus-hilbert-cmdb` 等其余镜像仍为 `dev`。使用 Helm 时传 `--set image.manager.tag=v0.27.11 --set image.web.tag=v0.27.11`，或在 `kustomization.yaml` 增加 `images:` 覆盖。
- 节点 containerd 必须信任 Harbor 的 TLS 证书，否则 kubelet 拉取镜像会报 `x509: certificate signed by unknown authority`（常见于后加入的节点，如 `aiops-node-172030006099`）。在每个运行 Pod 的节点执行（CA 文件来自集群 Harbor 部署，例如 `cgzair-devops/harbor/k8s/certs/ca.crt`）：

  ```bash
  mkdir -p /etc/containerd/certs.d/harbor.aiops.cgzair.com
  cp ca.crt /etc/containerd/certs.d/harbor.aiops.cgzair.com/ca.crt
  systemctl restart containerd
  ```

  如果节点无法解析 `harbor.aiops.cgzair.com`，同时在 `/etc/hosts` 中指向入口地址（如 `172.30.6.220 harbor.aiops.cgzair.com`）。修复后 kubelet 会自动重试拉取，无需重新 apply 清单。
- 若集群需要私有镜像拉取凭据，Helm 设置 `global.imagePullSecrets`；原生清单在 ServiceAccount/Deployment 中按需增加 `imagePullSecrets`。
- 域名 `nxhilbert.aiops.cgzair.com` 的 DNS 解析到集群入口，或通过 `web.ingress.hosts` / 清单 `web.yaml` 修改为实际域名。

## 方式一：Helm Chart 部署

本地源码安装：

```bash
helm upgrade --install nexus-hilbert deploy/kubernetes/nexus-hilbert \
  --namespace cgzair-aiops --create-namespace \
  --set manager.env.NEXUS_HILBERT_OPENAI_API_KEY=sk-...
```

`--namespace cgzair-aiops` 是推荐写法。如果不传 `--namespace`，Chart 会把默认命名空间（`default`）映射到 `cgzair-aiops` 并创建对应的 Namespace 资源；也可用 `namespaceOverride` 强制指定命名空间。要使用其他命名空间，直接传 `--namespace <ns>` 即可。

若使用已发布到 OCI 的 Chart：

```bash
helm registry login harbor.aiops.cgzair.com \
  --username <user> --password-stdin

helm upgrade --install nexus-hilbert \
  oci://harbor.aiops.cgzair.com/aiopsnexusnova/charts/nexus-hilbert \
  --version 0.23.0 \
  --namespace cgzair-aiops --create-namespace
```

默认域名已配置为 `nxhilbert.aiops.cgzair.com`，`config.publicURL` 默认为 `https://nxhilbert.aiops.cgzair.com`，Ingress 默认启用。需要更换域名时：

```bash
helm upgrade --install nexus-hilbert deploy/kubernetes/nexus-hilbert \
  --namespace cgzair-aiops --reuse-values \
  --set config.publicURL=https://another.aiops.cgzair.com \
  --set-string 'web.ingress.hosts[0].host=another.aiops.cgzair.com'
```

安装完成后，初始管理员账号由 `config.adminEmail` 指定（默认 `admin@nexus-hilbert.local`）。首次安装时若未显式提供密码，Chart 会生成随机密码并写入 Secret：

```bash
kubectl -n cgzair-aiops get secret nexus-hilbert-secrets \
  -o jsonpath='{.data.NEXUS_HILBERT_ADMIN_PASSWORD}' | base64 -d; echo
```

LLM 密钥、通知渠道等运行时配置可通过 `manager.env`（写入 ConfigMap）或 `manager.extraEnv`（标准 Kubernetes `env` 结构，可引用其他 Secret）注入。生产环境建议把敏感值放在自建 Secret 中并用 `manager.extraEnv` 引用，而不是写入 Helm values。

## 方式二：原生 Kubernetes 清单部署

原生清单位于 `deploy/kubernetes/nexus-hilbert/manifests/`，已包含：

- `namespace.yaml`（`cgzair-aiops`）
- `pv-local.yaml`（5 个静态本地 PV，绑定默认 PVC；Prometheus 默认使用集群外部实例，不再包含其数据卷）
- `manager.yaml`、`cmdb.yaml`、`kkfileview.yaml`、`web.yaml`（含默认域名 Ingress 和默认 TLS Secret 引用）
- `mysql.yaml`、`frontier.yaml`、`qdrant.yaml`
- `kustomization.yaml`

清单镜像 tag 默认为 `dev`（与当前 Harbor 可用镜像一致）。

清单不包含 Secret，部署前需要在 `cgzair-aiops` 命名空间创建 `nexus-hilbert-secrets`，其中必须包含以下 10 个核心键：

`NEXUS_HILBERT_JWT_SECRET`、`NEXUS_HILBERT_SECRET_KEY`、`NEXUS_HILBERT_ADMIN_EMAIL`、`NEXUS_HILBERT_ADMIN_PASSWORD`、`NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET`、`NEXUS_HILBERT_DB_DSN`、`MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD`、`MYSQL_DATABASE`、`MYSQL_USER`。

另有两个可选键用于 Alertmanager 影子接收（M1.5，默认关闭，详见 [Alertmanager 影子接收入口](alertmanager-shadow-webhook.md)）：`NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN` 与 `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS`。它们不在清单中保存，由可选 `secretKeyRef` 引用；`TOKEN` 为空或仅设置 `PREVIOUS` 时入口保持 `404`。现有 Secret 的补发/轮换使用 `deploy/kubernetes/nexus-hilbert/manifests/shadow-webhook-secret.sh`（只更新这两个键，不重写其他 Secret 字段），不要用 `create-secrets.sh --force` 轮换 webhook token。

先在节点 `aiops-node-172030006099` 上准备本地 PV 目录（节点名或路径不同时同步修改 `pv-local.yaml` 和 `storage.localPV`）：

```bash
mkdir -p /data/k8s/nexus-hilbert/{manager,cmdb-files,mysql,qdrant}
chown 65532:65532 /data/k8s/nexus-hilbert/manager /data/k8s/nexus-hilbert/cmdb-files
chown 999:999     /data/k8s/nexus-hilbert/mysql
# 可选启用内置 Prometheus 时再创建并授权 prometheus 目录（属主 65534:65534）
# qdrant 容器以 root 运行，目录保持 root 属主即可
```

然后执行脚本创建运行所需 Secret（应用 Secret + 默认域名的 Ingress TLS Secret），再应用清单：

```bash
# 生成并创建 nexus-hilbert-secrets 与共享通配符 TLS Secret aiops-wildcard-tls
# 已存在的 Secret 会跳过；生成的初始管理员密码只会打印一次，请妥善保存
./deploy/kubernetes/nexus-hilbert/manifests/create-secrets.sh

# 如需使用已有证书（通配符 *.aiops.cgzair.com），可先准备证书文件后执行：
# TLS_CERT=aiops.cgzair.com.crt \
# TLS_KEY=aiops.cgzair.com.key \
#   ./deploy/kubernetes/nexus-hilbert/manifests/create-secrets.sh

# 应用全部清单
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests

# 查看状态；如忘记管理员密码可重新读取 Secret
kubectl -n cgzair-aiops get pods,pvc,svc,ingress
kubectl -n cgzair-aiops get secret nexus-hilbert-secrets \
  -o jsonpath='{.data.NEXUS_HILBERT_ADMIN_PASSWORD}' | base64 -d; echo
```

脚本默认读取仓库根目录的 `deploy/.env`（通过 `--env-file <path>` 可指定其他文件；同名环境变量优先）填充 Secret 中对应的键：

| Secret 键 | 对应 `deploy/.env` 键 / 行为 |
| --- | --- |
| `NEXUS_HILBERT_JWT_SECRET` | `NEXUS_HILBERT_JWT_SECRET`，缺省随机生成 |
| `NEXUS_HILBERT_SECRET_KEY` | `NEXUS_HILBERT_SECRET_KEY`，缺省随机生成 |
| `NEXUS_HILBERT_ADMIN_PASSWORD` | `NEXUS_HILBERT_ADMIN_PASSWORD`，缺省随机生成 |
| `NEXUS_HILBERT_ADMIN_EMAIL` | `NEXUS_HILBERT_ADMIN_EMAIL`，缺省 `admin@nexus-hilbert.local` |
| `NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET` | `NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET`，缺省随机生成 |
| `NEXUS_HILBERT_DB_DSN` | `NEXUS_HILBERT_DB_DSN`，缺省用 `MYSQL_USER` / `MYSQL_PASSWORD` / `MYSQL_DATABASE` 和集群内 MySQL Service 拼接 |
| `MYSQL_ROOT_PASSWORD` | `MYSQL_ROOT_PASSWORD`，缺省随机生成 |
| `MYSQL_DATABASE` | `MYSQL_DATABASE`，缺省 `nexus_hilbert` |
| `MYSQL_USER` | `MYSQL_USER`，缺省 `nexus_hilbert` |
| `MYSQL_PASSWORD` | `MYSQL_PASSWORD`，缺省随机生成 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN` | 可选；`NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN`，仅显式提供时写入，不自动生成；为空保持影子入口关闭 |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS` | 可选；轮换期旧 token，仅在同时提供当前 token 时写入 |

`deploy/.env` 中的 `MYSQL_USER`、`MYSQL_PASSWORD`、`MYSQL_DATABASE`、`MYSQL_ROOT_PASSWORD`、`NEXUS_HILBERT_ADMIN_EMAIL` 会同步写入 Secret，并由 MySQL Deployment 与 manager 读取；`deploy/.env.example` 已补充本地开发默认的 `MYSQL_*` 配置，`deploy/docker-compose.yml` 也改为从同一组 `.env` 变量读取。未在 `.env` 中给出的 `NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET`、`NEXUS_HILBERT_DB_DSN` 或数据库密码会自动生成/拼接。

脚本支持 `--skip-tls` 跳过 TLS Secret，使用 `--force` 重建已存在的应用 Secret（注意 MySQL 已初始化后轮换数据库密码需要同步更新数据库用户；也不要用它轮换 webhook token）。脚本在 `manifests/create-secrets.sh`，不会把任何密钥或证书提交到仓库；Secret 的具体键同样适用于下方「密钥」章节。如需手工创建或自定义证书，命令见下文「Web 入口与 TLS」。

原生清单中的 `manager.yaml` 已包含默认 `NEXUS_HILBERT_PUBLIC_URL=https://nxhilbert.aiops.cgzair.com`、`NEXUS_HILBERT_PROM_QUERY_URL=https://prom.aiops.cgzair.com`、`NEXUS_HILBERT_GRAFANA_INTERNAL_URL=https://grafana.aiops.cgzair.com` 及对应自签证书的 `*_TLS_INSECURE=true`，`web.yaml` 已包含 host 为 `nxhilbert.aiops.cgzair.com`、IngressClass 为 `nginx` 的 Ingress、共享通配符 TLS Secret `aiops-wildcard-tls` 以及 `/file-preview/` 的 kkFileView 代理路由；`cmdb.yaml` 已包含内置 kkFileView 的预览地址和内部探测地址。修改域名或观测地址时同步修改这些位置（以及 TLS Secret/hosts）；如果同时存在多种配置需求，建议改用 Helm Chart 管理。清单升级时重新应用新版本清单即可；升级前先备份数据和 Secret 定义。

## 网页搜索 DeepSeek 来源（v0.27.11）

v0.27.11 起「设置 → 网页搜索」新增显式 DeepSeek 来源（DeepSeek Search API，`POST /v1/tools/search`，Bearer API key），支持配置 API key 与 base URL、连接测试、原子保存设置，并可作为已配置的备用来源参与回退。

构建并推送 manager 与 web 镜像：

```bash
make docker-build VERSION=v0.27.11
make docker-build-web VERSION=v0.27.11
docker tag nexus-hilbert:v0.27.11 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.11
docker tag nexus-hilbert-web:v0.27.11 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.11
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.11
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.11
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 外部数据源展示列表格横向滚动（v0.27.10）

v0.27.10 起「展示列」及「CI 映射」「中心过滤器」「告警表单映射」表格均在卡片内部横向滚动，长标识换行，操作列保持单行并留在容器内。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.10
docker tag nexus-hilbert-web:v0.27.10 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.10
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.10
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 外部数据源连接表格横向滚动（v0.27.9）

v0.27.9 起外部数据源连接表格在窄屏时仅在表格自身容器内横向滚动，操作列保持在卡片内；长地址支持截断并悬停查看完整值。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.9
docker tag nexus-hilbert-web:v0.27.9 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.9
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.9
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射预览选择状态修复（v0.27.8）

v0.27.8 起告警表单映射的告警选择状态随载荷同步计算，新载荷到达后立即默认选中最新一条，避免短暂空选择导致预览返回 0 条结果；未选择告警或载荷无告警时禁用预览和测试发送并给出提示，空结果文案也补充了排查说明。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.8
docker tag nexus-hilbert-web:v0.27.8 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.8
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.8
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射不完整行处理（v0.27.7）

v0.27.7 起未选择目标宜搭字段的草稿映射行会在预览、保存和发布时被忽略，并在映射区与对应行给出提示，避免 Morse 返回 `fields[N]: field is required` 这类校验错误。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.7
docker tag nexus-hilbert-web:v0.27.7 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.7
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.7
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射字段列表滚动（v0.27.6）

v0.27.6 起告警表单映射编辑器的字段映射列表使用独立纵向滚动区域，避免映射行过多时拉长整个弹窗；「字段映射」表头、「新增映射」、目标表单和左侧数据源保持可见。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.6
docker tag nexus-hilbert-web:v0.27.6 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.6
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.6
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射告警选择器（v0.27.5）

v0.27.5 起告警表单映射编辑器在样例包含多条告警时显示「测试告警选择」：展示告警标题、名称、状态、指纹和发生时间，默认只选中最新一条，支持勾选指定告警、全选和清空；「预览」与「测试发送」只使用选中的告警，未选择时禁用测试发送。

构建并推送 web 镜像：

```bash
make docker-build-web VERSION=v0.27.5
docker tag nexus-hilbert-web:v0.27.5 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.5
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.5
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射测试发送（v0.27.4）

v0.27.4 起告警表单映射编辑器在已发布绑定的「预览」旁新增「测试发送」：使用当前样例载荷经 Morse 按已发布版本真实创建宜搭测试流程实例；发送前二次确认，后端自动生成新的 16 位 `fingerprint`、将 `startsAt` 设为当前时间、`status` 设为 `firing`、`endsAt` 置空并给标题加 `[测试] ` 前缀。页面展示宜搭实例 ID、告警 ID、绑定版本与投递状态；未发布绑定禁用。

构建并推送镜像：

```bash
make docker-build VERSION=v0.27.4
make docker-build-web VERSION=v0.27.4
docker tag nexus-hilbert:v0.27.4 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.4
docker tag nexus-hilbert-web:v0.27.4 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.4
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.4
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.4
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 监控页签二级视图（v0.27.2）

v0.27.2 起同一 CI 实例同时命中 Grafana 与 Prometheus 监控链接时，CMDB 实例详情「监控」页签内部拆分为「Grafana 仪表盘」与「Prometheus 告警」两个二级页签，告警页签显示活动告警数量角标；只配置一种来源时不显示二级页签，行为保持不变。

构建并推送镜像：

```bash
make docker-build VERSION=v0.27.2
make docker-build-web VERSION=v0.27.2
docker tag nexus-hilbert:v0.27.2 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.2
docker tag nexus-hilbert-web:v0.27.2 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.2
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.2
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.2
```

部署升级：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单映射最新告警样例（v0.27.1）

v0.27.1 起告警表单映射编辑器的「告警数据源」在配置了启用的 `external_alert`（Morse）连接后新增「最新告警」来源：从 Morse 告警库读取最近 7 天按入库时间倒序的前 50 条告警文档并转换为 Alertmanager 样例载荷，字段示例值优先取最新一条告警。

构建并推送 manager 与 web 镜像：

```bash
make docker-build VERSION=v0.27.1
make docker-build-web VERSION=v0.27.1
docker tag nexus-hilbert:v0.27.1 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.1
docker tag nexus-hilbert-web:v0.27.1 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.1
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.1
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.1
```

部署升级（原生清单）：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## CI 监控链接原生查询参数（v0.27.0）

v0.27.0 起 Grafana 监控链接新增「原生查询参数」（`url_params`），可将参数名直接拼到 Grafana URL（如 `theme=dark`、`kiosk=1`），来源支持 CI 属性或固定值。监控页签构建 URL 时若链接未配置 `theme`，自动传入 Hilbert 当前解析后的主题（`light`/`dark`）；链接显式配置的 `theme` 优先。manager 启动时 AutoMigrate 自动新增 `url_params_json` 列并回填历史行为 `[]`。

构建并推送 manager 与 web 镜像：

```bash
make docker-build VERSION=v0.27.0
make docker-build-web VERSION=v0.27.0
docker tag nexus-hilbert:v0.27.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.0
docker tag nexus-hilbert-web:v0.27.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.27.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.27.0
```

部署升级（原生清单）：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## CI 监控链接规则（v0.26.0）

v0.26.0 起同一 CI 类型可配置多条 Grafana / Prometheus 监控链接：按 CI 实例属性条件（`eq` / `ne` / `regex`，多条全部满足）和优先级路由，无条件链接作为默认兜底，未命中时返回 `no_matching_link`。Grafana 变量映射支持固定值（如 `theme=dark`），源/目标可从 CI 属性、看板变量和 Prometheus 标签中选择或手输。

manager 启动时 AutoMigrate 自动为 `ci_monitoring_links` 增加 `priority`、`conditions_json` 并删除旧的 `(provider, ci_type_id)` 唯一索引，历史链接成为默认链接；旧版链接 API 路由保留。滚动升级期间旧实例写入的 `conditions_json` 为 `NULL`，新代码按无条件链接读取。

构建并推送 manager 与 web 镜像：

```bash
make docker-build VERSION=v0.26.0
make docker-build-web VERSION=v0.26.0
docker tag nexus-hilbert:v0.26.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.26.0
docker tag nexus-hilbert-web:v0.26.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.26.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.26.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.26.0
```

部署升级（原生清单；manager 为 Recreate 策略，会有短暂中断）：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

## 告警表单绑定配置（v0.25.0）

v0.24.2 起 Hilbert 是 Alertmanager→宜搭表单映射的权威存储，nexus-morse 定时拉取已发布配置；web `v0.24.3` 优化映射编辑器；`v0.25.0` 起编辑器可从已配置的 Prometheus / Alertmanager 获取活动告警作为 Alertmanager 格式样例载荷（manager 与 web 需一起升级）。

构建并推送 manager 与 web 镜像：

```bash
make docker-build VERSION=v0.25.0
make docker-build-web VERSION=v0.25.0
docker tag nexus-hilbert:v0.25.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.25.0
docker tag nexus-hilbert-web:v0.25.0 harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.25.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert:v0.25.0
docker push harbor.aiops.cgzair.com/aiopsnexusnova/nexus-hilbert-web:v0.25.0
```

部署升级（原生清单；manager 为 Recreate 策略，会有短暂中断）：

```bash
kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-manager --timeout=300s
kubectl -n cgzair-aiops rollout status deployment/nexus-hilbert-web --timeout=300s
```

Helm 方式：

```bash
helm upgrade --install nexus-hilbert deploy/kubernetes/nexus-hilbert \
  --namespace cgzair-aiops --reuse-values \
  --set image.manager.tag=v0.25.0 \
  --set image.web.tag=v0.25.0
```

配置步骤：

1. 升级 manager 与 web 到 `v0.25.0`；manager 启动时 AutoMigrate 自动创建
   `alert_form_bindings`、`alert_form_binding_versions`、`alert_form_binding_meta` 表。
   - 编辑器「告警数据源」的实时获取来源：平台 Prometheus 复用「设置 → 集成」；外部 Prometheus 复用「设置 → CI 监控」中已启用的连接；Alertmanager 由 manager 环境变量配置：`NEXUS_HILBERT_ALERTMANAGER_URL`（原生清单 ConfigMap 默认指向 `http://kps-kube-prometheus-stack-alertmanager.cgzair-aiops.svc.cluster.local:9093`），可选 `NEXUS_HILBERT_ALERTMANAGER_BEARER_TOKEN` / `_BASIC_USER` / `_BASIC_PASSWORD` / `_TLS_INSECURE` / `_TLS_CA_FILE`。未配置 URL 时不展示 Alertmanager 来源。
2. 在「设置 → 外部数据源 → 告警源」确认已配置默认启用的 `nexus-morse` 连接（预览/能力探测复用它）：`base_url` 填
   `http://nexus-morse.cgzair-aiops.svc.cluster.local:8062`，`api_path` 填
   `/api/v1/webhook/dingtalk/database/alerts`，认证选择 Bearer 并填入至少有 `read` scope 的 Morse API Key，保存后点「测试连接」。
3. 在「设置 → 外部数据源 → 告警表单映射」创建并发布 `key=default` 的绑定（与 Morse 现有
   `fields_mapping.json` 等价），再上线 Morse，避免 Morse 首次同步后无建单。编辑器支持：
   粘贴样例 Alertmanager 载荷后从下拉选择告警字段路径；点击「加载表单字段」从宜搭拉取字段列表后
   选择字段（自动填充标签与类型）。表单字段查询依赖以下 manager 配置：
   - ConfigMap：`NEXUS_HILBERT_YIDA_FORMS_BASE_URL`（默认清单为
     `http://nexus-laplace-dingtalk.cgzair-aiops.svc.cluster.local:8000`）
   - Secret `nexus-hilbert-secrets`：`NEXUS_HILBERT_YIDA_FORMS_TOKEN`（`nexus-laplace-dingtalk`
     `service.secret_keys` 中的 Bearer key）；未配置时字段选择器提示未配置，仍可手填字段 ID。
4. 在用户管理中为 Morse 创建 Access Key（AK/SK），scope 仅授予 `alert-bindings:read`；把
   AK/SK 与 Hilbert API 根地址（**需以 `/api` 结尾**，集群内推荐
   `http://nexus-hilbert-manager.cgzair-aiops.svc.cluster.local:8080/api`，或
   `https://nxhilbert.aiops.cgzair.com/api`）写入 Morse Secret 的 `HILBERT_BASE_URL`、
   `HILBERT_ACCESS_KEY`、`HILBERT_ACCESS_KEY_SECRET`。
5. Morse 侧用 `GET /api/v1/webhook/dingtalk/yida/bindings/status` 确认 `source=synced`。

## 密钥

Helm 默认创建 `<fullname>-secrets` Secret（默认 release 名 `nexus-hilbert` 时为 `nexus-hilbert-secrets`），包含以下键：

| 键 | 用途 | 缺省行为 |
| --- | --- | --- |
| `NEXUS_HILBERT_JWT_SECRET` | manager / CMDB 共用的 JWT 签名密钥 | 随机生成，升级时通过 `lookup` 复用已有值 |
| `NEXUS_HILBERT_SECRET_KEY` | 凭据 vault 静态加密密钥 | 随机生成，升级时复用 |
| `NEXUS_HILBERT_ADMIN_EMAIL` | 首次启动的管理员邮箱 | 取 `config.adminEmail` |
| `NEXUS_HILBERT_ADMIN_PASSWORD` | 首次启动的管理员密码 | 随机生成，升级时复用 |
| `NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET` | packet parser 下载能力签名密钥 | 随机生成，升级时复用 |
| `NEXUS_HILBERT_DB_DSN` | 完整 MySQL DSN | 由 `database` 与 `secrets.mysqlPassword` 拼出，或使用 `secrets.databaseDSN` |
| `MYSQL_ROOT_PASSWORD` | 内置 MySQL root 密码 | 随机生成，升级时复用 |
| `MYSQL_PASSWORD` | 应用库密码 | 随机生成，升级时复用 |
| `MYSQL_DATABASE` | 内置 MySQL 数据库名 | 取 `database.name` |
| `MYSQL_USER` | 内置 MySQL 应用账号 | 取 `database.username` |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN`（可选） | M1.5 影子 webhook Bearer token | 不创建/不生成；缺省入口 `404` |
| `NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS`（可选） | 轮换期旧 token | 不创建；仅当前 token 存在时有效 |
| `NEXUS_HILBERT_YIDA_FORMS_TOKEN`（可选） | 宜搭表单字段选择器 Bearer key | 不创建；缺省字段选择器不可用 |

Helm 也可以通过 `secrets.existingSecret` 指定已有 Secret。此时 Chart 不再创建 Secret，上述 10 个核心键必须存在于该 Secret 中；可选 webhook/YIDA 键以 `optional: true` 引用，缺键保持对应功能关闭。`secrets.alertmanagerWebhookToken*` values 仅在 chart-managed Secret 生效，`existingSecret` 下会被忽略。原生清单部署始终使用预先创建的 `nexus-hilbert-secrets`。修改密钥后需要重启相关 Pod（`kubectl rollout restart`）；轮换 JWT 密钥时 manager 和 CMDB 要同时更新。M1.5 影子 token 的补发、轮换、禁用和重启顺序见 [Alertmanager 影子接收入口](alertmanager-shadow-webhook.md)。

## 数据库

默认部署单实例 MySQL 8.0。生产环境如需高可用或托管数据库，Helm 可关闭内置实例：

```bash
helm upgrade --install nexus-hilbert deploy/kubernetes/nexus-hilbert \
  --namespace cgzair-aiops --reuse-values \
  --set mysql.enabled=false \
  --set database.host=mysql.example.internal \
  --set database.port=3306 \
  --set database.name=nexus_hilbert \
  --set database.username=nexus_hilbert \
  --set-string secrets.mysqlPassword='<password>'
```

也可以在 `secrets.databaseDSN` 中给出完整 DSN（包含密码时同样会写入 Chart 管理的 Secret）：

```bash
--set-string secrets.databaseDSN='nexus_hilbert:<password>@tcp(mysql.example.internal:3306)/nexus_hilbert?parseTime=true&charset=utf8mb4&loc=Local'
```

`mysql.enabled=false` 时必须设置 `database.host` 或 `secrets.databaseDSN`，否则模板渲染会失败。原生清单如需改用外部数据库，删除 `mysql.yaml`、更新 `kustomization.yaml`，并在 Secret 中修改 `NEXUS_HILBERT_DB_DSN` 后，将 `manager.yaml` / `cmdb.yaml` 的 `NEXUS_HILBERT_DB_DIALECT` 一并确认。注意数据库连接预算：manager 默认 `NEXUS_HILBERT_DB_MAX_OPEN_CONNS=50`、CMDB 默认 `20`，需计入所有 manager/CMDB 副本及其他客户端，低于 MySQL `max_connections` 并留有余量。可分别通过 `manager.env` 和 `cmdb.env` 覆盖连接池参数。

### 访问内置 MySQL

内置 MySQL Service 为 `nexus-hilbert-mysql`（ClusterIP，3306 端口），默认位于 `cgzair-aiops` 命名空间，仅集群内可达。以下三种方式都不会把数据库暴露到集群外，适合临时排查；不要为 MySQL 配置公网 Ingress。账号密码来自 `nexus-hilbert-secrets` Secret 中的 `MYSQL_USER`、`MYSQL_PASSWORD`、`MYSQL_ROOT_PASSWORD`、`MYSQL_DATABASE`（键含义见[密钥](#密钥)），操作时避免把密码写入日志或命令行历史。

**方式一：端口转发到本地。** 适合使用本机 MySQL 客户端连接：

```bash
kubectl -n cgzair-aiops port-forward svc/nexus-hilbert-mysql 3306:3306
```

另开终端读取密码并连接：

```bash
DB_PASS=$(kubectl -n cgzair-aiops get secret nexus-hilbert-secrets \
  -o jsonpath='{.data.MYSQL_PASSWORD}' | base64 -d)
mysql -h 127.0.0.1 -P 3306 -u nexus_hilbert -p"$DB_PASS" nexus_hilbert

# root 账号按需使用
ROOT_PASS=$(kubectl -n cgzair-aiops get secret nexus-hilbert-secrets \
  -o jsonpath='{.data.MYSQL_ROOT_PASSWORD}' | base64 -d)
mysql -h 127.0.0.1 -P 3306 -uroot -p"$ROOT_PASS"
```

`kubectl port-forward` 只监听本机回环地址，命令退出即断开。

**方式二：exec 进 MySQL Pod。** 适合无需在本机安装客户端的场景，密码已注入 Pod 环境变量：

```bash
kubectl -n cgzair-aiops exec -it deploy/nexus-hilbert-mysql -- \
  sh -c 'mysql -u"$MYSQL_USER" -p"$MYSQL_PASSWORD" "$MYSQL_DATABASE"'

# root 账号按需使用
kubectl -n cgzair-aiops exec -it deploy/nexus-hilbert-mysql -- \
  sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" "$MYSQL_DATABASE"'
```

**方式三：集群内临时客户端 Pod。** 适合验证集群内连通性或从集群网络访问数据库：

```bash
kubectl -n cgzair-aiops run mysql-client --rm -it --restart=Never --image=mysql:8.0 -- sh
# 进入 Pod 后：
mysql -h nexus-hilbert-mysql -P 3306 -u nexus_hilbert -p nexus_hilbert
```

若设置了 `mysql.enabled=false` 并使用外部数据库，则不存在上述 Service，直接使用 `database.host` 指向的外部地址和凭据连接。Helm release 名不是默认的 `nexus-hilbert` 时，Service、Deployment 与 Secret 名称以实际 `<fullname>` 前缀为准。若需让固定运维机长期访问，应单独创建 `NodePort` 或 `LoadBalancer` Service 并限制来源 IP，不要修改现有 ClusterIP Service。

## 存储与持久化

默认启用的 PVC：

| PVC 名称 | 挂载路径 | 默认大小 |
| --- | --- | --- |
| `<fullname>-manager-data` | `/var/lib/nexus-hilbert`（技能、工作区、生成页面、附件、tool results 等） | 20Gi |
| `<fullname>-cmdb-files` | `/var/lib/nexus-hilbert/cmdb-files` | 10Gi |
| `<fullname>-mysql-data` | `/var/lib/mysql` | 20Gi |
| `<fullname>-qdrant-data` | `/qdrant/storage` | 10Gi |

启用可选内置 Prometheus（`prometheus.enabled=true`）时还会创建 `<fullname>-prometheus-data`（挂载 `/prometheus`，默认 20Gi）及对应本地 PV。

当前集群没有 StorageClass，因此 Chart 默认启用 `storage.localPV` 并渲染 4 个与 PVC 预绑定的本地静态 PV（`manifests/pv-local.yaml` 还包含额外的 edge-artifacts PV）；没有对应 PV 时 PVC 会一直 Pending，Pod 会报 `unbound immediate PersistentVolumeClaims`。在目标节点准备目录并设置属主：

```bash
mkdir -p /data/k8s/nexus-hilbert/{manager,cmdb-files,mysql,qdrant}
chown 65532:65532 /data/k8s/nexus-hilbert/manager /data/k8s/nexus-hilbert/cmdb-files
chown 999:999     /data/k8s/nexus-hilbert/mysql
```

Helm 可通过 `--set storage.localPV.nodeName=<节点>`、`--set storage.localPV.basePath=<路径>` 调整；使用动态供给集群时设置 `--set storage.localPV.enabled=false` 并配置各组件 `*.persistence.storageClass`。使用已有 PVC 时设置 `*.persistence.existingClaim`（对应 PV 不再渲染）。

Helm 各组件通过 `*.persistence.storageClass`（缺省回退到 `global.storageClass`）、`size`、`existingClaim`、`accessModes` 调整；`persistence.enabled=false` 会改用 `emptyDir`，仅适合临时验证。多个组件都有 `persistence.existingClaim` 时可复用已有 PVC。PVC 使用 `ReadWriteOnce` 与 `Recreate` 策略，扩容或迁移前先备份数据；MySQL 数据卷、manager 数据卷和 CMDB 附件需要纳入备份。原生清单中直接修改 `pv-local.yaml` 和对应 PVC 的 `storageClassName` / `storage` 字段（或先创建对应 PVC 并改为引用）。

Edge 安装制品目录可通过 `edgeArtifacts.existingClaim` 挂载一个包含 `install.sh`、`nexus-hilbert-edge-*`、`edge-bundles` 等内容的 PVC，manager 会只读挂载到 `/usr/share/nexus-hilbert/edge-bundles`，Web 会只读挂载到 `/usr/share/nginx/html/edge`。不提供时 Web 不会提供 `/install.sh` 与 `/edge/*` 下载路径，但控制面其余功能正常。

### Edge 安装制品暂存（`/edge` 与 `/edge/windows/`）

原生清单和 Chart 的 `edge-artifacts` PVC 是节点本地 PV（默认 `/data/k8s/nexus-hilbert/edge-artifacts`），且在 web / manager Pod 内**只读**挂载。只把服务部署起来不会自动生成制品：缺少目录时 `/install.sh`、`/edge/*`、`/edge/windows/*` 会返回 404。

Linux 制品（`install.sh`、`uninstall.sh`、`apply-pending-upgrade.sh`、`nexus-hilbert-edge-linux-{amd64,arm64}`、插件和 `edge-bundle-linux-{amd64,arm64}-<version>.tar.gz`）按当前 `VERSION` 构建并写入该 PV 根目录：

```bash
# 首次构建需要 Linux 插件（输出 bin/linux-{amd64,arm64}/<plugin>）
make fetch-edge-plugins-linux EDGE_PLUGIN_ARCHES="linux-amd64 linux-arm64"

# 构建双架构 Edge 二进制与升级包，再通过临时 hostPath Pod 写入 PV 根目录；
# 只覆盖已知制品文件，保留 windows/ 和目录内其他文件，完成后自动删除该 Pod
make stage-k8s-edge-linux
```

Windows 制品（含 `manifest.json`）按当前 `VERSION` 构建并写入该 PV：

```bash
# 首次构建需要 Windows 插件（输出 bin/windows-amd64/<plugin>.exe）
make fetch-edge-plugins-windows

# 构建 modern/legacy supervisor+worker 与 installer，生成 manifest.json，
# 通过临时 hostPath Pod 原子替换 <PV 目录>/windows/，完成后自动删除该 Pod
make stage-k8s-edge-windows
```

两个脚本默认命名空间 `cgzair-aiops`、PVC `nexus-hilbert-edge-artifacts`，自动从 PV 读取节点与宿主目录、从 `deploy/nexus-hilbert-web` 读取辅助 Pod 镜像；跨命名空间、自定义 PV 或未部署 web Deployment 时用 `--namespace`、`--claim`、`--node`、`--host-path`、`--image` 指定。已构建过二进制时可加 `--skip-build`，配合 `--bin-dir` 复用自定义构建目录；Linux 脚本还支持 `--bundle-dir`、`--version`。

发布或暂存后运行只读一致性校验（检查 Harbor chart、Edge 镜像及平台、Linux 升级包 checksum、Linux Edge 二进制版本和 Windows manifest 版本）：

```bash
make verify-k8s-edge-artifacts PUBLIC_URL=https://nxhilbert.aiops.cgzair.com
```

单架构集群（例如仅 amd64 节点）可加 `--arches linux/amd64`：

```bash
bash scripts/verify-k8s-edge-artifacts.sh \
  --public-url https://nxhilbert.aiops.cgzair.com \
  --arches linux/amd64
```

手工验证：

```bash
curl -kI https://nxhilbert.aiops.cgzair.com/edge/windows/nexus-hilbert-edge-installer.exe
curl -k  https://nxhilbert.aiops.cgzair.com/edge/windows/manifest.json
kubectl -n cgzair-aiops exec deploy/nexus-hilbert-web -- \
  ls -la /usr/share/nginx/html/edge/windows/
```

Windows 制品目录独立于 Linux bundle，升级后如需与新版本一致，应重新执行 `make stage-k8s-edge-windows`（脚本按仓库 `VERSION` 重写 `manifest.json` 和全部文件）。

如果暂时没有可调度到 PV 节点的 Pod 写权限，也可以直接在节点 `aiops-node-172030006099` 上准备 `/data/k8s/nexus-hilbert/edge-artifacts/windows/`：文件名采用扁平命名（`nexus-hilbert-edge-installer.exe`、`nexus-hilbert-edge-supervisor-windows-amd64.exe`、`nexus-hilbert-edge-worker-windows-amd64.exe`、`*-legacy-windows-amd64.exe`、`<plugin>-windows-amd64.exe`），并运行 `bash dist/build-windows-manifest.sh /data/k8s/nexus-hilbert/edge-artifacts/windows "$(cat VERSION)"` 生成 `manifest.json`。

## Web 入口与 TLS

默认 `web.ingress.enabled=true`，IngressClass 为集群现有的 `nginx`，host 为 `nxhilbert.aiops.cgzair.com`，并默认引用共享通配符 TLS Secret `aiops-wildcard-tls`（`web.ingress.annotations` 使用 `nginx.org/*` 调整请求体上限和超时）。`web.service.type=ClusterIP`，Service 监听 80 转发到 nginx 的 8080（HTTP，TLS 由入口层终止）。

Chart 会自动为 web Ingress 补上 `nginx.org/websocket-services: <web Service 名>`。`nginxinc/kubernetes-ingress` 默认不转发 `Upgrade`/`Connection` 请求头，缺少该注解时 WebSSH（`/api/v1/devices/{id}/shell`）握手会被入口层降级为普通 HTTP，浏览器表现为“连接异常断开”；手工维护 `manifests/web.yaml` 或改用其他 Ingress 控制器时需保持等价配置。

`cgzair-aiops` 命名空间统一使用共享通配符自签证书 Secret **`aiops-wildcard-tls`**
（证书 SAN：`*.aiops.cgzair.com`、`aiops.cgzair.com`），`nxhilbert.aiops.cgzair.com` 与同命名空间的
grafana / prometheus / alertmanager / pushgateway / nexus-laplace / nexus-laplace-dingtalk /
nexus-morse / vaultwarden 共用该 Secret。证书文件统一放在 cgzair-devops 仓库
`monitor/v4.0/chart/files/certs/aiops.cgzair.com.crt` / `aiops.cgzair.com.key`，由 monitor chart 创建 Secret；
若需单独创建/更新（优先替换为正式通配符证书；下面为自签证书创建示例，自签名证书需要客户端信任）：

```bash
# 使用统一通配符自签证书（文件来自 cgzair-devops monitor/v4.0/chart/files/certs/）
kubectl -n cgzair-aiops create secret tls aiops-wildcard-tls \
  --cert=aiops.cgzair.com.crt \
  --key=aiops.cgzair.com.key \
  --dry-run=client -o yaml | kubectl apply -f -

# 校验证书 SAN 和有效期（需包含 DNS:*.aiops.cgzair.com）
openssl x509 -in aiops.cgzair.com.crt -noout -subject -dates -ext subjectAltName
```

后期替换为正式证书时，用覆盖 `*.aiops.cgzair.com` 的正式证书覆盖同一对文件，
重新执行 `monitor/v4.0/apply-config.sh`（或上面的 Secret 更新命令）即可，无需修改 Ingress。
`manifests/create-secrets.sh` 在 Secret 不存在且未提供 `TLS_CERT`/`TLS_KEY` 时也会默认生成
`*.aiops.cgzair.com` 自签证书；`TLS_CERT` / `TLS_KEY` 可指向任意通配符正式证书文件。

如果集群没有安装 Ingress Controller，可设置 `web.ingress.enabled=false` 并改用 `web.service.type=NodePort` / `LoadBalancer`，或本地验证端口转发：

```bash
kubectl -n cgzair-aiops port-forward svc/nexus-hilbert-web 8080:80
# 访问 http://127.0.0.1:8080
```

如需修改 Ingress 注解或 TLS Secret 名称，可在 Helm values 中覆盖；使用 cert-manager 的集群可以改为签发证书注解：

```yaml
web:
  ingress:
    enabled: true
    className: nginx
    annotations:
      cert-manager.io/cluster-issuer: letsencrypt
    hosts:
      - host: nxhilbert.aiops.cgzair.com
        paths:
          - path: /
            pathType: Prefix
    tls:
      - secretName: aiops-wildcard-tls
        hosts:
          - nxhilbert.aiops.cgzair.com
```

nginx 使用 `X-Forwarded-Proto` 保留入口层传递的协议，API/WS/SSE、CMDB 与 `/healthz`、`/readyz` 路由均由 Web 的 nginx ConfigMap 提供。默认使用外部 Prometheus，因此不渲染内置 `/prometheus/` 代理与写入路由；启用内置 Prometheus（`prometheus.enabled=true`）时才渲染这些路由。原生清单的 Ingress 在 `manifests/web.yaml` 中，可按需调整 `tls` / annotations。

## Edge 隧道

Frontier 在集群内提供 `40011`（manager 连接）和 `40012`（Edge 连接）。默认只创建 ClusterIP Service，Edge 无法直接访问。对外暴露可选方式：

- 打开 `frontier.tunnelService.enabled=true`（默认类型 `LoadBalancer`，可改为 `NodePort`，并通过 `annotations` / `loadBalancerIP` 适配云厂商或 MetalLB）。
- 或自行用 LoadBalancer / NodePort / 四层转发暴露 `40012`。

Edge 安装命令中的 `--server-edge-addr=<外部地址>:40012` 应指向该入口，`--server-http-addr` 指向 `https://nxhilbert.aiops.cgzair.com`（或实际域名）。manager 的 `NEXUS_HILBERT_PUBLIC_URL` 取 `config.publicURL`。

## 可选观测与数据面

- `config.logsQueryURL` / `config.tracesQueryURL` / `config.profilesQueryURL`：manager 查询 Loki / Tempo / Pyroscope 的地址；默认 `off` 时对应页面停用而不是持续报错。
- `config.ingest.logsUpstream` / `tracesUpstream` / `profilesUpstream`：填写 `host:port`（如 `loki.monitoring.svc:3100`）后，Web 的 nginx ConfigMap 会启用对应的 Edge 数据面路由（`/loki/api/v1/push`、`/v1/traces`、`/v1development/profiles`）。留空时不渲染这些路由。
- `config.grafanaInternalURL`：Grafana 地址，默认 `https://grafana.aiops.cgzair.com`；`config.grafanaTLSInsecure` 默认 `true`（集群通配符证书为自签证书）。Chart 不代理 `/grafana/`。首次启动该值写入 `system_settings`，已有数据库的部署需在「设置 → 集成」更新；Grafana 跳转和 CI 监控内嵌要求浏览器能够访问该地址，并在 Grafana 中创建 Service Account Token。
- `prometheus.enabled`：默认 `false`，通过 `prometheus.external.url: https://prom.aiops.cgzair.com` 使用集群 kube-prometheus-stack；`prometheus.external.tlsInsecure` 默认 `true`（自签证书）。若两者都未配置，manager 的 `NEXUS_HILBERT_PROM_ENABLED` 会自动设为 `false`。使用集群 Prometheus 接收 remote_write 前，需在 kube-prometheus-stack 中启用 `enableRemoteWriteReceiver`（等价于 `--web.enable-remote-write-receiver`）；设置 `prometheus.enabled=true` 可改用 Chart 内置单副本 Prometheus，并在 Web 中重新提供 `/prometheus/` 路由。
- `qdrant.enabled=false` 时可设置 `qdrant.external.url`；否则不向 manager 注入 `NEXUS_HILBERT_QDRANT_URL`。
- `config.otelEndpoint`：manager 与 CMDB 的 OTLP/HTTP 导出地址（`host:port`）。

原生清单部署时，相应配置在 `manifests/manager.yaml` 的 ConfigMap 中修改（TLS 跳过开关为 `NEXUS_HILBERT_PROM_TLS_INSECURE` / `NEXUS_HILBERT_GRAFANA_TLS_INSECURE`）。

Telemetry Gateway / Kubernetes Edge 的部署使用 `nexus-hilbert-edge` Chart，与本 Chart 独立升级。

## 验证、升级与回滚

```bash
# 首次部署或升级后查看状态
kubectl -n cgzair-aiops get pods,pvc,svc,ingress
kubectl -n cgzair-aiops rollout status deploy/nexus-hilbert-manager
kubectl -n cgzair-aiops rollout status deploy/nexus-hilbert-cmdb

# 集群内探活
kubectl -n cgzair-aiops port-forward svc/nexus-hilbert-manager 8080:8080
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

- Helm 升级使用相同 release 名执行 `helm upgrade`；原生清单升级重新执行 `kubectl apply -k deploy/kubernetes/nexus-hilbert/manifests`。manager 和 CMDB 应作为同一版本一起升级。数据库 schema 由启动时的 GORM AutoMigrate 管理（CMDB 使用 MySQL advisory lock 协调迁移），没有独立 migrate 步骤。
- Helm 回滚前先备份 MySQL 与数据卷，再执行 `helm rollback nexus-hilbert <revision>`；原生清单回滚需恢复上一版本清单文件后重新 apply。旧版本可忽略新增表；如果新版本已写入旧代码不理解的字段数据，回滚前需恢复数据库备份。
- 修改 `config` / `manager.env` 后 Helm Deployment 会因 ConfigMap checksum 变化自动滚动更新；原生清单修改 ConfigMap 后需手动 `kubectl rollout restart`；修改 Secret 后同样需要手动 `kubectl rollout restart`。

本地校验 Chart 打包与模板渲染：

```bash
make test-k8s-cloud-chart
# 发布前（需 Helm 与 registry 登录）
make publish-k8s-cloud-chart
```

`scripts/test-k8s-cloud-chart.sh` 会校验默认渲染（包含默认命名空间 `cgzair-aiops` 与默认域名）、Secret 行为、外部依赖组合、Ingress/NodePort/Edge 端口、数据面路由、原生清单与非法参数；同时检查 Chart 内的 `files/prometheus-rules.yml` 与 `deploy/install/prometheus-rules.yml` 保持一致。

## 限制

- 内置 MySQL、Qdrant、Frontier 以及可选启用的 Prometheus 均为单副本，不提供高可用；生产环境的外部依赖通过上述配置接入。
- manager 固定为单副本（Chart 会拒绝 `manager.replicas != 1`），因为本地状态目录和后台 worker 没有多副本协调。
- Chart/清单不包含 Compose 安装中的可选观测/文件预览组件，所需页面和 Edge 数据面路由需要按上面配置外部服务。
- 原生清单是当前版本的静态渲染结果，版本升级或参数调整较多的场景优先使用 Helm Chart。
