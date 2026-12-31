# 告警恢复验证外部采集器

`nexus-hilbert-alert-collector` 用于把非 Prometheus 的拨测、关键交易或业务指标结果通过现有 `POST /api/v1/alert-cases/{id}/recovery-checks` 接口提交给 Manager。采集器只负责校验、幂等提交与有界重试，不直接修改案例状态；恢复状态仍由管理端恢复 worker 按策略评估。

## 构建与运行

```bash
make build-nexus-hilbert-alert-collector

# 推荐通过文件或环境变量提供 token，避免出现在进程参数中
export NEXUS_HILBERT_URL="https://hilbert.example.internal"
export NEXUS_HILBERT_COLLECTOR_TOKEN="$(cat /run/secrets/hilbert-collector-token)"
./bin/nexus-hilbert-alert-collector -input checks.ndjson
```

也可从标准输入读取，或使用 `-token-file`：

```bash
your-probe-producer | ./bin/nexus-hilbert-alert-collector \
  -manager-url https://hilbert.example.internal \
  -token-file /run/secrets/hilbert-collector-token \
  -input -
```

先做本地校验而不发起请求：

```bash
./bin/nexus-hilbert-alert-collector -dry-run -input checks.ndjson
```

参数：

| 参数 | 说明 |
| --- | --- |
| `-manager-url` | Manager 根地址，调用 `/api/v1/alert-cases/{id}/recovery-checks`；默认读 `NEXUS_HILBERT_URL` |
| `-token` | Bearer token；默认读 `NEXUS_HILBERT_COLLECTOR_TOKEN`，不建议在命令行直接传入 |
| `-token-file` | 从文件读取 token（去除首尾空白） |
| `-input` | NDJSON 文件路径，`-` 表示 stdin |
| `-dry-run` | 只做本地校验并输出将要提交的 payload（不含 token；可能包含 summary/evidence_ref，请仅在本地安全终端使用） |
| `-timeout` | 单次请求超时，默认 10 秒 |
| `-retries` | 对 429/5xx/网络错误的有界重试次数，默认 3（最大 10） |
| `-retry-delay` | 重试基础退避，默认 200ms，单次退避上限 2 秒 |

退出码：`0` 全部成功（或 dry-run 校验通过）；`1` 存在被拒绝或提交失败的记录；`2` 配置或输入打开失败。正常提交时 stdout 只输出计数和脱敏状态，不打印 token、摘要正文或响应正文；dry-run 会输出校验后的 payload，请仅在受控本地终端查看。

## NDJSON 记录格式

每行一个 JSON 对象；未知字段会被拒绝。示例：

```json
{"case_id":9,"check_type":"availability_probe","status":"passed","target":"checkout","source":"blackbox_probe","summary":"https probe healthy","evidence_ref":"blackbox:job/checkout","observed_at":"2026-12-31T06:00:00Z","valid_until":"2026-12-31T06:05:00Z"}
{"case_id":9,"check_type":"critical_transaction","status":"passed","target":"checkout-pay","source":"txn_probe","summary":"payment success","observed_at":"2026-12-31T06:00:00Z"}
{"case_id":9,"check_type":"key_metric","status":"passed","error_rate":0.01,"latency_ms":120,"source":"txn_probe","observed_at":"2026-12-31T06:00:00Z"}
```

字段：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `case_id` | 是 | 目标故障事件 ID |
| `check_type` | 是 | `availability_probe`、`critical_transaction` 或 `key_metric` |
| `status` | 是 | `passed`、`failed` 或 `unknown` |
| `target` / `summary` / `evidence_ref` | 否 | 目标、说明、证据引用；长度分别不超过 255/500/255 字节 |
| `source` | 否 | 采集器来源名，默认 `external_probe`，最长 64 字节 |
| `policy_version` | 否 | 策略版本；省略由恢复验证使用默认/当前策略版本 |
| `observed_at` | 否 | RFC3339 时间；省略时使用本次采集时间；不得晚于当前时间+1 分钟 |
| `valid_until` | 否 | RFC3339 时间，必须晚于 `observed_at` |
| `error_rate` / `latency_ms` | 条件 | `key_metric` 至少提供其一；错误率范围 0–1，时延非负 |
| `idempotency_key` | 否 | 自定义幂等键（≤128 字节）；省略时按案例与规范化 payload 生成确定性键 |

## 安全和幂等

- 采集器只接受 1000 条以内记录，单行上限 256KiB；逐条校验失败不会阻断后续记录。
- 对网络错误、429 和 5xx 按指数退避重试，最多 10 次；400/401/403/404/409 不做重试。
- 幂等键随 `Idempotency-Key` 头发送；相同记录重试不会创建重复检查。
- token 仅通过 Authorization 头发送，不写入日志、stdout 或 dry-run 输出。
- 采集端不得在 `summary` 或 `evidence_ref` 中写入凭据、原始消息正文或个人信息；Manager 侧仍会按案例权限、租户域和恢复策略校验。

## 与恢复 worker 的关系

提交成功后检查记录为追加式数据。当案例处于 `observing`：

- 必需检查失败会由恢复 worker 立即回退处理状态；
- 观察窗口到期且所有必需检查通过、证据未过期时转 `pending_close`；
- 缺少策略、缺少证据、结果 `unknown` 或过期时保持观察，不自动通过。
