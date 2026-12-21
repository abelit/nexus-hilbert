package alertbinding_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	server "github.com/abelit/nexus-hilbert/internal/manager/server/alertbinding"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
)

func syncHTTPDef(app string) string {
	return fmt.Sprintf(`{
  "match": {"receiver": "prod", "labels": [{"path": "labels.severity", "op": "eq", "value": "critical"}]},
  "target": {"app": %q, "form_uuid": "FORM-1"},
  "fields": [{"field": "textField_title", "label": "Title", "type": "text", "path": "annotations.title"}],
  "events": {"fired": {"action": "start_instance"}, "resolved": {"action": "update_instance"}},
  "display": {
    "federation_kind": "external_alert",
    "columns": [{"column_key": "alert_title", "field": "textField_title", "label_zh": "告警标题", "label_en": "Alert title", "render": "text", "position": 10}]
  }
}`, app)
}

func newSyncTestRouter(t *testing.T) (*chi.Mux, *server.Handler, *svc.Service, *store.Repo, *auth.Signer) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo := store.NewRepo(db)
	uc := biz.NewUsecase(repo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	service := svc.New(uc)
	signer := auth.NewSigner("sync-test-secret", time.Minute, time.Hour)
	handler := server.NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	router := chi.NewRouter()
	router.Use(auth.Middleware(signer))
	handler.Register(router)
	return router, handler, service, repo, signer
}

func signSyncToken(t *testing.T, signer *auth.Signer, claims auth.Claims) string {
	t.Helper()
	token, err := signer.SignAccess(claims)
	if err != nil {
		t.Fatalf("sign access: %v", err)
	}
	return token
}

func doSyncRequest(t *testing.T, router http.Handler, token, ifNoneMatch string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/alert-bindings/sync", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func seedSyncData(t *testing.T, service *svc.Service, repo *store.Repo) int64 {
	t.Helper()
	ctx := context.Background()
	create := func(key, name string, enabled bool, priority int, def string) {
		t.Helper()
		if _, err := service.Create(ctx, biz.CreateInput{
			Key: key, Name: name, Enabled: enabled, Priority: priority, Draft: json.RawMessage(def),
		}, 7); err != nil {
			t.Fatalf("Create(%q): %v", key, err)
		}
	}
	publish := func(key string) {
		t.Helper()
		if _, err := service.Publish(ctx, key, 7); err != nil {
			t.Fatalf("Publish(%q): %v", key, err)
		}
	}

	create("draft-only", "Draft only", true, 100, syncHTTPDef("draft_only_app"))
	create("prod-alerts", "Production alerts", true, 10, syncHTTPDef("prod_app"))
	publish("prod-alerts")
	if _, err := service.Update(ctx, "prod-alerts", biz.UpdateInput{
		Draft: json.RawMessage(syncHTTPDef("unpublished_draft_app")),
	}, 8); err != nil {
		t.Fatalf("Update prod-alerts draft: %v", err)
	}
	create("disabled-alerts", "Disabled alerts", true, 5, syncHTTPDef("disabled_app"))
	publish("disabled-alerts")
	disabled := false
	if _, err := service.Update(ctx, "disabled-alerts", biz.UpdateInput{Enabled: &disabled}, 8); err != nil {
		t.Fatalf("Disable disabled-alerts: %v", err)
	}
	create("deleted-alerts", "Deleted alerts", true, 20, syncHTTPDef("deleted_app"))
	publish("deleted-alerts")
	if err := service.Delete(ctx, "deleted-alerts"); err != nil {
		t.Fatalf("Delete deleted-alerts: %v", err)
	}

	meta, _, _, err := repo.SyncRows(ctx)
	if err != nil {
		t.Fatalf("SyncRows: %v", err)
	}
	return meta.Revision
}

func TestSyncEndpointReturnsPublishedSnapshot(t *testing.T) {
	router, _, service, repo, signer := newSyncTestRouter(t)
	rev := seedSyncData(t, service, repo)
	token := signSyncToken(t, signer, auth.Claims{
		UserID: 42, Email: "machine@example.com", Role: "user", Kind: "api",
		Scopes: []string{"alert-bindings:read"},
	})

	rec := doSyncRequest(t, router, token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("sync status = %d body=%s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if want := fmt.Sprintf(`"%d"`, rev); rec.Header().Get("ETag") != want {
		t.Fatalf("ETag = %q, want %q", rec.Header().Get("ETag"), want)
	}

	rawBody := rec.Body.String()
	for _, leaked := range []string{
		"unpublished_draft_app", "draft_only_app", "deleted_app",
		"app_secret", "system_token", "app_key",
	} {
		if strings.Contains(rawBody, leaked) {
			t.Fatalf("sync response leaked %q: %s", leaked, rawBody)
		}
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil {
		t.Fatalf("unmarshal response %s: %v", rawBody, err)
	}
	for _, field := range []string{"revision", "initialized", "generated_at", "bindings"} {
		if _, ok := top[field]; !ok {
			t.Fatalf("response missing %q: %s", field, rawBody)
		}
	}
	var rawBindings []map[string]json.RawMessage
	if err := json.Unmarshal(top["bindings"], &rawBindings); err != nil {
		t.Fatalf("unmarshal bindings: %v", err)
	}
	if len(rawBindings) != 2 {
		t.Fatalf("bindings = %d, want 2: %s", len(rawBindings), rawBody)
	}
	for i, binding := range rawBindings {
		for _, field := range []string{"key", "name", "enabled", "priority", "version", "match", "target", "fields", "events", "display"} {
			if _, ok := binding[field]; !ok {
				t.Fatalf("bindings[%d] missing %q: %v", i, field, binding)
			}
		}
		for _, forbidden := range []string{"draft", "definition", "active_version", "updated_at", "draft_json"} {
			if _, ok := binding[forbidden]; ok {
				t.Fatalf("bindings[%d] must not expose %q", i, forbidden)
			}
		}
	}

	var decoded struct {
		Revision    int64     `json:"revision"`
		Initialized bool      `json:"initialized"`
		GeneratedAt time.Time `json:"generated_at"`
		Bindings    []struct {
			Key      string          `json:"key"`
			Name     string          `json:"name"`
			Enabled  bool            `json:"enabled"`
			Priority int             `json:"priority"`
			Version  int             `json:"version"`
			Match    json.RawMessage `json:"match"`
			Target   struct {
				App      string `json:"app"`
				FormUUID string `json:"form_uuid"`
			} `json:"target"`
			Fields  json.RawMessage `json:"fields"`
			Events  json.RawMessage `json:"events"`
			Display json.RawMessage `json:"display"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("unmarshal response struct: %v", err)
	}
	if decoded.Revision != rev || !decoded.Initialized || decoded.GeneratedAt.IsZero() {
		t.Fatalf("snapshot header = %+v, want revision %d initialized", decoded, rev)
	}
	if len(decoded.Bindings) != 2 {
		t.Fatalf("decoded bindings = %+v", decoded.Bindings)
	}
	prod := decoded.Bindings[0]
	if prod.Key != "prod-alerts" || prod.Name != "Production alerts" || !prod.Enabled ||
		prod.Priority != 10 || prod.Version != 1 {
		t.Fatalf("prod binding = %+v", prod)
	}
	if prod.Target.App != "prod_app" || prod.Target.FormUUID != "FORM-1" {
		t.Fatalf("prod target = %+v, want active published definition", prod.Target)
	}
	for name, raw := range map[string]json.RawMessage{
		"match": prod.Match, "fields": prod.Fields, "events": prod.Events, "display": prod.Display,
	} {
		if len(raw) == 0 || string(raw) == "null" {
			t.Fatalf("prod %s = %q, want definition content", name, raw)
		}
	}
	disabledBinding := decoded.Bindings[1]
	if disabledBinding.Key != "disabled-alerts" || disabledBinding.Enabled ||
		disabledBinding.Priority != 5 || disabledBinding.Version != 1 {
		t.Fatalf("disabled binding = %+v", disabledBinding)
	}
	if disabledBinding.Target.App != "disabled_app" {
		t.Fatalf("disabled target = %+v", disabledBinding.Target)
	}

	var generic any
	if err := json.Unmarshal(rec.Body.Bytes(), &generic); err != nil {
		t.Fatalf("unmarshal generic: %v", err)
	}
	assertNoSecretLikeKeys(t, generic, "$")
}

func assertNoSecretLikeKeys(t *testing.T, value any, path string) {
	t.Helper()
	forbidden := map[string]bool{
		"app_secret": true, "system_token": true, "app_key": true,
		"appsecret": true, "secret": true, "token": true, "draft": true,
	}
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			if forbidden[strings.ToLower(key)] {
				t.Fatalf("forbidden key %q at %s", key, path)
			}
			assertNoSecretLikeKeys(t, child, path+"."+key)
		}
	case []any:
		for i, child := range v {
			assertNoSecretLikeKeys(t, child, fmt.Sprintf("%s[%d]", path, i))
		}
	}
}

func TestSyncEndpointETagAndNotModified(t *testing.T) {
	router, _, service, repo, signer := newSyncTestRouter(t)
	rev := seedSyncData(t, service, repo)
	token := signSyncToken(t, signer, auth.Claims{
		UserID: 42, Role: "user", Kind: "api", Scopes: []string{"alert-bindings:read"},
	})

	first := doSyncRequest(t, router, token, "")
	if first.Code != http.StatusOK {
		t.Fatalf("first sync status = %d body=%s", first.Code, first.Body)
	}
	etag := first.Header().Get("ETag")
	if want := fmt.Sprintf(`"%d"`, rev); etag != want {
		t.Fatalf("ETag = %q, want %q", etag, want)
	}
	if etag == "" {
		t.Fatal("ETag header is empty")
	}

	notModified := doSyncRequest(t, router, token, etag)
	if notModified.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match hit status = %d body=%s, want 304", notModified.Code, notModified.Body)
	}
	if notModified.Body.Len() != 0 {
		t.Fatalf("304 response body = %q, want empty", notModified.Body.String())
	}

	mismatch := doSyncRequest(t, router, token, `"not-the-current-etag"`)
	if mismatch.Code != http.StatusOK {
		t.Fatalf("If-None-Match miss status = %d body=%s, want 200", mismatch.Code, mismatch.Body)
	}

	disabled := false
	if _, err := service.Update(context.Background(), "prod-alerts", biz.UpdateInput{Enabled: &disabled}, 8); err != nil {
		t.Fatalf("Update prod-alerts enabled: %v", err)
	}
	stale := doSyncRequest(t, router, token, etag)
	if stale.Code != http.StatusOK {
		t.Fatalf("stale ETag status = %d body=%s, want 200", stale.Code, stale.Body)
	}
	newETag := stale.Header().Get("ETag")
	if want := fmt.Sprintf(`"%d"`, rev+1); newETag != want {
		t.Fatalf("new ETag = %q, want %q", newETag, want)
	}
	if newETag == etag {
		t.Fatalf("ETag did not change after revision bump: %q", newETag)
	}
}

func TestSyncEndpointRequiresMachineScope(t *testing.T) {
	router, handler, _, _, signer := newSyncTestRouter(t)

	validScope := []string{"alert-bindings:read"}
	cases := []struct {
		name  string
		token string
		want  int
	}{
		{
			name:  "missing credential",
			token: "",
			want:  http.StatusUnauthorized,
		},
		{
			name: "admin user token is not a machine token",
			token: signSyncToken(t, signer, auth.Claims{
				UserID: 1, Email: "admin@example.com", Role: "admin", Kind: "",
			}),
			want: http.StatusForbidden,
		},
		{
			name: "api token without scopes",
			token: signSyncToken(t, signer, auth.Claims{
				UserID: 2, Role: "user", Kind: "api",
			}),
			want: http.StatusForbidden,
		},
		{
			name: "api token with unrelated scope",
			token: signSyncToken(t, signer, auth.Claims{
				UserID: 3, Role: "user", Kind: "api", Scopes: []string{"alert-rules:read"},
			}),
			want: http.StatusForbidden,
		},
		{
			name: "unknown token kind with sync scope",
			token: signSyncToken(t, signer, auth.Claims{
				UserID: 4, Role: "user", Kind: "other", Scopes: validScope,
			}),
			want: http.StatusForbidden,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doSyncRequest(t, router, tc.token, "")
			if rec.Code != tc.want {
				t.Fatalf("status = %d body=%s, want %d", rec.Code, rec.Body, tc.want)
			}
		})
	}

	// With no auth middleware there are no claims; the handler itself fails
	// closed with 403 instead of assuming a machine caller.
	bare := chi.NewRouter()
	handler.Register(bare)
	if rec := doSyncRequest(t, bare, "", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("no-claims status = %d body=%s, want 403", rec.Code, rec.Body)
	}
}

func TestSyncEndpointReturns500OnCorruptStoredDefinition(t *testing.T) {
	router, _, service, repo, signer := newSyncTestRouter(t)
	seedSyncData(t, service, repo)
	token := signSyncToken(t, signer, auth.Claims{
		UserID: 42, Role: "user", Kind: "api", Scopes: []string{"alert-bindings:read"},
	})

	// Sanity check: the healthy snapshot still returns 200 with a JSON body.
	healthy := doSyncRequest(t, router, token, "")
	if healthy.Code != http.StatusOK {
		t.Fatalf("healthy sync status = %d body=%s", healthy.Code, healthy.Body)
	}
	if !json.Valid(healthy.Body.Bytes()) {
		t.Fatalf("healthy sync body is not JSON: %s", healthy.Body)
	}

	if err := repo.DB().Model(&model.Version{}).
		Where("binding_key = ? AND version = ?", "prod-alerts", 1).
		Update("definition_json", "{corrupt").Error; err != nil {
		t.Fatalf("corrupt stored definition: %v", err)
	}

	rec := doSyncRequest(t, router, token, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("corrupt sync status = %d body=%s, want 500", rec.Code, rec.Body)
	}
	if etag := rec.Header().Get("ETag"); etag != "" {
		t.Fatalf("corrupt sync ETag = %q, want empty", etag)
	}
	var envelope struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("corrupt sync body = %q, want JSON error envelope: %v", rec.Body.String(), err)
	}
	if envelope.Error == "" || envelope.Code != "internal" {
		t.Fatalf("corrupt sync envelope = %+v, want error and code internal", envelope)
	}
}

func TestSyncEndpointRejectsNonGET(t *testing.T) {
	router, _, _, _, signer := newSyncTestRouter(t)
	token := signSyncToken(t, signer, auth.Claims{
		UserID: 42, Role: "user", Kind: "api", Scopes: []string{"alert-bindings:read"},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/alert-bindings/sync", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /v1/alert-bindings/sync status = %d body=%s, want 405", rec.Code, rec.Body)
	}
}
