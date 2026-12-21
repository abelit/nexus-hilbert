package main

import (
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	alertbindingdata "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	"github.com/abelit/nexus-hilbert/internal/pkg/apiscope"
)

func alertBindingRouter(t *testing.T) map[string]bool {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := alertbindingdata.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	mod := bootstrapAlertBinding(slog.New(slog.NewTextHandler(io.Discard, nil)), &storageModule{db: db}, nil, nil, nil)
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
	return found
}

func TestAlertBindingWiringRegistersRoutes(t *testing.T) {
	found := alertBindingRouter(t)
	for _, want := range []string{
		"GET /v1/alert-bindings",
		"POST /v1/alert-bindings",
		"POST /v1/alert-bindings/preview",
		"GET /v1/alert-bindings/capabilities",
		"GET /v1/alert-bindings/sample-sources",
		"POST /v1/alert-bindings/sample-payload",
		"GET /v1/alert-bindings/forms/{form_uuid}/fields",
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

func TestAlertBindingSyncRouteIsMachineCallable(t *testing.T) {
	found := alertBindingRouter(t)
	const syncRoute = "GET /v1/alert-bindings/sync"
	if !found[syncRoute] {
		t.Fatalf("route %q missing; got %v", syncRoute, found)
	}

	op, ok := apiscope.Lookup(apiscope.ServiceManager, http.MethodGet, "/v1/alert-bindings/sync")
	if !ok {
		t.Fatal("catalog missing GET /v1/alert-bindings/sync")
	}
	if op.Module != "alert-bindings" || op.Scope != "alert-bindings:read" {
		t.Fatalf("sync catalog op = %+v, want module alert-bindings scope alert-bindings:read", op)
	}
	if !apiscope.MachineCallable(op) {
		t.Fatal("sync catalog op must be machine-callable")
	}
	if !slices.Contains(apiscope.MachineScopes(), "alert-bindings:read") {
		t.Fatal("MachineScopes missing alert-bindings:read")
	}

	// Only the machine sync route may sit on the machine surface; the admin
	// configuration routes stay console-only and off the catalog.
	ops, err := apiscope.Operations()
	if err != nil {
		t.Fatalf("operations: %v", err)
	}
	for _, candidate := range ops {
		if candidate.Path == "/v1/alert-bindings/sync" {
			continue
		}
		if strings.HasPrefix(candidate.Path, "/v1/alert-bindings") {
			t.Fatalf("unexpected alert-binding catalog op %s %s", candidate.Method, candidate.Path)
		}
	}
}
