package alertbinding_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	auditmodel "github.com/abelit/nexus-hilbert/internal/manager/model/audit"
	server "github.com/abelit/nexus-hilbert/internal/manager/server/alertbinding"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func definitionJSON(app string) string {
	return fmt.Sprintf(`{
  "match": {"receiver": "prod", "labels": [{"path": "labels.severity", "op": "eq", "value": "critical"}]},
  "target": {"app": %q, "form_uuid": "FORM-1"},
  "fields": [{"field": "textField_title", "label": "Title", "type": "text", "path": "annotations.title"}],
  "events": {"fired": {"action": "start_instance"}, "resolved": {"action": "update_instance"}}
}`, app)
}

func draftWithValue(value string) string {
	return fmt.Sprintf(`{"match":{},"target":{"app":"prod_app","form_uuid":"FORM-1"},"fields":[{"field":"textField_1","type":"text","value":%q}],"events":{"fired":{"action":"start_instance"},"resolved":{"action":"update_instance"}}}`, value)
}

func newTestRouter(t *testing.T, role string) (*chi.Mux, *svc.Service, *store.Repo) {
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
	handler := server.NewHandler(service, slog.New(slog.NewTextHandler(io.Discard, nil)))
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
	return router, service, repo
}

func do(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func doAudit(t *testing.T, router http.Handler, method, path string, body any) (*httptest.ResponseRecorder, auditctx.Event) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	ctx := auditctx.WithSlot(context.Background())
	req := httptest.NewRequest(method, path, reader).WithContext(ctx)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	ev, ok := auditctx.GetAuditEvent(ctx)
	if !ok {
		t.Fatalf("no audit event for %s %s (status %d body %s)", method, path, rec.Code, rec.Body)
	}
	return rec, ev
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

func assertNoETag(t *testing.T, rec *httptest.ResponseRecorder, label string) {
	t.Helper()
	if etag := rec.Header().Get("ETag"); etag != "" {
		t.Fatalf("%s unexpectedly set ETag %q", label, etag)
	}
}

func isJSONEmpty(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed == "" || trimmed == "null"
}

func TestAlertBindingRoutesRequireAdmin(t *testing.T) {
	router, _, _ := newTestRouter(t, "user")
	cases := []struct {
		name   string
		method string
		path   string
		body   any
	}{
		{"list", http.MethodGet, "/v1/alert-bindings", nil},
		{"get", http.MethodGet, "/v1/alert-bindings/demo", nil},
		{"create", http.MethodPost, "/v1/alert-bindings", map[string]any{
			"key": "demo", "name": "Demo", "enabled": true, "priority": 1,
			"draft": json.RawMessage(definitionJSON("prod_app")),
		}},
		{"update", http.MethodPut, "/v1/alert-bindings/demo", map[string]any{"enabled": false}},
		{"delete", http.MethodDelete, "/v1/alert-bindings/demo", nil},
		{"publish", http.MethodPost, "/v1/alert-bindings/demo/publish", nil},
		{"test-send", http.MethodPost, "/v1/alert-bindings/demo/test-send", map[string]any{"payload": json.RawMessage(samplePayload)}},
		{"versions", http.MethodGet, "/v1/alert-bindings/demo/versions", nil},
		{"version", http.MethodGet, "/v1/alert-bindings/demo/versions/1", nil},
		{"rollback", http.MethodPost, "/v1/alert-bindings/demo/rollback", map[string]any{"version": 1}},
		{"sample-sources", http.MethodGet, "/v1/alert-bindings/sample-sources", nil},
		{"sample-payload", http.MethodPost, "/v1/alert-bindings/sample-payload", map[string]any{"source": "prometheus"}},
	}
	for _, tc := range cases {
		rec := do(t, router, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d body=%s, want 403", tc.name, rec.Code, rec.Body)
		}
	}

	unauthenticated, _, _ := newTestRouter(t, "")
	rec := do(t, unauthenticated, http.MethodGet, "/v1/alert-bindings", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d body=%s, want 401", rec.Code, rec.Body)
	}
}

func TestCreateRejectsReservedKeys(t *testing.T) {
	router, _, _ := newTestRouter(t, "admin")

	for _, key := range []string{"sync", "preview", "capabilities", "sample-sources", "sample-payload", "fired", "resolved"} {
		rec := do(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
			"key": key, "name": key, "enabled": true, "priority": 1,
			"draft": json.RawMessage(`{"match":{}}`),
		})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("create reserved key %q status = %d body=%s, want 400", key, rec.Code, rec.Body)
			continue
		}
		body := decodeBody[struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}](t, rec)
		if body.Code != "invalid" || !strings.Contains(body.Error, "reserved") {
			t.Errorf("create reserved key %q body = %+v, want code invalid and reserved message", key, body)
		}
	}

	// A key that merely starts with a reserved word remains allowed.
	for _, key := range []string{"fired-prod", "resolved-prod"} {
		rec := do(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
			"key": key, "name": key, "enabled": true, "priority": 1,
			"draft": json.RawMessage(`{"match":{}}`),
		})
		if rec.Code != http.StatusCreated {
			t.Errorf("create allowed key %q status = %d body=%s, want 201", key, rec.Code, rec.Body)
		}
	}
}

func TestAdminAlertBindingLifecycle(t *testing.T) {
	router, _, _ := newTestRouter(t, "admin")

	create := do(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
		"key": "prod-alerts", "name": "Production alerts", "enabled": true, "priority": 10,
		"draft": json.RawMessage(definitionJSON("prod_app")),
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", create.Code, create.Body)
	}
	assertNoETag(t, create, "create")
	view := decodeBody[biz.BindingView](t, create)
	if view.Key != "prod-alerts" || view.Name != "Production alerts" || !view.Enabled || view.Priority != 10 || view.ActiveVersion != 0 {
		t.Fatalf("created view = %+v", view)
	}
	if view.UpdatedAt.IsZero() {
		t.Fatal("created view updated_at missing")
	}

	list := do(t, router, http.MethodGet, "/v1/alert-bindings", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", list.Code, list.Body)
	}
	assertNoETag(t, list, "list")
	listed := decodeBody[struct {
		Items []biz.BindingView `json:"items"`
		Total int               `json:"total"`
	}](t, list)
	if listed.Total != 1 || len(listed.Items) != 1 || listed.Items[0].Key != "prod-alerts" {
		t.Fatalf("list = %+v", listed)
	}

	detail := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts", nil)
	if detail.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", detail.Code, detail.Body)
	}
	assertNoETag(t, detail, "get")
	gotDetail := decodeBody[biz.BindingDetail](t, detail)
	if gotDetail.Key != "prod-alerts" || gotDetail.ActiveVersion != 0 {
		t.Fatalf("detail = %+v", gotDetail)
	}
	if !jsonEqual(t, gotDetail.Draft, []byte(definitionJSON("prod_app"))) {
		t.Fatalf("detail draft = %s", gotDetail.Draft)
	}
	if !isJSONEmpty(gotDetail.Definition) {
		t.Fatalf("unpublished definition = %s, want empty/null", gotDetail.Definition)
	}
	if len(gotDetail.Versions) != 0 {
		t.Fatalf("unpublished versions = %+v", gotDetail.Versions)
	}

	versionsBefore := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts/versions", nil)
	if versionsBefore.Code != http.StatusOK {
		t.Fatalf("versions before publish status = %d body=%s", versionsBefore.Code, versionsBefore.Body)
	}
	assertNoETag(t, versionsBefore, "versions before publish")
	emptyVersions := decodeBody[struct {
		Items []biz.VersionView `json:"items"`
		Total int               `json:"total"`
	}](t, versionsBefore)
	if emptyVersions.Total != 0 || len(emptyVersions.Items) != 0 {
		t.Fatalf("versions before publish = %+v", emptyVersions)
	}

	update := do(t, router, http.MethodPut, "/v1/alert-bindings/prod-alerts", map[string]any{
		"name": "Production alerts v2", "enabled": false, "priority": 20,
		"draft": json.RawMessage(definitionJSON("prod_app_v2")),
	})
	if update.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", update.Code, update.Body)
	}
	assertNoETag(t, update, "update")
	updatedView := decodeBody[biz.BindingView](t, update)
	if updatedView.Name != "Production alerts v2" || updatedView.Enabled || updatedView.Priority != 20 {
		t.Fatalf("updated view = %+v", updatedView)
	}

	publish := do(t, router, http.MethodPost, "/v1/alert-bindings/prod-alerts/publish", nil)
	if publish.Code != http.StatusOK {
		t.Fatalf("publish status = %d body=%s", publish.Code, publish.Body)
	}
	assertNoETag(t, publish, "publish")
	published := decodeBody[struct {
		Key     string `json:"key"`
		Version int    `json:"version"`
	}](t, publish)
	if published.Version != 1 {
		t.Fatalf("published = %+v, want version 1", published)
	}

	update2 := do(t, router, http.MethodPut, "/v1/alert-bindings/prod-alerts", map[string]any{
		"draft": json.RawMessage(definitionJSON("prod_app_v3")),
	})
	if update2.Code != http.StatusOK {
		t.Fatalf("update2 status = %d body=%s", update2.Code, update2.Body)
	}
	publish2 := do(t, router, http.MethodPost, "/v1/alert-bindings/prod-alerts/publish", nil)
	if publish2.Code != http.StatusOK {
		t.Fatalf("publish2 status = %d body=%s", publish2.Code, publish2.Body)
	}
	published2 := decodeBody[struct {
		Version int `json:"version"`
	}](t, publish2)
	if published2.Version != 2 {
		t.Fatalf("publish2 version = %d, want 2", published2.Version)
	}

	detailAfter := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts", nil)
	if detailAfter.Code != http.StatusOK {
		t.Fatalf("get after publish status = %d body=%s", detailAfter.Code, detailAfter.Body)
	}
	assertNoETag(t, detailAfter, "get after publish")
	gotDetail = decodeBody[biz.BindingDetail](t, detailAfter)
	if gotDetail.ActiveVersion != 2 || len(gotDetail.Versions) != 2 {
		t.Fatalf("detail after publish = %+v", gotDetail)
	}
	if !jsonEqual(t, gotDetail.Definition, []byte(definitionJSON("prod_app_v3"))) {
		t.Fatalf("active definition = %s", gotDetail.Definition)
	}
	if gotDetail.Versions[0].Version != 1 || gotDetail.Versions[1].Version != 2 {
		t.Fatalf("version summary = %+v", gotDetail.Versions)
	}

	versions := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts/versions", nil)
	if versions.Code != http.StatusOK {
		t.Fatalf("versions status = %d body=%s", versions.Code, versions.Body)
	}
	assertNoETag(t, versions, "versions")
	versionList := decodeBody[struct {
		Items []biz.VersionView `json:"items"`
		Total int               `json:"total"`
	}](t, versions)
	if versionList.Total != 2 || len(versionList.Items) != 2 {
		t.Fatalf("versions = %+v", versionList)
	}

	version1 := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts/versions/1", nil)
	if version1.Code != http.StatusOK {
		t.Fatalf("version 1 status = %d body=%s", version1.Code, version1.Body)
	}
	assertNoETag(t, version1, "version 1")
	gotV1 := decodeBody[biz.VersionView](t, version1)
	if gotV1.Version != 1 || !jsonEqual(t, gotV1.Definition, []byte(definitionJSON("prod_app_v2"))) {
		t.Fatalf("version 1 = %+v", gotV1)
	}

	rollback := do(t, router, http.MethodPost, "/v1/alert-bindings/prod-alerts/rollback", map[string]any{"version": 1})
	if rollback.Code != http.StatusOK {
		t.Fatalf("rollback status = %d body=%s", rollback.Code, rollback.Body)
	}
	assertNoETag(t, rollback, "rollback")
	rolled := decodeBody[struct {
		ActiveVersion int `json:"active_version"`
	}](t, rollback)
	if rolled.ActiveVersion != 1 {
		t.Fatalf("rollback active_version = %d, want 1", rolled.ActiveVersion)
	}
	detailAfterRollback := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts", nil)
	gotDetail = decodeBody[biz.BindingDetail](t, detailAfterRollback)
	if gotDetail.ActiveVersion != 1 {
		t.Fatalf("active_version after rollback = %d, want 1", gotDetail.ActiveVersion)
	}
	if !jsonEqual(t, gotDetail.Definition, []byte(definitionJSON("prod_app_v2"))) {
		t.Fatalf("definition after rollback = %s", gotDetail.Definition)
	}

	del := do(t, router, http.MethodDelete, "/v1/alert-bindings/prod-alerts", nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", del.Code, del.Body)
	}
	assertNoETag(t, del, "delete")
	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/prod-alerts", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestPublishInvalidDraftReturns400WithErrors(t *testing.T) {
	router, _, _ := newTestRouter(t, "admin")
	create := do(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
		"key": "incomplete", "name": "Incomplete", "enabled": true, "priority": 1,
		"draft": json.RawMessage(`{"match":{}}`),
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", create.Code, create.Body)
	}

	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/incomplete/publish", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("publish status = %d body=%s", rec.Code, rec.Body)
	}
	body := decodeBody[struct {
		Error  string             `json:"error"`
		Code   string             `json:"code"`
		Errors []model.FieldError `json:"errors"`
	}](t, rec)
	if body.Code != "invalid" || len(body.Errors) == 0 {
		t.Fatalf("publish invalid body = %+v", body)
	}
	fields := map[string]bool{}
	for _, fe := range body.Errors {
		fields[fe.Field] = true
		if fe.Reason == "" {
			t.Fatalf("field error missing reason: %+v", fe)
		}
	}
	if !fields["target.app"] || !fields["fields"] {
		t.Fatalf("publish errors = %+v, want target.app and fields", body.Errors)
	}

	invalidUpdate := do(t, router, http.MethodPut, "/v1/alert-bindings/incomplete", map[string]any{
		"draft": json.RawMessage(`{"unknown":true}`),
	})
	if invalidUpdate.Code != http.StatusBadRequest {
		t.Fatalf("invalid update status = %d body=%s", invalidUpdate.Code, invalidUpdate.Body)
	}
	updateBody := decodeBody[struct {
		Code   string             `json:"code"`
		Errors []model.FieldError `json:"errors"`
	}](t, invalidUpdate)
	if updateBody.Code != "invalid" || len(updateBody.Errors) == 0 {
		t.Fatalf("invalid update body = %+v", updateBody)
	}
}

func TestUnknownBindingOrVersionReturns404(t *testing.T) {
	router, _, _ := newTestRouter(t, "admin")

	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/missing", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("get missing status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPut, "/v1/alert-bindings/missing", map[string]any{"enabled": false}); rec.Code != http.StatusNotFound {
		t.Fatalf("update missing status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodDelete, "/v1/alert-bindings/missing", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete missing status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/missing/publish", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("publish missing status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/missing/rollback", map[string]any{"version": 1}); rec.Code != http.StatusNotFound {
		t.Fatalf("rollback missing status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/missing/versions", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("versions missing status = %d body=%s", rec.Code, rec.Body)
	}

	create := do(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
		"key": "demo", "name": "Demo", "enabled": true, "priority": 1,
		"draft": json.RawMessage(definitionJSON("prod_app")),
	})
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", create.Code, create.Body)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/demo/publish", nil); rec.Code != http.StatusOK {
		t.Fatalf("publish status = %d body=%s", rec.Code, rec.Body)
	}

	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/demo/versions/99", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing version status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/demo/rollback", map[string]any{"version": 99}); rec.Code != http.StatusNotFound {
		t.Fatalf("rollback missing version status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/demo/versions/abc", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("non-numeric version status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodGet, "/v1/alert-bindings/demo/versions/0", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("zero version status = %d body=%s", rec.Code, rec.Body)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/demo/rollback", map[string]any{"version": 0}); rec.Code != http.StatusBadRequest {
		t.Fatalf("rollback version 0 status = %d body=%s", rec.Code, rec.Body)
	}
}

func TestMutationsSetAuditEventsWithoutDraftPayload(t *testing.T) {
	router, _, _ := newTestRouter(t, "admin")
	secretMarker := "SENSITIVE_DRAFT_VALUE_9f3a"

	rec, createEv := doAudit(t, router, http.MethodPost, "/v1/alert-bindings", map[string]any{
		"key": "audit-binding", "name": "Audit binding", "enabled": true, "priority": 5,
		"draft": json.RawMessage(draftWithValue(secretMarker)),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body)
	}
	assertAuditEvent(t, createEv, auditmodel.ActionAlertBindingCreate, "audit-binding", secretMarker, 0)

	rec, updateEv := doAudit(t, router, http.MethodPut, "/v1/alert-bindings/audit-binding", map[string]any{
		"enabled": false,
		"draft":   json.RawMessage(draftWithValue(secretMarker + "_v2")),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body)
	}
	updatePayload := assertAuditEvent(t, updateEv, auditmodel.ActionAlertBindingUpdate, "audit-binding", secretMarker, 0)
	if updatePayload["enabled"] != false {
		t.Fatalf("update audit payload = %v", updatePayload)
	}

	// Publish #1 (creates v1), publish #2 (creates v2), then rollback to v1.
	rec, publishEv := doAudit(t, router, http.MethodPost, "/v1/alert-bindings/audit-binding/publish", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("publish status = %d body=%s", rec.Code, rec.Body)
	}
	publishPayload := assertAuditEvent(t, publishEv, auditmodel.ActionAlertBindingPublish, "audit-binding", secretMarker, 1)
	if publishPayload["key"] != "audit-binding" {
		t.Fatalf("publish audit payload = %v", publishPayload)
	}
	if rec := do(t, router, http.MethodPost, "/v1/alert-bindings/audit-binding/publish", nil); rec.Code != http.StatusOK {
		t.Fatalf("publish #2 status = %d body=%s", rec.Code, rec.Body)
	}

	rec, rollbackEv := doAudit(t, router, http.MethodPost, "/v1/alert-bindings/audit-binding/rollback", map[string]any{"version": 1})
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback status = %d body=%s", rec.Code, rec.Body)
	}
	assertAuditEvent(t, rollbackEv, auditmodel.ActionAlertBindingRollback, "audit-binding", secretMarker, 1)

	rec, deleteEv := doAudit(t, router, http.MethodDelete, "/v1/alert-bindings/audit-binding", nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body)
	}
	assertAuditEvent(t, deleteEv, auditmodel.ActionAlertBindingDelete, "audit-binding", secretMarker, 0)
}

func assertAuditEvent(t *testing.T, ev auditctx.Event, action, key, secretMarker string, wantVersion int) map[string]any {
	t.Helper()
	if ev.Action != action {
		t.Fatalf("audit action = %q, want %q", ev.Action, action)
	}
	if ev.ResourceType != auditmodel.ResourceAlertBinding {
		t.Fatalf("audit resource_type = %q, want %q", ev.ResourceType, auditmodel.ResourceAlertBinding)
	}
	if ev.ResourceID != key {
		t.Fatalf("audit resource_id = %q, want %q", ev.ResourceID, key)
	}
	if ev.Status != auditmodel.StatusSuccess {
		t.Fatalf("audit status = %q, want success", ev.Status)
	}
	raw, err := json.Marshal(ev.Payload)
	if err != nil {
		t.Fatalf("marshal audit payload: %v", err)
	}
	if strings.Contains(string(raw), secretMarker) {
		t.Fatalf("audit payload leaked draft content: %s", raw)
	}
	if strings.Contains(string(raw), `"draft"`) {
		t.Fatalf("audit payload contains full draft: %s", raw)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal audit payload: %v", err)
	}
	if payload["key"] != key {
		t.Fatalf("audit payload key = %v, want %q (payload=%s)", payload["key"], key, raw)
	}
	if wantVersion > 0 {
		if got, ok := payload["version"].(float64); !ok || int(got) != wantVersion {
			t.Fatalf("audit payload version = %v, want %d (payload=%s)", payload["version"], wantVersion, raw)
		}
	}
	return payload
}

func TestAuditActionConstants(t *testing.T) {
	if auditmodel.ResourceAlertBinding != auditctx.ResourceAlertBinding ||
		auditmodel.ActionAlertBindingCreate != auditctx.ActionAlertBindingCreate ||
		auditmodel.ActionAlertBindingUpdate != auditctx.ActionAlertBindingUpdate ||
		auditmodel.ActionAlertBindingDelete != auditctx.ActionAlertBindingDelete ||
		auditmodel.ActionAlertBindingPublish != auditctx.ActionAlertBindingPublish ||
		auditmodel.ActionAlertBindingRollback != auditctx.ActionAlertBindingRollback {
		t.Fatal("auditctx and audit model alert binding constants differ")
	}
	if auditmodel.ActionAlertBindingCreate != "alert_binding_create" ||
		auditmodel.ActionAlertBindingUpdate != "alert_binding_update" ||
		auditmodel.ActionAlertBindingDelete != "alert_binding_delete" ||
		auditmodel.ActionAlertBindingPublish != "alert_binding_publish" ||
		auditmodel.ActionAlertBindingRollback != "alert_binding_rollback" ||
		auditmodel.ResourceAlertBinding != "alert_binding" {
		t.Fatal("alert binding audit constants mismatch")
	}
}

func jsonEqual(t *testing.T, raw json.RawMessage, want []byte) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatalf("unmarshal raw %s: %v", raw, err)
	}
	if err := json.Unmarshal(want, &b); err != nil {
		t.Fatalf("unmarshal want: %v", err)
	}
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}
