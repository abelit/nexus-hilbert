package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/logger"
	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
	"github.com/abelit/nexus-hilbert/internal/pkg/resultanalysis"
)

// version is overwritten at build time via -ldflags.
var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == resultanalysis.WorkerArg {
		if err := resultanalysis.Worker(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			if errors.Is(err, resultanalysis.ErrOutputLimit) {
				os.Exit(resultanalysis.OutputLimitExitCode)
			}
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() (runErr error) {
	fmt.Fprintf(os.Stderr, "nexus-hilbert %s starting\n", version)

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load: %v\n", err)
		return err
	}

	log := logger.WithService(logger.New(slog.LevelInfo), "nexus-hilbert")
	log.Info("configuration loaded",
		slog.String("http_addr", cfg.HTTPAddr),
		slog.String("metrics_addr", cfg.MetricsAddr),
		slog.String("frontier_addr", cfg.FrontierClient.Addr),
		slog.String("frontier_service_name", cfg.FrontierClient.ServiceName),
		slog.String("db_dialect", cfg.DB.Dialect),
		slog.String("version", version),
	)

	// Parent context cancelled on SIGINT/SIGTERM.
	rootCtx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	var cleanup startupCleanup
	defer func() {
		// Preserve fatal exits: shutdown hooks previously ran only on normal return.
		if runErr == nil {
			defer cancel()
			cleanup.run()
		}
	}()

	tracing := bootstrapTracing(rootCtx, log, &cleanup)
	storage, err := bootstrapStorage(rootCtx, cfg, log)
	if err != nil {
		return err
	}
	settings := bootstrapSettings(rootCtx, cfg, log, storage)
	iam, err := bootstrapIAM(rootCtx, cfg, log, storage, loginPolicyFromSettings(settings.settingSvc))
	if err != nil {
		return err
	}

	// Prometheus registry shared by all BCs.
	reg := prom.NewRegistry()
	// Self-observability collectors (alert evaluator latency, prom remote_write
	// outcome). Registered once here so package-globals in internal/pkg/prom
	// are non-nil before any evaluator tick or promwrite Push runs.
	prom.RegisterManagerMetrics(reg, log.With(slog.String("comp", "prom-manager-metrics")))
	notifyRouter := notify.NewFromConfig(cfg.Notification, log.With(slog.String("comp", "notify")))

	models := bootstrapModels(rootCtx, cfg, log, reg, settings)
	// Read-only CMDB tools must be registered before bootstrapRuntime and the
	// inventory bridge call BuildBaseTools. An unconfigured URL leaves the
	// tools out of the bag. See ADR-037.
	cmdbClient := newCMDBClient(cfg, iam.signer, log)
	devices := bootstrapDevices(rootCtx, cfg, log, storage, iam, settings, cmdbClient)
	alerts := bootstrapAlerts(rootCtx, cfg, log, storage, cmdbClient, devices.deviceUC, devices.topologyUC)
	telemetry, err := bootstrapTelemetry(rootCtx, cfg, log, storage, settings, models, devices, alerts)
	if err != nil {
		return err
	}
	if alerts != nil && alerts.caseUC != nil && telemetry != nil && telemetry.promQueryClient != nil {
		alerts.caseUC.SetRecoveryQueryRunner(promRecoveryQueryRunner{client: telemetry.promQueryClient})
	}
	tunnel, err := bootstrapTunnel(rootCtx, cfg, log, &cleanup, storage, iam, devices, alerts, telemetry, settings)
	if err != nil {
		return err
	}
	aiops := bootstrapAIOps(cfg, log, notifyRouter, storage, settings, models, devices, alerts, telemetry, tunnel)
	aiops.toolsReg.SetCMDB(cmdbClient)
	federation := bootstrapFederation(log, storage, iam, cmdbClient)
	alertBinding := bootstrapAlertBinding(log, storage, cfg, telemetry.promQueryClient, federation.uc)
	ciobs := bootstrapCIObs(log, storage, cmdbClient, telemetry.promQueryClient, settings)
	knowledge := bootstrapKnowledge(rootCtx, cfg, log, storage, settings, telemetry, aiops)
	runtime := bootstrapRuntime(rootCtx, cfg, log, reg, tracing, models, devices, telemetry, tunnel, aiops, settings)
	if cfg.Alert.CaseAIEnabled && alerts != nil && alerts.caseUC != nil && runtime.aiopsRuntime != nil {
		alerts.caseUC.SetAIWorker(runtime.aiopsRuntime, cfg.Alert.InvestigationMaxConcurrent, 0)
		alerts.caseUC.SetAIDailyLimit(cfg.Alert.CaseAIDailyLimit)
	}
	// The form-assist endpoint reads the authoritative model schema through
	// the same caller-authenticated client. Nil leaves the endpoint 503.
	runtime.aiopsHandler.SetCMDBFormAssist(cmdbClient)
	automation := bootstrapAutomation(rootCtx, cfg, log, reg, notifyRouter, &cleanup, storage, settings, models, alerts, telemetry, aiops, runtime)
	system := bootstrapSystem(cfg, storage, iam, settings, models, telemetry, aiops, knowledge, automation, alerts, federation)
	extensions := bootstrapExtensions(rootCtx, cfg, log, reg, notifyRouter, storage, settings, devices, alerts, tunnel, aiops, runtime, automation, iam)
	imbridge := bootstrapIMBridge(rootCtx, cfg, log, storage, models, devices, alerts, telemetry, aiops, runtime, extensions, reg)
	external, err := bootstrapExternalMCP(cfg, log, reg, iam.signer, storage, settings, devices, tunnel, aiops, extensions)
	if err != nil {
		return err
	}
	http, err := buildHTTPServers(cfg, log, reg, iam, settings, devices, telemetry, tunnel, aiops, runtime, imbridge, automation, system, extensions, external, federation, alertBinding, ciobs)
	if err != nil {
		return err
	}
	return runWorkers(rootCtx, cfg, log, notifyRouter, storage, settings, devices, alerts, telemetry, aiops, runtime, automation, http, external)
}

// startupCleanup preserves the original reverse shutdown order.
type startupCleanup []func()

func (c *startupCleanup) add(fn func()) { *c = append(*c, fn) }

func (c *startupCleanup) run() {
	// Defer every hook so a panicking hook does not skip earlier acquisitions.
	for _, fn := range *c {
		defer fn()
	}
}
