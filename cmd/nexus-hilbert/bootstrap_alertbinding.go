package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"

	alertbindingbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	ciobsbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/ciobs"
	federationbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/federation"
	alertbindingdata "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	ciobsdata "github.com/abelit/nexus-hilbert/internal/manager/data/ciobs/store"
	federationdata "github.com/abelit/nexus-hilbert/internal/manager/data/federation/store"
	ciobsmodel "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
	federationmodel "github.com/abelit/nexus-hilbert/internal/manager/model/federation"
	alertbindingserver "github.com/abelit/nexus-hilbert/internal/manager/server/alertbinding"
	alertbindingservice "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
)

// alertbindingModule wires the Alertmanager -> Yida form binding admin API.
// Binding rows live in their own tables; preview/capabilities are proxied to
// the default enabled external_alert federation connection (nexus-morse).
type alertbindingModule struct {
	handler *alertbindingserver.Handler
}

type sampleSourceProvider struct {
	prom         *promquery.Client
	ciobs        *ciobsbiz.Usecase
	alertmanager *alertbindingbiz.AlertmanagerClient
	federation   *federationbiz.Usecase
	connections  alertbindingbiz.ConnectionSource
}

func (p *sampleSourceProvider) ListSampleSources(ctx context.Context) ([]alertbindingbiz.SampleSource, error) {
	out := make([]alertbindingbiz.SampleSource, 0, 3)
	if p.prom != nil {
		out = append(out, alertbindingbiz.SampleSource{
			Kind: alertbindingbiz.SampleSourcePrometheus,
			ID:   "prometheus",
			Name: "平台 Prometheus",
		})
	}
	if p.ciobs != nil {
		conns, err := p.ciobs.ListConnections(ctx, ciobsmodel.ProviderPrometheus)
		if err != nil {
			return nil, err
		}
		for _, conn := range conns {
			if conn.ID == 0 || !conn.Enabled {
				continue
			}
			name := strings.TrimSpace(conn.Name)
			if name == "" {
				name = fmt.Sprintf("Prometheus #%d", conn.ID)
			}
			out = append(out, alertbindingbiz.SampleSource{
				Kind:         alertbindingbiz.SampleSourcePrometheus,
				ID:           fmt.Sprintf("prometheus:%d", conn.ID),
				Name:         name,
				ConnectionID: conn.ID,
			})
		}
	}
	if p.alertmanager != nil && p.alertmanager.Configured() {
		out = append(out, alertbindingbiz.SampleSource{
			Kind: alertbindingbiz.SampleSourceAlertmanager,
			ID:   "alertmanager",
			Name: "Alertmanager",
		})
	}
	if p.federation != nil && p.connections != nil {
		conns, err := p.connections.ListConnections(ctx, federationmodel.KindExternalAlert)
		if err != nil {
			return nil, err
		}
		for i := range conns {
			if conns[i].Enabled {
				out = append(out, alertbindingbiz.SampleSource{
					Kind: alertbindingbiz.SampleSourceLatestAlert,
					ID:   "latest_alert",
					Name: "最新告警",
				})
				break
			}
		}
	}
	return out, nil
}

func (p *sampleSourceProvider) PrometheusAlerts(ctx context.Context, connectionID uint64) ([]promquery.Alert, error) {
	if p.ciobs == nil {
		return nil, alertbindingbiz.ErrSampleSourceNotConfigured
	}
	alerts, err := p.ciobs.PrometheusAlerts(ctx, connectionID)
	if err != nil {
		return nil, mapSampleSourceProviderError(err)
	}
	return alerts, nil
}

func (p *sampleSourceProvider) AlertmanagerAlerts(ctx context.Context) ([]alertbindingbiz.AlertmanagerAlert, error) {
	if p.alertmanager == nil || !p.alertmanager.Configured() {
		return nil, alertbindingbiz.ErrSampleSourceNotConfigured
	}
	alerts, err := p.alertmanager.Alerts(ctx)
	if err != nil {
		return nil, mapSampleSourceProviderError(err)
	}
	return alerts, nil
}

func (p *sampleSourceProvider) LatestAlerts(ctx context.Context) (*alertbindingbiz.LatestAlertsResult, error) {
	if p.federation == nil {
		return nil, alertbindingbiz.ErrSampleSourceNotConfigured
	}
	result, err := p.federation.ListItems(ctx, federationmodel.KindExternalAlert, federationbiz.ListRequest{
		Page:     1,
		PageSize: 50,
	})
	if err != nil {
		return nil, mapSampleSourceProviderError(err)
	}
	if result == nil || !result.Configured {
		return nil, alertbindingbiz.ErrSampleSourceNotConfigured
	}
	return &alertbindingbiz.LatestAlertsResult{Items: result.Items, Total: result.Total}, nil
}

func mapSampleSourceProviderError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, alertbindingbiz.ErrSampleSourceNotConfigured) ||
		errors.Is(err, alertbindingbiz.ErrSampleSourceUpstream) ||
		errors.Is(err, alertbindingbiz.ErrSampleSourceTimeout) ||
		errors.Is(err, errs.ErrConflict) ||
		errors.Is(err, errs.ErrInvalid) ||
		errors.Is(err, errs.ErrNotFound) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %v", alertbindingbiz.ErrSampleSourceTimeout, err)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%w: %v", alertbindingbiz.ErrSampleSourceTimeout, err)
	}
	return fmt.Errorf("%w: %v", alertbindingbiz.ErrSampleSourceUpstream, err)
}

func bootstrapAlertBinding(log *slog.Logger, storage *storageModule, cfg *config.Config, prom *promquery.Client, federation *federationbiz.Usecase) *alertbindingModule {
	logger := log.With(slog.String("comp", "alert-binding"))
	repo := alertbindingdata.NewRepo(storage.db)
	federationRepo := federationdata.NewRepo(storage.db)
	resolver := alertbindingbiz.NewMorseConnectionResolver(federationRepo, secretboxCrypto{})
	forwarder := alertbindingbiz.NewHTTPForwarder(resolver, nil)
	uc := alertbindingbiz.NewUsecase(repo, forwarder, logger)
	if cfg != nil {
		uc.SetYidaFormFieldsProvider(alertbindingbiz.NewYidaFormsClient(cfg.YidaForms.BaseURL, cfg.YidaForms.Token, nil))
	}

	var alertmanagerClient *alertbindingbiz.AlertmanagerClient
	if cfg != nil && strings.TrimSpace(cfg.Alertmanager.URL) != "" {
		client, err := alertbindingbiz.NewAlertmanagerClient(
			cfg.Alertmanager.URL,
			cfg.Alertmanager.BearerToken,
			cfg.Alertmanager.BasicUser,
			cfg.Alertmanager.BasicPassword,
			cfg.Alertmanager.TLSInsecure,
			cfg.Alertmanager.TLSCAPath,
			nil,
		)
		if err != nil {
			logger.Warn("alertmanager sample source disabled", slog.Any("err", err))
		} else {
			alertmanagerClient = client
		}
	}

	var ciobsUC *ciobsbiz.Usecase
	if storage != nil && storage.db != nil {
		ciobsRepo := ciobsdata.NewRepo(storage.db)
		ciobsUC = ciobsbiz.NewUsecase(ciobsRepo, nil, prom, logger)
		ciobsUC.SetCrypto(secretboxCrypto{})
	}
	uc.SetSampleAlertProvider(&sampleSourceProvider{
		prom:         prom,
		ciobs:        ciobsUC,
		alertmanager: alertmanagerClient,
		federation:   federation,
		connections:  federationRepo,
	})

	return &alertbindingModule{
		handler: alertbindingserver.NewHandler(alertbindingservice.New(uc), logger),
	}
}
