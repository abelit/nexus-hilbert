//go:build windows

package main

// Windows default path constants. The directories are created by the
// supervisor.exe --install subcommand.
//
// Layout:
//   - binary → C:\Program Files\nexus-hilbert-edge\bin\
//   - data   → C:\ProgramData\nexus-hilbert-edge\
//
// ProgramData is the standard data directory for Windows services and is
// writable by the service account running the edge. Keep the directory name
// in sync with internal/edgeagent/edgedirs and tools/windows-installer: the
// installer hardens C:\ProgramData\nexus-hilbert-edge before handing off.

func defaultPluginBinDir() string { return `C:\Program Files\nexus-hilbert-edge\bin` }

func defaultPluginWorkDir() string { return `C:\ProgramData\nexus-hilbert-edge\plugins` }

func defaultStageDir() string { return `C:\ProgramData\nexus-hilbert-edge\upgrade` }

// defaultSecretsFile returns the default path of the DPAPI-encrypted
// secrets.enc, placed under ProgramData (writable by the service account).
func defaultSecretsFile() string { return `C:\ProgramData\nexus-hilbert-edge\secrets.enc` }
