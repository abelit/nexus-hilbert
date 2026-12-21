package main

import (
	"log/slog"

	"github.com/abelit/nexus-hilbert/internal/pkg/config"

	alertbindingbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	alertbindingdata "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	federationdata "github.com/abelit/nexus-hilbert/internal/manager/data/federation/store"
	alertbindingserver "github.com/abelit/nexus-hilbert/internal/manager/server/alertbinding"
	alertbindingservice "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
)

// alertbindingModule wires the Alertmanager -> Yida form binding admin API.
// Binding rows live in their own tables; preview/capabilities are proxied to
// the default enabled external_alert federation connection (nexus-morse).
type alertbindingModule struct {
	handler *alertbindingserver.Handler
}

func bootstrapAlertBinding(log *slog.Logger, storage *storageModule, cfg *config.Config) *alertbindingModule {
	logger := log.With(slog.String("comp", "alert-binding"))
	repo := alertbindingdata.NewRepo(storage.db)
	resolver := alertbindingbiz.NewMorseConnectionResolver(federationdata.NewRepo(storage.db), secretboxCrypto{})
	forwarder := alertbindingbiz.NewHTTPForwarder(resolver, nil)
	uc := alertbindingbiz.NewUsecase(repo, forwarder, logger)
	if cfg != nil {
		uc.SetYidaFormFieldsProvider(alertbindingbiz.NewYidaFormsClient(cfg.YidaForms.BaseURL, cfg.YidaForms.Token, nil))
	}
	return &alertbindingModule{
		handler: alertbindingserver.NewHandler(alertbindingservice.New(uc), logger),
	}
}
