//go:build linux

package edgedirs

// Linux 部署目录约定（FHS）。
//
// 注：Linux edge 没有 supervisor.exe（supervisor 是 Windows 专属）。
// 本文件仅为 cmd/nexus-hilbert-edge 未来 import 提供对称 API，supervisor 包
// 不会用到。
const (
	BinDir        = `/usr/local/bin`
	DataDir       = `/var/lib/nexus-hilbert-edge`
	PluginWorkDir = `/var/lib/nexus-hilbert-edge/plugins`
	StageDir      = `/var/lib/nexus-hilbert-edge/.upgrade`
)
