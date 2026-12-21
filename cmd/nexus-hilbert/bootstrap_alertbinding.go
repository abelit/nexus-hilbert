package main

import (
	"log/slog"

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

func bootstrapAlertBinding(log *slog.Logger, storage *storageModule) *alertbindingModule {
	logger := log.With(slog.String("comp", "alert-binding"))
	repo := alertbindingdata.NewRepo(storage.db)
	resolver := alertbindingbiz.NewMorseConnectionResolver(federationdata.NewRepo(storage.db), secretboxCrypto{})
	forwarder := alertbindingbiz.NewHTTPForwarder(resolver, nil)
	uc := alertbindingbiz.NewUsecase(repo, forwarder, logger)
	return &alertbindingModule{
		handler: alertbindingserver.NewHandler(alertbindingservice.New(uc), logger),
	}
}
