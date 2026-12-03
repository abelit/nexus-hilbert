//go:build windows

package edgedirs

// Windows 部署目录约定。
//
//   - binary → C:\Program Files\nexus-hilbert-edge\bin\
//   - data   → C:\ProgramData\nexus-hilbert\
//
// ProgramData 是 Windows Service 标准数据目录，NetworkService 可写。
const (
	BinDir        = `C:\Program Files\nexus-hilbert-edge\bin`
	DataDir       = `C:\ProgramData\nexus-hilbert`
	PluginWorkDir = `C:\ProgramData\nexus-hilbert\plugins`
	StageDir      = `C:\ProgramData\nexus-hilbert\upgrade`
)

// HealthFile 是 worker.exe 与 supervisor.exe 之间的 health.json IPC 文件路径。
const HealthFile = DataDir + `\health.json`

// WorkerBinary 是 worker.exe 在 BinDir 下的文件名。
const WorkerBinary = "nexus-hilbert-edge-worker.exe"
