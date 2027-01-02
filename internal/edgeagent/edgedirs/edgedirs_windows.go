//go:build windows

package edgedirs

// Windows 部署目录约定。
//
//   - binary → C:\Program Files\nexus-hilbert-edge\bin\
//   - data   → C:\ProgramData\nexus-hilbert-edge\
//
// ProgramData 是 Windows Service 标准数据目录，NetworkService 可写。
// 目录名必须与 installer（tools/windows-installer）和文档保持一致：
// installer 加固的是 C:\ProgramData\nexus-hilbert-edge，运行时若写到
// C:\ProgramData\nexus-hilbert 会绕过 ACL 握手并在首次安装时失败。
const (
	BinDir        = `C:\Program Files\nexus-hilbert-edge\bin`
	DataDir       = `C:\ProgramData\nexus-hilbert-edge`
	PluginWorkDir = `C:\ProgramData\nexus-hilbert-edge\plugins`
	StageDir      = `C:\ProgramData\nexus-hilbert-edge\upgrade`
)

// HealthFile 是 worker.exe 与 supervisor.exe 之间的 health.json IPC 文件路径。
const HealthFile = DataDir + `\health.json`

// WorkerBinary 是 worker.exe 在 BinDir 下的文件名。
const WorkerBinary = "nexus-hilbert-edge-worker.exe"
