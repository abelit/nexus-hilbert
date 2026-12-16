# Fork 维护与上游同步流程

本文记录 `abelit/nexus-hilbert` 这个二次开发 fork 的分支模型、上游同步和
发版方式。向上游提交变更仍按 [CONTRIBUTING.md](../../CONTRIBUTING.md) 执行；
本文只覆盖 fork 自身的维护。

## 仓库与远端

| 远端 | 地址 | 用途 |
| --- | --- | --- |
| `origin` | `git@github.com:abelit/nexus-hilbert.git` | 个人 fork，存放二开分支 |
| `upstream` | `git@github.com:ongridio/ongrid.git` | 上游开源仓库，只 fetch |

`upstream` 的 push URL 保持 `DISABLED`，防止误推。需要保留拉取能力时不要删除
该远端。

## 分支模型

```text
upstream/main ──► upstream-main      本地镜像，只做快进
                       │ 按需 cherry-pick
                       ▼
main ◄── merge --no-ff ── hilbert-dev  日常开发与验证
```

| 分支 | 生命周期 | 职责 | 规则 |
| --- | --- | --- | --- |
| `upstream-main` | 长期 | 上游 `main` 的本地镜像 | 只允许 `--ff-only` 快进，禁止提交和开发 |
| `hilbert-dev` | 长期 | 二开开发、上游修复移植、验证 | 禁止 rebase 和 force push |
| `main` | 长期 | 本地集成主干，只接收已验证的 `hilbert-dev` | 通过本地 `merge --no-ff` 更新 |
| `feat/*`、`fix/*`、`chore/*` | 临时 | 单个变更 | 一个分支一个逻辑变更 |

## 上游同步（v0.23.0 起）

v0.23.0 把 Go module 改为 `github.com/abelit/nexus-hilbert`，并重命名了
`cmd/` 目录。**不再把 `upstream-main` 直接 merge 进 `hilbert-dev`**：上游每个
改动 import 的文件都会与 fork 冲突，合并成本会持续放大。

需要上游修复时按提交移植：

```bash
git switch upstream-main
git pull --ff-only

git switch -c fix/port-<topic> main
git cherry-pick -x <upstream-sha>
bash scripts/rename-module.sh    # 把上游 import 重写为 fork module
```

如果补丁涉及品牌文案、旧路径或旧协议，按本仓库的命名规范调整，并运行：

```bash
make build
GOOS=windows go build ./cmd/nexus-hilbert-edge-supervisor
go test ./internal/... -skip '^TestAPICatalogAccountsForEveryStaticRoute$'
bash scripts/check-brand.sh --report
```

`go build ./...` 在 Linux 上不可用：`cmd/nexus-hilbert-edge-supervisor` 整包
`//go:build windows`；用 `make build` 与上面的 Windows 交叉编译验证。

确认没有意外改动后，合入 `main` 并删除临时分支。不要在一个 PR 里混合多个
上游提交。

## 日常开发

```bash
git switch hilbert-dev
# 开发、提交、验证……
git push origin hilbert-dev
```

`hilbert-dev` 跟踪 `origin/hilbert-dev`。上游更新只通过 `upstream-main` 参考，
不直接拉进开发分支。

## 验证

按 [AGENTS.md](../../AGENTS.md#验证与交付) 执行：

```bash
make build
go test -race <affected packages>
go test ./...
make arch-lint
cd web && npm test && npm run build && npm run lint
```

代码验证、CI 通过、合并和发布是不同状态；PR 后运行
`gh pr checks <number> --repo abelit/nexus-hilbert`，失败或等待中如实说明。

## 发版

- 标准发布源：GitHub Releases（CI 从 GitHub-hosted runner 发布）。
- 设置 → 升级默认从 GitHub Releases 读取版本元数据。GitHub 不可达的环境可用
  `NEXUS_HILBERT_RELEASE_API_URLS`、`NEXUS_HILBERT_RELEASE_DOWNLOAD_BASE`
  指向镜像，或由管理员在设置页填写；容器需要走宿主机代理时设置
  `HTTPS_PROXY=http://host.docker.internal:7890`，并让代理接受 docker 网桥连接。
- 每套客户环境把对应 tag 同步到自己的 RustFS：
  `scripts/sync-release-assets.sh --from github --tag <tag> --to rustfs`。
- 镜像与 Helm Chart 发布到 `harbor.aiops.cgzair.com/aiopsnexusnova`。
- 首个改名版本 `v0.23.0` 要求 Edge 重跑安装脚本跨过服务名/路径边界。

## 与上游的关系

Nexus Hilbert 是独立 fork，基于 Nexus Hilbert（AGPLv3）。上游名称、Logo 和品牌资产
仍受 [TRADEMARK.md](../../TRADEMARK.md) 约束；对上游的引用只用于说明来源。
