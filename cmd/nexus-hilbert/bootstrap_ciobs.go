package main

import (
	"context"
	"errors"
	"log/slog"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	ciobsbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/ciobs"
	managerbizgrafana "github.com/abelit/nexus-hilbert/internal/manager/biz/grafana"
	ciobsdata "github.com/abelit/nexus-hilbert/internal/manager/data/ciobs/store"
	ciobsserver "github.com/abelit/nexus-hilbert/internal/manager/server/ciobs"
	ciobsservice "github.com/abelit/nexus-hilbert/internal/manager/service/ciobs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

type ciobsModule struct {
	handler *ciobsserver.Handler
}

// ciobsGlobalProbe checks the platform's INTERNAL Grafana/Prometheus. The
// external connections are probed inside the ciobs use case.
type ciobsGlobalProbe struct {
	grafana *managerbizgrafana.Service
	prom    *promquery.Client
}

func (p ciobsGlobalProbe) ProbeGrafana(ctx context.Context) error {
	if p.grafana == nil {
		return errors.New("grafana is not configured")
	}
	return p.grafana.Test(ctx)
}

func (p ciobsGlobalProbe) ProbeProm(ctx context.Context) error {
	if p.prom == nil {
		return errors.New("prometheus is not configured")
	}
	_, err := p.prom.Alerts(ctx)
	return err
}

// bootstrapCIObs wires CI monitoring links and their connection management.
// It reuses the global Grafana root (resolved in the SPA) and the shared Prom
// query client for the internal connection; external connections carry their
// own encrypted credentials.
func bootstrapCIObs(log *slog.Logger, storage *storageModule, cmdbClient *cmdbclient.Client, prom *promquery.Client, settings *settingsModule) *ciobsModule {
	logger := log.With(slog.String("comp", "ciobs"))
	repo := ciobsdata.NewRepo(storage.db)
	uc := ciobsbiz.NewUsecase(repo, cmdbFederationReader{client: cmdbClient}, prom, logger)
	uc.SetCrypto(secretboxCrypto{})
	uc.SetGlobalProbe(ciobsGlobalProbe{grafana: settings.grafanaSvc, prom: prom})
	uc.SetGlobalDashboardReader(settings.grafanaSvc)
	uc.SetPlatformToggles(settings.settingSvc)
	return &ciobsModule{
		handler: ciobsserver.NewHandler(ciobsservice.New(uc), logger),
	}
}
