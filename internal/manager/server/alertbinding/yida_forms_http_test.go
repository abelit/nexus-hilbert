package alertbinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	server "github.com/abelit/nexus-hilbert/internal/manager/server/alertbinding"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeYidaFormsProvider struct {
	raw   json.RawMessage
	err   error
	gotID string
}

func (f *fakeYidaFormsProvider) FormFields(_ context.Context, formUUID string) (json.RawMessage, error) {
	f.gotID = formUUID
	return f.raw, f.err
}

func TestFormFieldsRouteProxiesProvider(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc := biz.NewUsecase(store.NewRepo(db), nil, log)
	provider := &fakeYidaFormsProvider{raw: json.RawMessage(`{"form_uuid":"FORM-X","fields":[{"field":"textField_a","label":"标题","type":"text"}]}`)}
	uc.SetYidaFormFieldsProvider(provider)
	handler := server.NewHandler(svc.New(uc), log)
	router := chi.NewRouter()
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := tenantctx.With(r.Context(), tenantctx.Tenant{UserID: 1, Role: "admin", IsSuperuser: true})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	})
	handler.Register(router)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/alert-bindings/forms/FORM-X/fields", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if provider.gotID != "FORM-X" {
		t.Fatalf("form uuid = %q", provider.gotID)
	}
	if rec.Body.String() == "" {
		t.Fatal("empty body")
	}

	provider.err = biz.ErrYidaFormsNotConfigured
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/alert-bindings/forms/FORM-X/fields", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("not configured status = %d", rec.Code)
	}
	provider.err = errors.New("other")
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/alert-bindings/forms/FORM-X/fields", nil)
	router.ServeHTTP(rec, req)
	_ = rec
}
