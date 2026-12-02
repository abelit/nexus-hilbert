// Command nexus-hilbert-edge is the edge-side binary. It opens a tunnel to cloud,
// pushes host metrics, and serves tool RPC handlers (get_host_load / ...).
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/errgroup"

	"github.com/abelit/nexus-hilbert/internal/pkg/autoapm"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/httpserver"
	"github.com/abelit/nexus-hilbert/internal/pkg/logger"
	"github.com/abelit/nexus-hilbert/internal/pkg/pathcompat"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
	"github.com/abelit/nexus-hilbert/internal/pkg/tunnel"

	edgebiz "github.com/abelit/nexus-hilbert/internal/edgeagent/biz"
	edgeconfig "github.com/abelit/nexus-hilbert/internal/edgeagent/config"
	edgefm "github.com/abelit/nexus-hilbert/internal/edgeagent/filemanager"
	edgefile "github.com/abelit/nexus-hilbert/internal/edgeagent/filetransfer"
	edgek8s "github.com/abelit/nexus-hilbert/internal/edgeagent/k8s"
	edgeoperator "github.com/abelit/nexus-hilbert/internal/edgeagent/operator"
	edgesvc "github.com/abelit/nexus-hilbert/internal/edgeagent/service"
	edgestreamrouter "github.com/abelit/nexus-hilbert/internal/edgeagent/streamrouter"
	"github.com/abelit/nexus-hilbert/internal/edgeagent/supervisorhealth"
	edgewebshell "github.com/abelit/nexus-hilbert/internal/edgeagent/webshell"

	// Builtin skill init() blocks register Executors with the shared
	// internal/skill registry. The edge-side dispatcher
	// (internal/edgeagent/skill) routes execute_skill RPCs by key —
	// without this import the registry is empty and every skill call
	// returns "unknown skill".
	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	_ "github.com/abelit/nexus-hilbert/internal/skill/builtin"
)

// version is overwritten at build time via -ldflags.
var version = "dev"

// edgeMetricsAddr is the local debug /metrics port for edge. Kept separate
// from cloud metrics (:9100) so both can run on the same dev host.
const edgeMetricsAddr = ":9101"

// Keep the Edge's own runtime profiles local and off the conventional :6060
// application port so the default target cannot silently profile another app.
const edgePprofAddr = "127.0.0.1:16060"

// windowsHostToolsEnabled gates the Linux-tool-backed host handlers
// (interactive operator exec and WebSSH) on Windows. The Windows Edge ships
// the host_files + restart_service subset; the operator/WebSSH stack needs
// bash/PTY parity that has not been validated. Flip this const (or wire it
// to a Modern-variant capability probe) to enable them in one place once
// that parity lands.
const windowsHostToolsEnabled = false

// supportsWindowsHostTools reports whether the current platform may expose
// the operator/WebSSH host handlers. Non-Windows builds keep them
// unconditionally.
func supportsWindowsHostTools() bool {
	return runtime.GOOS != "windows" || windowsHostToolsEnabled
}

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	if handled, err := runK8sHostCommand(context.Background(), os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "kubernetes host runtime: %v\n", err)
			return err
		}
		return nil
	}
	if handled, err := runK8sUpgradeCommand(context.Background(), os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "kubernetes upgrade preparation: %v\n", err)
			return err
		}
		return nil
	}
	if handled, err := runEnrollmentCommand(context.Background(), os.Args[1:]); handled {
		if err != nil {
			fmt.Fprintf(os.Stderr, "edge enrollment: %v\n", err)
			return err
		}
		return nil
	}

	// Print-and-exit flags before anything that can fail (config load,
	// env access). install.sh and operators rely on `nexus-hilbert-edge --version`
	// printing the build tag without starting the agent.
	for _, a := range os.Args[1:] {
		switch a {
		case "--version", "-v":
			fmt.Fprintf(os.Stdout, "nexus-hilbert-edge %s\n", version)
			return nil
		case "--help", "-h":
			fmt.Fprintf(os.Stdout, "nexus-hilbert-edge %s\n", version)
			fmt.Fprintln(os.Stdout, "Run as a systemd service. See /etc/nexus-hilbert/nexus-hilbert-edge.env for config.")
			return nil
		}
	}

	fmt.Fprintf(os.Stderr, "nexus-hilbert-edge %s starting\n", version)

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load: %v\n", err)
		return err
	}

	// 配置迁移必须在注册和健康标记之前完成；首次自举退出交还 systemd。
	if restart, err := prepareSystemdUpgrade(context.Background(), envcompat.Get("EDGE_UPGRADE_STAGE_DIR"), version); err != nil {
		return err
	} else if restart {
		fmt.Fprintln(os.Stderr, "systemd configuration bootstrap requested; restarting before registration")
		return nil
	}

	log := logger.WithService(logger.New(slog.LevelInfo), "nexus-hilbert-edge")
	log.Info("configuration loaded",
		slog.String("cloud_addr", cfg.Edge.CloudAddr),
		slog.String("collector_mode", cfg.Edge.CollectorMode),
		slog.String("version", version),
	)

	// Load the DPAPI-encrypted broker token. Prefer secrets.enc; fall
	// back to the env var when the file is missing or fails to decrypt.
	secretsPath := cfg.Edge.SecretsFile
	if secretsPath == "" {
		secretsPath = defaultSecretsFile()
	}
	if secretsPath != "" {
		if token, err := edgeconfig.LoadSecrets(secretsPath); err == nil {
			cfg.Edge.SecretKey = token
			log.Info("loaded broker token from secrets.enc",
				slog.String("path", secretsPath))
		} else {
			// A missing file is the normal pre-install state (the env
			// var is used); a decrypt failure is not.
			log.Warn("secrets.enc load failed, using env var fallback",
				slog.String("path", secretsPath),
				slog.String("err", err.Error()))
		}
	}

	rootCtx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if handled, err := runK8sDataPlaneMode(rootCtx, strings.TrimSpace(envcompat.Get("EDGE_MODE")), log); handled {
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Error("kubernetes data plane stopped with error", slog.Any("err", err))
			return err
		}
		log.Info("kubernetes data plane shutdown complete")
		return nil
	}

	k8sInfo, enrollmentPending, err := edgek8s.EnsureEnrollment(rootCtx, cfg, version, log)
	if err != nil {
		log.Error("kubernetes enrollment failed", slog.Any("err", err))
		return err
	}

	reg := prom.NewRegistry()

	// Tunnel client.
	client := tunnel.NewClient(tunnel.ClientConfig{
		CloudAddr:     cfg.Edge.CloudAddr,
		AccessKey:     cfg.Edge.AccessKey,
		SecretKey:     cfg.Edge.SecretKey,
		TLSCAFile:     cfg.Edge.TLSCAFile,
		TLSServerName: cfg.Edge.TLSServerName,
		TLSRequired:   cfg.Edge.TLSRequired,
		Log:           log,
	})

	eg, egCtx := errgroup.WithContext(rootCtx)
	if enrollmentPending {
		recoveryCfg := *cfg
		eg.Go(func() error { return edgek8s.RetryNodeEnrollment(egCtx, recoveryCfg, version, log) })
	}
	if edgek8s.IsController(k8sInfo) && strings.TrimSpace(envcompat.Get("K8S_TELEMETRY_SECRET")) != "" {
		eg.Go(func() error { return edgek8s.RunTelemetryConfigSync(egCtx, cfg, k8sInfo, log) })
	}

	// Heartbeat writer (Windows only, no-op stub on Linux) so
	// supervisor.exe can monitor this worker process via the
	// health.json IPC.
	eg.Go(func() error { return supervisorhealth.RunWriter(egCtx, log) })

	// Build the collector based on configured mode.
	collector, scraperRunner, err := buildCollector(egCtx, cfg, log, eg)
	if err != nil {
		log.Error("collector init failed", slog.Any("err", err))
		return err
	}
	_ = scraperRunner // scraper goroutine already wired into eg below

	edgesvc.RegisterWithCollector(client, collector, log)

	// Platform-specific capabilities (host_files / restart_service on both
	// platforms; bash on Linux — see capabilities_{linux,windows}.go). All
	// Register calls are soft-fail: the edge boots and the operator sees a
	// warning in the log when a capability is disabled. Kubernetes
	// controllers skip host handlers; node-mode agents and standalone hosts
	// keep them.
	if k8sInfo == nil || edgek8s.IsNode(k8sInfo) {
		registerEdgeCapabilities(client, log)

		// Interactive operator exec is Linux-only (PTY). The stream forwarder
		// itself is platform-neutral: on Windows it carries VNC/RDP to the
		// loopback ports allowed by internal/edgeagent/webshell.
		streamHandlers := map[string]edgestreamrouter.Handler{}
		if supportsWindowsHostTools() {
			operatorLog := log.With(slog.String("comp", "operator"))
			edgeoperator.Register(client, operatorLog)
			streamHandlers[tunnel.StreamKindOperatorExec] = func(stream tunnel.StreamConn) {
				edgeoperator.HandleStream(stream, operatorLog)
			}
		} else {
			log.Info("operator exec disabled: PTY-backed host tools unavailable on this platform")
		}
		webshellLog := log.With(slog.String("comp", "webshell"))
		fileLog := log.With(slog.String("comp", "filetransfer"))
		fmLog := log.With(slog.String("comp", "filemanager"))
		// Unknown stream kinds share one fallback. Peek the first control line
		// to route file-channel streams before the webshell forwarder consumes
		// the stream; the line is replayed to the selected handler.
		edgestreamrouter.Register(client, streamHandlers, func(stream tunnel.StreamConn) {
			dispatchStream(stream, webshellLog, fileLog, fmLog)
		}, log.With(slog.String("comp", "streamrouter")))
	} else {
		log.Info("kubernetes controller: host handlers disabled",
			slog.String("role", k8sInfo.Role),
			slog.Uint64("cluster_id", k8sInfo.ClusterID),
		)
	}

	// UpgradeStageDir defaults to the platform-specific staging
	// directory (see paths_{linux,windows}.go). Empty disables
	// agent_upgrade entirely (dev / non-systemd); set OVERRIDE via env
	// to relocate for tests.
	stageDir := envcompat.Get("EDGE_UPGRADE_STAGE_DIR")
	if stageDir == "" {
		stageDir = defaultStageDir()
	}
	log.Info("upgrade stage dir resolved", slog.String("path", stageDir))
	packetCaptureDir := envcompat.Get("PACKET_CAPTURE_DIR")
	if packetCaptureDir == "" {
		packetCaptureDir, _ = pathcompat.ResolveDir("/var/lib/nexus-hilbert-edge/pcap", "/var/lib/ongrid-edge/pcap")
	}
	agent := edgebiz.NewAgent(client, collector, edgebiz.Config{
		MetricsInterval:          cfg.Edge.CollectorInterval,
		NetworkDiscoveryEnabled:  edgeconfig.EnvBool("ONGRID_NETWORK_DISCOVERY_ENABLED", true),
		NetworkDiscoveryInterval: edgeconfig.EnvDuration("ONGRID_NETWORK_DISCOVERY_INTERVAL", time.Minute),
		AgentVersion:             version,
		Kubernetes:               k8sInfo,
		UpgradeStageDir:          stageDir,
		PacketCaptureDir:         packetCaptureDir,
	}, log)

	if edgek8s.IsController(k8sInfo) {
		inventoryInterval := edgeconfig.EnvDuration("ONGRID_K8S_INVENTORY_INTERVAL", 10*time.Minute)
		inventoryWatch := edgeconfig.EnvBool("ONGRID_K8S_INVENTORY_WATCH", true)
		pusher, err := edgek8s.NewInventoryPusher(
			client,
			*k8sInfo,
			agent.EdgeID,
			inventoryInterval,
			inventoryWatch,
			log.With(slog.String("comp", "k8s-inventory")),
		)
		if err != nil {
			log.Warn("k8s inventory disabled", slog.Any("err", err))
		} else {
			pusher.RegisterHandlers()
			eg.Go(func() error { return pusher.Run(egCtx) })
		}
		metricsEndpoint := strings.TrimSpace(envcompat.Get("K8S_METRICS_ENDPOINT"))
		gatewayMetricsEndpoint := strings.TrimSpace(envcompat.Get("K8S_GATEWAY_METRICS_ENDPOINT"))
		telemetryGatewayMetricsEnabled := edgeconfig.EnvBool("ONGRID_K8S_TELEMETRY_GATEWAY_ENABLED", false)
		if gatewayMetricsEndpoint == "" && telemetryGatewayMetricsEnabled {
			gatewayMetricsEndpoint = "http://127.0.0.1:9464/metrics"
		}
		appMetricsDiscovery := edgeconfig.EnvBool("ONGRID_K8S_APP_METRICS_DISCOVERY", false)
		if metricsEndpoint != "" || gatewayMetricsEndpoint != "" || appMetricsDiscovery {
			metricsPusher, err := edgek8s.NewMetricsPusher(
				client,
				*k8sInfo,
				agent.EdgeID,
				edgek8s.MetricsConfig{
					Endpoint:         metricsEndpoint,
					GatewayEndpoint:  gatewayMetricsEndpoint,
					Interval:         edgeconfig.EnvDuration("ONGRID_K8S_METRICS_INTERVAL", 30*time.Second),
					Timeout:          edgeconfig.EnvDuration("ONGRID_K8S_METRICS_TIMEOUT", 15*time.Second),
					PushTimeout:      edgeconfig.EnvDuration("ONGRID_K8S_METRICS_PUSH_TIMEOUT", 30*time.Second),
					SampleLimit:      edgeconfig.EnvInt("ONGRID_K8S_METRICS_SAMPLE_LIMIT", 250000),
					BatchSampleLimit: edgeconfig.EnvInt("ONGRID_K8S_METRICS_BATCH_SAMPLE_LIMIT", 10000),
					BatchByteLimit:   edgeconfig.EnvInt("ONGRID_K8S_METRICS_BATCH_BYTE_LIMIT", 4<<20),
					DiscoverApps:     appMetricsDiscovery,
					AppMetricsScope: func(ctx context.Context) (autoapm.MetricsScope, error) {
						return edgek8s.LoadAppMetricsScope(ctx, k8sInfo)
					},
				},
				log.With(slog.String("comp", "k8s-metrics")),
				edgek8s.WithMetricsRegisterer(reg),
			)
			if err != nil {
				log.Warn("k8s metrics disabled", slog.Any("err", err))
			} else {
				eg.Go(func() error { return metricsPusher.Run(egCtx) })
			}
		}
	}

	// Local /metrics listener for debugging.
	metricsMux := chi.NewRouter()
	metricsMux.Handle("/metrics", prom.Handler(reg))
	metricsMux.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	eg.Go(func() error {
		metricsLog := log.With(slog.String("listener", "metrics"))
		if edgek8s.IsController(k8sInfo) {
			// Legacy controllers retain their fixed diagnostics listener.
			return httpserver.New(edgeMetricsAddr, metricsMux, metricsLog).Start(egCtx)
		}
		return runEdgeMetrics(egCtx, metricsMux, metricsLog)
	})
	pprofServer := httpserver.New(edgePprofAddr, http.DefaultServeMux, log.With(slog.String("listener", "pprof")))
	eg.Go(func() error {
		if err := pprofServer.Start(egCtx); err != nil {
			log.Warn("pprof server disabled", slog.Any("err", err))
		}
		return nil
	})
	// When agent.Run returns (clean ctx cancel OR upgrade
	// swap), cancel rootCtx so every other goroutine — plugin
	// supervisor, scraper, metrics http server — unwinds and the
	// process exits. Without this, returning nil from agent.Run
	// leaves siblings on tickers and eg.Wait() blocks forever;
	// systemd never gets the EXIT it needs to swap the staged bundle.
	eg.Go(func() error {
		defer cancel()
		return agent.Run(egCtx)
	})

	startPlugins(egCtx, cfg, log, client, agent, k8sInfo, eg)

	err = eg.Wait()

	if err != nil && !errors.Is(err, context.Canceled) {
		log.Error("shutdown with error", slog.Any("err", err))
		return err
	}
	log.Info("nexus-hilbert-edge shutdown complete")
	return nil
}

// dispatchStream peeks the first control line and routes file-channel streams
// before the webshell forwarder consumes the stream. The line is replayed to
// the selected handler, which parses it as its usual preface.
func dispatchStream(stream tunnel.StreamConn, webshellLog, fileLog, fmLog *slog.Logger) {
	br := bufio.NewReaderSize(stream, 8<<10)
	line, err := br.ReadString('\n')
	if err != nil {
		_ = stream.Close()
		return
	}
	replay := &prefacedStream{StreamConn: stream, reader: io.MultiReader(strings.NewReader(line), br)}
	if strings.HasPrefix(line, edgefile.PrefacePrefix) {
		edgefile.HandleStream(replay, fileLog)
		return
	}
	if strings.HasPrefix(line, tunnel.FileManagerPreface) {
		edgefm.HandleStream(replay, fmLog)
		return
	}
	edgewebshell.HandleStream(replay, webshellLog)
}

// prefacedStream replays the control line already consumed by the fallback
// dispatcher before reading from the tunnel stream.
type prefacedStream struct {
	tunnel.StreamConn
	reader io.Reader
}

func (s *prefacedStream) Read(p []byte) (int, error) { return s.reader.Read(p) }
