package alertbinding_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type proxyMorseResolver struct {
	baseURL        string
	token          string
	timeoutSeconds int
	err            error
}

func (r *proxyMorseResolver) ResolveMorse(context.Context) (string, string, int, error) {
	return r.baseURL, r.token, r.timeoutSeconds, r.err
}

func newProxyRouter(t *testing.T, role string, resolver biz.MorseResolver) (*chi.Mux, *store.Repo, *server.Handler) {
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
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	forwarder := biz.NewHTTPForwarder(resolver, nil)
	uc := biz.NewUsecase(repo, forwarder, log)
	handler := server.NewHandler(svc.New(uc), log)
	router := chi.NewRouter()
	if role != "" {
		router.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := tenantctx.With(r.Context(), tenantctx.Tenant{
					UserID: 1, Email: "a@b", Role: role, IsSuperuser: role == "admin",
				})
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})
	}
	handler.Register(router)
	return router, repo, handler
}

func previewBody(t *testing.T, binding, payload string) map[string]any {
	t.Helper()
	return map[string]any{
		"binding": json.RawMessage(binding),
		"payload": json.RawMessage(payload),
	}
}

const samplePayload = `{"alerts":[{"status":"firing","labels":{"severity":"critical"},"annotations":{"title":"CPU high"}}]}`

func TestPreviewForwardsToMorseAndDoesNotWriteStore(t *testing.T) {
	const morseResponse = "{\n  \"results\": [{\"alert_index\":0,\"fingerprint\":\"fp-1\",\"matched\":true,\"form_data_json\":{\"textField_title\":\"CPU high\"},\"errors\":[]}],\n  \"warnings\": []\n}\n"
	type captured struct {
		method      string
		path        string
		auth        string
		contentType string
		body        []byte
	}
	requests := make(chan captured, 1)
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests <- captured{
			method:      r.Method,
			path:        r.URL.Path,
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        raw,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, morseResponse)
	}))
	defer morse.Close()

	router, repo, _ := newProxyRouter(t, "admin", &proxyMorseResolver{
		baseURL: morse.URL + "/", token: "morse-token", timeoutSeconds: 5,
	})

	ctx := context.Background()
	seed := &model.Binding{Key: "existing", Name: "Existing", DraftJSON: definitionJSON("existing_app"), CreatedBy: 1, UpdatedBy: 1}
	if err := repo.CreateBinding(ctx, seed); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	beforeRows, err := repo.ListBindings(ctx)
	if err != nil {
		t.Fatalf("list before: %v", err)
	}
	beforeMeta, _, _, err := repo.SyncRows(ctx)
	if err != nil {
		t.Fatalf("sync rows before: %v", err)
	}

	definition := definitionJSON("prod_app")
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definition, samplePayload))
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != morseResponse {
		t.Fatalf("preview body changed:\ngot  %q\nwant %q", rec.Body.String(), morseResponse)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var req captured
	select {
	case req = <-requests:
	case <-time.After(2 * time.Second):
		t.Fatal("morse preview request not received")
	}
	if req.method != http.MethodPost {
		t.Errorf("morse method = %q, want POST", req.method)
	}
	if req.path != "/api/v1/webhook/dingtalk/yida/bindings/preview" {
		t.Errorf("morse path = %q", req.path)
	}
	if req.auth != "Bearer morse-token" {
		t.Errorf("morse Authorization = %q, want Bearer morse-token", req.auth)
	}
	if !strings.HasPrefix(req.contentType, "application/json") {
		t.Errorf("morse Content-Type = %q, want application/json", req.contentType)
	}
	var sent struct {
		Binding json.RawMessage `json:"binding"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(req.body, &sent); err != nil {
		t.Fatalf("decode forwarded body %q: %v", string(req.body), err)
	}
	var wantBinding, gotBinding any
	if err := json.Unmarshal([]byte(definition), &wantBinding); err != nil {
		t.Fatalf("decode definition: %v", err)
	}
	if err := json.Unmarshal(sent.Binding, &gotBinding); err != nil {
		t.Fatalf("decode forwarded binding: %v", err)
	}
	if wantJSON, gotJSON := mustJSON(t, wantBinding), mustJSON(t, gotBinding); wantJSON != gotJSON {
		t.Errorf("forwarded binding = %s, want %s", gotJSON, wantJSON)
	}
	var wantPayload, gotPayload any
	if err := json.Unmarshal([]byte(samplePayload), &wantPayload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if err := json.Unmarshal(sent.Payload, &gotPayload); err != nil {
		t.Fatalf("decode forwarded payload: %v", err)
	}
	if wantJSON, gotJSON := mustJSON(t, wantPayload), mustJSON(t, gotPayload); wantJSON != gotJSON {
		t.Errorf("forwarded payload = %s, want %s", gotJSON, wantJSON)
	}

	afterRows, err := repo.ListBindings(ctx)
	if err != nil {
		t.Fatalf("list after: %v", err)
	}
	if len(afterRows) != len(beforeRows) {
		t.Fatalf("store row count changed: before=%d after=%d", len(beforeRows), len(afterRows))
	}
	if len(afterRows) != 1 || afterRows[0].Key != "existing" || afterRows[0].DraftJSON != definitionJSON("existing_app") {
		t.Fatalf("store rows were modified by preview: %+v", afterRows)
	}
	afterMeta, _, _, err := repo.SyncRows(ctx)
	if err != nil {
		t.Fatalf("sync rows after: %v", err)
	}
	if afterMeta.Revision != beforeMeta.Revision || afterMeta.Initialized != beforeMeta.Initialized {
		t.Fatalf("sync meta changed by preview: before=%+v after=%+v", beforeMeta, afterMeta)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

func TestPreviewPassesThroughMorse400FieldErrors(t *testing.T) {
	const upstreamBody = `{"error":"preview validation failed","errors":[{"field":"fields[0].path","reason":"unknown path"}]}`
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, upstreamBody)
	}))
	defer morse.Close()

	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s, want 400", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != upstreamBody {
		t.Fatalf("body = %q, want upstream body %q", rec.Body.String(), upstreamBody)
	}
	var envelope struct {
		Error  string `json:"error"`
		Errors []struct {
			Field  string `json:"field"`
			Reason string `json:"reason"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if len(envelope.Errors) != 1 || envelope.Errors[0].Field != "fields[0].path" || envelope.Errors[0].Reason != "unknown path" {
		t.Fatalf("field errors not passed through: %+v", envelope.Errors)
	}
}

func TestPreviewNoMorseConnectionReturns409(t *testing.T) {
	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{err: biz.ErrMorseNotConfigured})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "morse_connection_not_configured" {
		t.Errorf("code = %q, want morse_connection_not_configured", body.Code)
	}
	if body.Error == "" {
		t.Error("error field is empty")
	}

	caps := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if caps.Code != http.StatusConflict {
		t.Fatalf("capabilities status = %d body=%s, want 409", caps.Code, caps.Body.String())
	}
}

func TestPreviewMorseUnreachableReturns502(t *testing.T) {
	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: deadURL, timeoutSeconds: 2})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s, want 502", rec.Code, rec.Body.String())
	}
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "morse_upstream_error" {
		t.Errorf("code = %q, want morse_upstream_error", body.Code)
	}
	if body.Error == "" {
		t.Error("error field is empty")
	}
}

func TestPreviewMorse500ReturnsSanitized502(t *testing.T) {
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "{\"error\":\"internal failure\\nsecretless detail\"}")
	}))
	defer morse.Close()

	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s, want 502", rec.Code, rec.Body.String())
	}
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "morse_upstream_error" {
		t.Errorf("code = %q, want morse_upstream_error", body.Code)
	}
	if !strings.Contains(body.Error, "internal failure secretless detail") {
		t.Errorf("error = %q, want sanitized upstream reason", body.Error)
	}
	if strings.Contains(body.Error, "\n") {
		t.Errorf("error contains raw newline: %q", body.Error)
	}
}

func TestPreviewMorseTimeoutReturns504(t *testing.T) {
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer morse.Close()

	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 1})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d body=%s, want 504", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "morse_timeout" {
		t.Errorf("code = %q, want morse_timeout", body.Code)
	}
}

func TestCapabilitiesCachesFor60Seconds(t *testing.T) {
	const capsResponse = `{"apps":["prod_app"],"templates":[],"field_types":["text"],"timestamp_actions":["start_instance"]}`
	var hits atomic.Int32
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/webhook/dingtalk/yida/bindings/capabilities" {
			t.Errorf("unexpected morse request %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, capsResponse)
	}))
	defer morse.Close()

	router, _, handler := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	handler.SetCapabilitiesClock(func() time.Time { return now })

	first := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if first.Code != http.StatusOK || first.Body.String() != capsResponse {
		t.Fatalf("first capabilities = %d %q", first.Code, first.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("hits after first = %d, want 1", hits.Load())
	}

	now = now.Add(30 * time.Second)
	second := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if second.Code != http.StatusOK || second.Body.String() != capsResponse {
		t.Fatalf("second capabilities = %d %q", second.Code, second.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("hits within 60s = %d, want 1 (cached)", hits.Load())
	}

	now = now.Add(29 * time.Second) // 59s after first call
	_ = do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if hits.Load() != 1 {
		t.Fatalf("hits at 59s = %d, want 1 (cached)", hits.Load())
	}

	now = now.Add(2 * time.Second) // 61s after first call
	third := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if third.Code != http.StatusOK || third.Body.String() != capsResponse {
		t.Fatalf("third capabilities = %d %q", third.Code, third.Body.String())
	}
	if hits.Load() != 2 {
		t.Fatalf("hits after expiry = %d, want 2", hits.Load())
	}
}

func TestCapabilitiesFallsBackToCachedValueOnMorseFailure(t *testing.T) {
	const capsResponse = `{"apps":["prod_app"],"templates":[],"field_types":["text"],"timestamp_actions":[]}`
	var hits atomic.Int32
	var fail atomic.Bool
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if fail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"morse down"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, capsResponse)
	}))
	defer morse.Close()

	router, _, handler := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5})
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	handler.SetCapabilitiesClock(func() time.Time { return now })

	first := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if first.Code != http.StatusOK {
		t.Fatalf("first status = %d body=%s", first.Code, first.Body.String())
	}
	fail.Store(true)
	now = now.Add(61 * time.Second)
	stale := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if stale.Code != http.StatusOK {
		t.Fatalf("stale status = %d body=%s, want cached 200", stale.Code, stale.Body.String())
	}
	if stale.Body.String() != capsResponse {
		t.Fatalf("stale body = %q, want %q", stale.Body.String(), capsResponse)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits = %d, want 2 (refresh attempted once)", hits.Load())
	}
}

func TestCapabilitiesMorseFailureWithoutCacheReturns502(t *testing.T) {
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"capabilities broken"}`)
	}))
	defer morse.Close()

	router, _, _ := newProxyRouter(t, "admin", &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5})
	rec := do(t, router, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s, want 502", rec.Code, rec.Body.String())
	}
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Code != "morse_upstream_error" || !strings.Contains(body.Error, "capabilities broken") {
		t.Fatalf("body = %+v, want explicit upstream error", body)
	}
}

func TestPreviewAndCapabilitiesRequireAdmin(t *testing.T) {
	var hits atomic.Int32
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer morse.Close()
	resolver := &proxyMorseResolver{baseURL: morse.URL, timeoutSeconds: 5}

	userRouter, _, _ := newProxyRouter(t, "user", resolver)
	preview := do(t, userRouter, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if preview.Code != http.StatusForbidden {
		t.Fatalf("non-admin preview status = %d body=%s, want 403", preview.Code, preview.Body.String())
	}
	caps := do(t, userRouter, http.MethodGet, "/v1/alert-bindings/capabilities", nil)
	if caps.Code != http.StatusForbidden {
		t.Fatalf("non-admin capabilities status = %d body=%s, want 403", caps.Code, caps.Body.String())
	}

	anonRouter, _, _ := newProxyRouter(t, "", resolver)
	anon := do(t, anonRouter, http.MethodPost, "/v1/alert-bindings/preview", previewBody(t, definitionJSON("prod_app"), samplePayload))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated preview status = %d body=%s, want 401", anon.Code, anon.Body.String())
	}
	if hits.Load() != 0 {
		t.Fatalf("morse was called %d times for unauthorized requests", hits.Load())
	}
}
