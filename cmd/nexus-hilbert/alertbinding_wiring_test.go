package main

import (
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	alertbindingdata "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
)

func TestAlertBindingWiringRegistersRoutes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := alertbindingdata.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mod := bootstrapAlertBinding(slog.New(slog.NewTextHandler(io.Discard, nil)), &storageModule{db: db})
	if mod == nil || mod.handler == nil {
		t.Fatal("bootstrapAlertBinding returned no handler")
	}

	router := chi.NewRouter()
	mod.handler.Register(router)
	found := map[string]bool{}
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		found[method+" "+route] = true
		return nil
	}); err != nil {
		t.Fatalf("walk: %v", err)
	}
	for _, want := range []string{
		"GET /v1/alert-bindings",
		"POST /v1/alert-bindings",
		"POST /v1/alert-bindings/preview",
		"GET /v1/alert-bindings/capabilities",
		"GET /v1/alert-bindings/sync",
		"GET /v1/alert-bindings/{key}",
		"PUT /v1/alert-bindings/{key}",
		"DELETE /v1/alert-bindings/{key}",
		"POST /v1/alert-bindings/{key}/publish",
		"GET /v1/alert-bindings/{key}/versions",
		"GET /v1/alert-bindings/{key}/versions/{version}",
		"POST /v1/alert-bindings/{key}/rollback",
	} {
		if !found[want] {
			t.Fatalf("route %q missing; got %v", want, found)
		}
	}
}
