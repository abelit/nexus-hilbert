// install_windows.go 实现 supervisor.exe --install / --uninstall 子命令
//。
// --install --token <X> --cloud-addr <X> --access-key <X> [--collector-mode off] [--plugin-bin-dir <P>] [--plugin-work-dir <P>]:
// 或 --install --config-file <P>：从受限 ACL 的 JSON 文件读取
// cloud_addr / access_key / secret_key / collector_mode / plugin_*_dir /
// tls_* / scrape_config_file。使用 --config-file 时 secret 只能来自文件，
// 不允许同时传 --token，避免 secret 出现在 argv。
//   1. DPAPI CryptProtectData(token) → secrets.enc
//   2. 验证 CryptUnprotectData(secrets.enc) 能还原
//   3. 清零明文 token 内存
//   4. sc.exe create → 启动服务
//   5. 写注册表 Environment MultiString（cloud_addr / access_key / collector_mode / plugin_*_dir）
// --uninstall:
//   1. sc.exe stop + delete（注册表 Environment 字段随服务键一起清除）
//   2. 删除 secrets.enc
// 安全：明文 token 仅在 CLI flag 时刻存在于内存，加密后立即清零。
// 不写日志/临时文件。Go string 不可变（无法真正清零 argv），但 []byte 可以。
// 注：access_key 暂以明文存于 Environment（与 R4 现状一致； 仅要求 SECRET_KEY
// 走 DPAPI，ACCESS_KEY 在现有  服务中也是明文环境变量）。
//  深化：runInstall 从 66 行单体函数拆为 ≤30 行 orchestrator，
// 3 个正交关注点委托给 install 包接口（SecretStore / ServiceController / EnvWriter）。

//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/edgedirs"
	"github.com/abelit/nexus-hilbert/internal/edgeagent/install"
)

// secretsFileName 是 DPAPI 加密的 token 文件名。
const secretsFileName = "secrets.enc"

// legacyDataDir 是重命名前的 ProgramData 目录。重装/升级时先把其中
// secrets.enc、插件配置和采集状态复制到新目录，避免重新注册或丢失凭证。
const legacyDataDir = `C:\ProgramData\ongrid-edge`

// serviceRegKeyPath 是 Windows Service 注册表路径（HKLM 前缀由 registry.OpenKey 自动加）。
const serviceRegKeyPath = `SYSTEM\CurrentControlSet\Services\` + serviceName

// installOptions 是 --install 子命令接收的所有参数。
type installOptions struct {
	// Token 是 broker SECRET_KEY（DPAPI 加密后存 secrets.enc）。必需。
	Token string
	// CloudAddr 是 frontier broker 地址（host:port）。必需。
	CloudAddr string
	// AccessKey 是 broker ACCESS_KEY（明文存服务 Environment）。必需。
	AccessKey string
	// CollectorMode 是 node_* 采集模式（off / all），默认 off。
	CollectorMode string
	// PluginBinDir / PluginWorkDir 可选，缺省由 edgedirs 默认值决定。
	PluginBinDir  string
	PluginWorkDir string
	// TLSCAFile 是 frontier TLS CA 证书路径（PEM）。可选；空 = plaintext。
	// 当 frontier 启用 TLS时必需。
	TLSCAFile string
	// TLSServerName 是 TLS SNI / 证书 CN。可选；当 TLSCAFile 非空且
	// CloudAddr 是 IP 字面量时必需（Go TLS 需要显式 ServerName）。
	TLSServerName string
	// ScrapeConfigFile 是 worker metrics plugin 加载的 scrape.yaml 路径
	// （NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE env）。可选；空 = Validate 填
	// edgedirs.DataDir/scrape.yaml 默认值。
	// 必需场景：collector_mode=auto 且有自定义 metrics 需 scrape。
	// 缺失会导致 worker 用 embedded baseline 只 scrape windows_exporter，
	// 自定义 metrics 全断（NSSM→supervisor 切换功能回退，修复）。
	ScrapeConfigFile string
	// ConfigFile 是 --config-file <P> 指定的 JSON 配置文件。设置时从文件
	// 读取所有字段，secret 不再从 argv 读取；Validate 读完后调用方负责
	// 删除该文件（installer 在安装成功/失败后都会删除）。
	ConfigFile string
	// configLoaded 防止 Validate 被重复调用时把文件里的 secret 当成 argv
	// secret 而误报冲突。
	configLoaded bool
}

// installConfigFile 是 --config-file 的 JSON 结构。字段与 CLI 参数一一对应，
// 使用 DisallowUnknownFields 拒绝拼写错误。
type installConfigFile struct {
	CloudAddr        string `json:"cloud_addr"`
	AccessKey        string `json:"access_key"`
	SecretKey        string `json:"secret_key"`
	CollectorMode    string `json:"collector_mode"`
	PluginBinDir     string `json:"plugin_bin_dir"`
	PluginWorkDir    string `json:"plugin_work_dir"`
	TLSCAFile        string `json:"tls_ca_file"`
	TLSServerName    string `json:"tls_server_name"`
	ScrapeConfigFile string `json:"scrape_config_file"`
}

// loadConfigFile 从 --config-file 填充 installOptions。secret 只允许来自
// 文件：同时出现 --token 直接报错，确保它不会出现在 argv 中。
// 读取完成后立即清零原始 JSON 字节（Go string 副本不可清零，但至少不额外
// 保留一份明文缓冲）。
func (o *installOptions) loadConfigFile() error {
	if o.ConfigFile == "" || o.configLoaded {
		return nil
	}
	if o.Token != "" {
		return errors.New("--token cannot be combined with --config-file: the secret must come from the config file only")
	}

	data, err := os.ReadFile(o.ConfigFile)
	if err != nil {
		return fmt.Errorf("read --config-file %q: %w", o.ConfigFile, err)
	}
	var cfg installConfigFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return fmt.Errorf("parse --config-file %q: %w", o.ConfigFile, err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("parse --config-file %q: unexpected trailing data", o.ConfigFile)
	}
	zeroBytes(data)

	o.Token = strings.TrimSpace(cfg.SecretKey)
	o.CloudAddr = strings.TrimSpace(cfg.CloudAddr)
	o.AccessKey = strings.TrimSpace(cfg.AccessKey)
	if cfg.CollectorMode != "" {
		o.CollectorMode = cfg.CollectorMode
	}
	if cfg.PluginBinDir != "" {
		o.PluginBinDir = cfg.PluginBinDir
	}
	if cfg.PluginWorkDir != "" {
		o.PluginWorkDir = cfg.PluginWorkDir
	}
	if cfg.TLSCAFile != "" {
		o.TLSCAFile = cfg.TLSCAFile
	}
	if cfg.TLSServerName != "" {
		o.TLSServerName = cfg.TLSServerName
	}
	if cfg.ScrapeConfigFile != "" {
		o.ScrapeConfigFile = cfg.ScrapeConfigFile
	}
	o.configLoaded = true
	return nil
}

// Validate 校验必需字段并应用默认值。--config-file 在其余校验之前读取。
func (o *installOptions) Validate() error {
	if err := o.loadConfigFile(); err != nil {
		return err
	}
	if o.Token == "" {
		return fmt.Errorf("--token <X> (or secret_key in --config-file) is required")
	}
	if o.CloudAddr == "" {
		return fmt.Errorf("--cloud-addr <host:port> is required")
	}
	if o.AccessKey == "" {
		return fmt.Errorf("--access-key <X> is required")
	}
	if o.CollectorMode == "" {
		o.CollectorMode = "off"
	}
	if o.PluginBinDir == "" {
		o.PluginBinDir = edgedirs.BinDir
	}
	if o.PluginWorkDir == "" {
		o.PluginWorkDir = edgedirs.PluginWorkDir
	}
	if o.ScrapeConfigFile == "" {
		o.ScrapeConfigFile = filepath.Join(edgedirs.DataDir, "scrape.yaml")
	}
	// TLSCAFile 非空时校验文件存在（ca.pem validation）。
	// 缺失会导致 install 成功但 worker tunnel dial 必失败（"force closed"），
	// 排查成本高 — install 时 fail-fast。
	if o.TLSCAFile != "" {
		if _, err := os.Stat(o.TLSCAFile); err != nil {
			return fmt.Errorf("--tls-ca-file %q: %w", o.TLSCAFile, err)
		}
	}
	return nil
}

// envPairs 返回写入服务 Environment 字段的 KEY=VALUE 多字符串数组。
// 顺序固定，便于人工排查与重装比对。
// TLS env vars 只在用户显式提供 --tls-ca-file / --tls-server-name 时
// 写入。缺失会导致 frontier TLS 连接失败（"force closed"）—
// 必须传 --tls-ca-file C:/nexus-hilbert-edge/ca.pem。
func (o *installOptions) envPairs() []string {
	pairs := []string{
		"NEXUS_HILBERT_EDGE_CLOUD_ADDR=" + o.CloudAddr,
		"NEXUS_HILBERT_EDGE_ACCESS_KEY=" + o.AccessKey,
		// SECRET_KEY 由 secrets.enc 提供（DPAPI），不写入 Environment
		"NEXUS_HILBERT_EDGE_COLLECTOR_MODE=" + o.CollectorMode,
		"NEXUS_HILBERT_EDGE_PLUGIN_BIN_DIR=" + o.PluginBinDir,
		"NEXUS_HILBERT_EDGE_PLUGIN_WORK_DIR=" + o.PluginWorkDir,
		// secrets.enc 路径（让 worker main.go 知道从哪加载 DPAPI token）
		"NEXUS_HILBERT_EDGE_SECRETS_FILE=" + filepath.Join(edgedirs.DataDir, secretsFileName),
		// 升级暂存/健康标记根目录。显式写入避免 worker 依赖编译期默认值；
		// 缺失时 writeHealthMarker 会跳过，升级会被 supervisor 回滚。
		"NEXUS_HILBERT_EDGE_UPGRADE_STAGE_DIR=" + edgedirs.StageDir,
		// scrape.yaml 路径（worker metrics plugin 加载自定义 scrape targets；
		// 缺失会让 worker 用 embedded baseline 只 scrape windows_exporter）
		"NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE=" + o.ScrapeConfigFile,
	}
	if o.TLSCAFile != "" {
		pairs = append(pairs, "NEXUS_HILBERT_EDGE_TLS_CA_FILE="+o.TLSCAFile)
		// TLS 锚点：记录"本机安装时启用过 TLS"。worker 侧据此在 CA 配置丢失时
		// fail-closed（拒绝明文降级拨号）而非静默回退明文 — 凭证通道不允许无感降级。
		pairs = append(pairs, "NEXUS_HILBERT_EDGE_TLS_REQUIRED=1")
	}
	if o.TLSServerName != "" {
		pairs = append(pairs, "NEXUS_HILBERT_EDGE_TLS_SERVER_NAME="+o.TLSServerName)
	}
	return pairs
}

// secureUpgradeDir 是 runInstall 的升级目录加固测试缝：生产路径指向
// install.EnsureSecureDir（真实 icacls ACL），测试注入 no-op / sentinel 错误
// 避免触碰真实 ProgramData 路径（与 install 包 ensureSecureDirFn 缝模式一致）。
var secureUpgradeDir = install.EnsureSecureDir

// runInstall 执行 --install 流程，编排接口的调用顺序。
// 编排顺序：
//  1. SecretStore.Install — DPAPI 加密 + round-trip 验证（内部自清理）
//  2. ServiceController.Create — sc.exe create（失败时回滚凭证）
//  3. ServiceController.ConfigureDefenderExclusion — Add-MpPreference
//  4. ServiceController.ConfigureRecovery — sc.exe failure（失败即中止：
//     recovery 承载 supervisor crash 自恢复契约，缺失则安装不可信）
//  5. EnvWriter.Write — registry Environment（失败不回滚服务）
//  6. ServiceController.Start — sc.exe start（失败即报错：自动化部署必须
//     收到真实退出码；不回滚已创建服务，保留现场供 SCM/nssm 排障）
// migrateLegacyDataDir copies the pre-rebrand ProgramData tree into the new
// location when the new tree has no persisted data. It preserves the encrypted
// secrets file byte-for-byte; DPAPI is machine-scoped, so the copied file
// remains readable by the service without re-enrollment.
//
// The installer writes its transient install-*.json handoff file into DataDir
// before invoking --install; that handoff alone must not count as existing
// data or a reinstall from ongrid-edge would never migrate.
func migrateLegacyDataDir(log *slog.Logger) error {
	entries, err := os.ReadDir(edgedirs.DataDir)
	if err == nil && hasPersistedEntries(entries) {
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read data dir: %w", err)
	}
	info, err := os.Stat(legacyDataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat legacy data dir: %w", err)
	}
	if !info.IsDir() {
		return nil
	}
	if err := copyDirTree(legacyDataDir, edgedirs.DataDir); err != nil {
		return fmt.Errorf("copy legacy data dir: %w", err)
	}
	log.Info("copied legacy data dir",
		slog.String("from", legacyDataDir),
		slog.String("to", edgedirs.DataDir))
	return nil
}

// hasPersistedEntries reports whether DataDir contains anything beyond the
// installer's transient install-*.json handoff file.
func hasPersistedEntries(entries []os.DirEntry) bool {
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, "install-") && strings.HasSuffix(name, ".json") {
			continue
		}
		return true
	}
	return false
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
		if err != nil {
			_ = in.Close()
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeOutErr := out.Close()
		closeInErr := in.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeOutErr != nil {
			return closeOutErr
		}
		return closeInErr
	})
}

func runInstall(
	log *slog.Logger, opts installOptions,
	ss install.SecretStore, sc install.ServiceController, ew install.EnvWriter,
) error {
	if err := opts.Validate(); err != nil {
		return err
	}

	// 将 token 转为 []byte 一次，全链路复用，defer 清零
	// Go string 不可变（argv 残留到进程退出），但 []byte 副本可以清零
	tokenBytes := []byte(opts.Token)
	defer zeroBytes(tokenBytes)

	// 先确保 data 目录本身存在且 ACL 已收紧，再做旧数据迁移 / 创建子目录。
	// EnsureSecureDir 会把带显式 ACE 的预植目录归档重建；若先写入文件再收紧，
	// 整个目录会被判定为不可信并归档，刚创建的子目录和迁移数据会一起丢失。
	if err := secureUpgradeDir(edgedirs.DataDir); err != nil {
		return fmt.Errorf("secure dir %s: %w", edgedirs.DataDir, err)
	}
	// 跨品牌重装时搬移旧 ProgramData；只在新目录不存在或为空时复制，
	// 已运行的新版数据不会被覆盖。新建条目会继承 DataDir 的受限 ACL。
	if err := migrateLegacyDataDir(log); err != nil {
		return err
	}
	// StageDir / PluginWorkDir 是升级链路的信任根：升级 bundle 无签名，完整性
	// 依赖目录 ACL（ProgramData 默认 ACL 允许 Users 创建文件）。必须显式收紧 —
	// 目录已存在时（迁移安装 / 旧版残留）ApplyDirACL 的继承标记也会刷新既有
	// 子树的继承 ACE，防止旧宽松 ACL 存活。
	for _, dir := range []string{edgedirs.StageDir, opts.PluginWorkDir} {
		if err := secureUpgradeDir(dir); err != nil {
			return fmt.Errorf("secure dir %s: %w", dir, err)
		}
	}

	// 1. 凭证（DPAPI 加密 + 验证；失败时 Install 内部自清理）
	if err := ss.Install(tokenBytes); err != nil {
		return err
	}

	// 2. 服务注册（失败时回滚凭证；`_ =` 丢弃回滚删除的次要错误 —
	// 主错误已确定，secrets.enc 残留可由重装或 --uninstall 清理）
	exePath, err := os.Executable()
	if err != nil {
		_ = ss.Remove()
		return fmt.Errorf("resolve executable path: %w", err)
	}
	// The pre-rebrand service name cannot be renamed in place. Stop and delete
	// it before registering nexus-hilbert-edge; data and DPAPI credentials stay.
	legacy := install.NewServiceController("ongrid-edge")
	_ = legacy.Stop()
	_ = legacy.Delete()

	if err := sc.Create(exePath); err != nil {
		_ = ss.Remove()
		return fmt.Errorf("create service: %w", err)
	}

	// 3. Defender exclusion
	if err := sc.ConfigureDefenderExclusion(); err != nil {
		log.Warn("failed to configure Windows Defender exclusion (non-fatal; AV may interfere with supervisor self-swap)",
			slog.String("err", err.Error()))
	}

	// 4. SCM failure recovery（+ failureflag — 失败即中止安装；
	//    service.go samesession=false + supervisor self-swap exit(0) 依赖此配置触发 SCM restart，
	//    配置缺失时服务不具备自恢复能力，交付它等同于假成功）
	if err := sc.ConfigureRecovery(); err != nil {
		return fmt.Errorf("configure SCM failure recovery: %w", err)
	}

	// 5. 环境配置（失败不回滚服务 — 由调用方决定是否 --uninstall）
	if err := ew.Write(opts.envPairs()); err != nil {
		log.Warn("service created but failed to set Environment; manual cleanup needed",
			slog.String("err", err.Error()))
		return fmt.Errorf("write service Environment: %w", err)
	}

	// 6. 启动（失败即返回错误——"install completed" 只允许在服务真正运行后出现；
	//    不回滚已创建的服务，保留现场供排障，--install 幂等可重跑）
	if err := sc.Start(); err != nil {
		return fmt.Errorf("start service: %w", err)
	}

	log.Info("install completed",
		slog.String("binary", exePath),
		slog.String("cloud_addr", opts.CloudAddr))
	return nil
}

// runUninstall 执行 --uninstall 流程。
func runUninstall(log *slog.Logger, sc install.ServiceController, ss install.SecretStore) error {
	// 1. 停止服务（忽略 "服务未运行" 错误）
	_ = sc.Stop()

	// 2. 删除服务（注册表 Environment 字段随服务键一起删除）
	if err := sc.Delete(); err != nil {
		return err
	}

	// 3. 删除 secrets.enc
	if err := ss.Remove(); err != nil {
		log.Warn("failed to remove secrets.enc", slog.String("err", err.Error()))
	}

	log.Info("uninstall completed")
	return nil
}

// zeroBytes 清零 byte slice（SecureString cleanup）。
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// parseInstallOptions 从 args 中提取所有 --install 子命令参数。
// 支持两种格式：--flag <VALUE> 和 --flag=<VALUE>。
func parseInstallOptions(args []string) installOptions {
	var opts installOptions
	for i := 0; i < len(args); i++ {
		a := args[i]
		// 提取 --flag 或 --flag=VALUE
		flag, inlineVal, hasInline := strings.Cut(a, "=")
		// 取值：优先 inline，否则看下一个 arg
		getValue := func() string {
			if hasInline {
				return inlineVal
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch flag {
		case "--token":
			opts.Token = getValue()
		case "--cloud-addr":
			opts.CloudAddr = getValue()
		case "--access-key":
			opts.AccessKey = getValue()
		case "--collector-mode":
			opts.CollectorMode = getValue()
		case "--plugin-bin-dir":
			opts.PluginBinDir = getValue()
		case "--plugin-work-dir":
			opts.PluginWorkDir = getValue()
		case "--tls-ca-file":
			opts.TLSCAFile = getValue()
		case "--tls-server-name":
			opts.TLSServerName = getValue()
		case "--scrape-config-file":
			opts.ScrapeConfigFile = getValue()
		case "--config-file":
			opts.ConfigFile = getValue()
		}
	}
	return opts
}
