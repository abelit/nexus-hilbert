// Package logs is the edge-side `logs` plugin.
//
// It wraps an otelcol-contrib subprocess: nexus-hilbert-edge writes a validated
// Collector config derived from manager-pushed PluginConfig and lets the
// Collector write directly to built-in Loki or external Elasticsearch.
// nexus-hilbert-edge does not touch the log byte stream.
package logs

import (
	"log/slog"
	"path/filepath"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
)

// Name is the OTel signal name used as plugin identifier and as the
// directory key under <workDir>/plugins/.
const Name = "logs"

// New constructs the logs plugin. binDir is where nexus-hilbert-edge looks for
// the bundled otelcol-contrib binary; workDir is where rendered config,
// persistent receiver checkpoints/export queues, and subprocess logs live
// (typically /var/lib/nexus-hilbert-edge/plugins).
//
// The returned *plugins.SubprocessPlugin satisfies plugins.Plugin and is
// registered with the Supervisor by nexus-hilbert-edge main.
func New(binDir, workDir string, log *slog.Logger) plugins.Plugin {
	binary := plugins.BinaryPath(binDir, "otelcol-contrib")
	profile := plugins.ActiveProfile()
	pluginWorkDir := filepath.Join(workDir, Name)
	return plugins.NewSubprocess(plugins.SubprocessOpts{
		Name:       Name,
		Binary:     binary,
		WorkDir:    pluginWorkDir,
		ConfigFile: filepath.Join(pluginWorkDir, "otelcol.yaml"),
		ConfigRender: func(cfg plugins.PluginConfig) ([]byte, error) {
			return renderWithProfile(cfg, profile, pluginWorkDir)
		},
		ConfigValidator: plugins.OTelConfigValidator(binary, collectorExtraArgs(profile)...),
		Args: func(_ plugins.PluginConfig, configFile string) []string {
			return append([]string{"--config=" + configFile}, collectorExtraArgs(profile)...)
		},
		Log: log,
	})
}

// collectorExtraArgs returns the otelcol feature-gate flags for profile.
// Collector v0.94 (legacy) has no transform.flatten.logs gate.
func collectorExtraArgs(profile plugins.Profile) []string {
	if profile.Legacy {
		return nil
	}
	return []string{"--feature-gates=transform.flatten.logs"}
}
