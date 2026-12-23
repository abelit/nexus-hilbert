// Command nexus-hilbert-infra-connector is the standalone RFC-012 connector.
// It periodically reads manager infrastructure snapshots over HTTP and submits
// deterministic projection batches to the CMDB projection API. It owns no
// database and imports no business domain implementation.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	"github.com/abelit/nexus-hilbert/internal/pkg/httpserver"
	"github.com/abelit/nexus-hilbert/internal/pkg/infraconnector"
	"github.com/abelit/nexus-hilbert/internal/pkg/logger"
)

// version is overwritten at build time via -ldflags.
var version = "dev"

const serviceName = "nexus-hilbert-infra-connector"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// run executes the connector and returns the process exit code. It is split
// from main so tests can drive --once and configuration errors directly.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	once := false
	for _, arg := range args {
		switch arg {
		case "--once":
			once = true
		case "--version", "-v":
			fmt.Fprintf(stdout, "%s %s\n", serviceName, version)
			return 0
		default:
			fmt.Fprintf(stderr, "unknown argument: %s\n", arg)
			return 2
		}
	}

	cfg, err := infraconnector.LoadConfig(getenv)
	if err != nil {
		fmt.Fprintf(stderr, "invalid configuration: %v\n", err)
		return 1
	}

	log := logger.WithService(logger.New(slog.LevelInfo), serviceName)
	client := infraconnector.NewClient(cfg)
	syncer := infraconnector.NewSyncer(cfg, client, log)

	if once {
		// One-shot mode skips the health listener; the exit code reports the
		// sync outcome.
		summary, err := syncer.SyncOnce(ctx)
		if err != nil {
			log.Error("infra sync failed", slog.Any("err", err), slog.Any("summary", summary))
			return 1
		}
		log.Info("infra sync completed", slog.Any("summary", summary), slog.Bool("dry_run", cfg.DryRun))
		return 0
	}

	g, gctx := errgroup.WithContext(ctx)
	health := httpserver.New(cfg.HTTPAddr, newHealthHandler(), log)
	g.Go(func() error { return health.Start(gctx) })
	g.Go(func() error { return syncer.Run(gctx) })
	if err := g.Wait(); err != nil {
		log.Error("infra connector stopped", slog.Any("err", err))
		return 1
	}
	return 0
}

// newHealthHandler serves liveness and readiness for the daemon process.
// Readiness reflects process liveness and validated configuration; sync
// failures are logged and retried on the next interval.
func newHealthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ready")
	})
	return mux
}
