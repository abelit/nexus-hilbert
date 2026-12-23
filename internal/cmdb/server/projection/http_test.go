package projection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const projectionPath = "/v1/cmdb/projection/v1/batches"

type fakeService struct {
	calls  int
	got    cibiz.ProjectionBatchRequest
	res    *cibiz.ProjectionBatchResult
	err    error
	nilRes bool

	statusCalls     int
	statusGotSource string
	statusGotItems  []cibiz.ProjectionStatusQuery
	statusRes       []cibiz.ProjectionStatus
	statusErr       error

	resolveCalls     int
	resolveGotSource string
	resolveGotItems  []cibiz.IdentityResolveQuery
	resolveRes       []cibiz.IdentityResolution
	resolveErr       error

	linkCalls int
	linkGot   cibiz.IdentityLinkInput
	linkRes   *cibiz.IdentityLinkResult
	linkErr   error
}

func (f *fakeService) QueryProjectionStatuses(_ context.Context, source string, items []cibiz.ProjectionStatusQuery) ([]cibiz.ProjectionStatus, error) {
	f.statusCalls++
	f.statusGotSource = source
	f.statusGotItems = items
	if f.statusErr != nil {
		return nil, f.statusErr
	}
	return f.statusRes, nil
}

func (f *fakeService) ResolveExternalIdentities(_ context.Context, source string, items []cibiz.IdentityResolveQuery) ([]cibiz.IdentityResolution, error) {
	f.resolveCalls++
	f.resolveGotSource = source
	f.resolveGotItems = items
	if f.resolveErr != nil {
		return nil, f.resolveErr
	}
	return f.resolveRes, nil
}

func (f *fakeService) LinkExternalIdentity(_ context.Context, in cibiz.IdentityLinkInput) (*cibiz.IdentityLinkResult, error) {
	f.linkCalls++
	f.linkGot = in
	if f.linkErr != nil {
		return nil, f.linkErr
	}
	return f.linkRes, nil
}

func (f *fakeService) ApplyProjectionBatch(_ context.Context, in cibiz.ProjectionBatchRequest) (*cibiz.ProjectionBatchResult, error) {
	f.calls++
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	if f.nilRes {
		return nil, nil
	}
	if f.res != nil {
		return f.res, nil
	}
	return &cibiz.ProjectionBatchResult{
		BatchID:        in.BatchID,
		SourceSystem:   in.SourceSystem,
		SourceRevision: in.SourceRevision,
		DryRun:         in.DryRun,
		Items:          []cibiz.ProjectionItemResult{},
		Counts:         cibiz.ProjectionCounts{},
	}, nil
}

func newRouter(svc Service) chi.Router {
	r := chi.NewRouter()
	NewHandler(svc).Register(r)
	return r
}

func postBatch(t *testing.T, r chi.Router, body string, claims *auth.Claims) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, projectionPath, strings.NewReader(body))
	if claims != nil {
		req = req.WithContext(auth.WithClaims(req.Context(), claims))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

type errorBodyDTO struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func decodeErrorBody(t *testing.T, rec *httptest.ResponseRecorder) errorBodyDTO {
	t.Helper()
	var body errorBodyDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	if body.Error == "" {
		t.Fatalf("error body %q has empty error field", rec.Body.String())
	}
	return body
}

const validBatchBody = `{
  "batch_id": "batch-1",
  "source_system": "cmdb-sync",
  "source_revision": "rev-7",
  "observed_at": "2026-12-22T10:30:00Z",
  "dry_run": false,
  "items": [
    {"item_key": "device:d1", "entity_type": "device", "source_id": "d1", "model": "switch", "values": {"name": "core-1"}}
  ]
}`

func TestApplyBatchRequiresMachineToken(t *testing.T) {
	cases := []struct {
		name   string
		claims *auth.Claims
		body   string
		want   int
	}{
		// Rejected callers send a malformed body on purpose: authentication and
		// the machine-token gate must run before any body parsing.
		{name: "no claims", claims: nil, body: `{not json`, want: http.StatusForbidden},
		{name: "ordinary user", claims: &auth.Claims{UserID: 7, Email: "user@example.com", Role: "admin"}, body: `{not json`, want: http.StatusForbidden},
		{name: "unknown kind", claims: &auth.Claims{UserID: 7, Kind: "service", TokenID: "tok"}, body: `{not json`, want: http.StatusForbidden},
		{name: "machine token", claims: &auth.Claims{Kind: "api", TokenID: "tok_123"}, body: validBatchBody, want: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			rec := postBatch(t, newRouter(svc), tc.body, tc.claims)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == http.StatusForbidden {
				if svc.calls != 0 {
					t.Fatalf("service called %d times for rejected token, want 0", svc.calls)
				}
				if body := decodeErrorBody(t, rec); body.Code != "forbidden" {
					t.Fatalf("code = %q, want %q", body.Code, "forbidden")
				}
				return
			}
			if svc.calls != 1 {
				t.Fatalf("service calls = %d, want 1", svc.calls)
			}
		})
	}
}

func TestApplyBatchDecodesRequestAndReturnsResult(t *testing.T) {
	ciID := model.ID(42)
	svc := &fakeService{res: &cibiz.ProjectionBatchResult{
		BatchID:        "batch-1",
		SourceSystem:   "cmdb-sync",
		SourceRevision: "rev-7",
		DryRun:         true,
		Items: []cibiz.ProjectionItemResult{{
			ItemKey:    "device:d1",
			EntityType: "device",
			SourceID:   "d1",
			Status:     string(cibiz.ProjectionStatusApplied),
			Reason:     "",
			CIID:       &ciID,
			Changes: []cibiz.Change{
				{CIID: 42, TypeID: 9, AttrID: 5, Operate: model.OperateUpdate, Old: "core-0", New: "core-1", IsDynamic: true, RecordID: 77},
				{CIID: 42, TypeID: 9, AttrID: 6, Operate: model.OperateAdd, New: true},
			},
		}},
		Counts: cibiz.ProjectionCounts{Total: 1, Applied: 1},
	}}
	body := `{
  "batch_id": "batch-1",
  "source_system": "cmdb-sync",
  "source_revision": "rev-7",
  "observed_at": "2026-12-22T10:30:00+08:00",
  "dry_run": true,
  "items": [
    {"item_key": "device:d1", "entity_type": "device", "source_id": "d1", "model": "switch", "values": {"name": "core-1", "ports": 24}},
    {"entity_type": "device", "source_id": "d2", "model": "switch", "values": {"name": "core-2"}}
  ]
}`
	claims := &auth.Claims{Kind: "api", TokenID: "tok_abc", Email: "machine@example.com"}
	rec := postBatch(t, newRouter(svc), body, claims)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if svc.calls != 1 {
		t.Fatalf("service calls = %d, want 1", svc.calls)
	}

	got := svc.got
	if got.SourceSystem != "cmdb-sync" {
		t.Fatalf("SourceSystem = %q, want %q", got.SourceSystem, "cmdb-sync")
	}
	if got.BatchID != "batch-1" {
		t.Fatalf("BatchID = %q, want %q", got.BatchID, "batch-1")
	}
	if got.SourceRevision != "rev-7" {
		t.Fatalf("SourceRevision = %q, want %q", got.SourceRevision, "rev-7")
	}
	wantObserved := time.Date(2026, 12, 22, 2, 30, 0, 0, time.UTC)
	if !got.ObservedAt.Equal(wantObserved) {
		t.Fatalf("ObservedAt = %s, want %s", got.ObservedAt, wantObserved)
	}
	if got.ObservedAt.Location() != time.UTC {
		t.Fatalf("ObservedAt location = %s, want UTC", got.ObservedAt.Location())
	}
	if !got.DryRun {
		t.Fatalf("DryRun = false, want true")
	}
	if got.Actor != "tok_abc" {
		t.Fatalf("Actor = %q, want claims.TokenID %q", got.Actor, "tok_abc")
	}
	if len(got.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(got.Items))
	}
	first := got.Items[0]
	if first.ItemKey != "device:d1" || first.EntityType != "device" || first.SourceID != "d1" || first.ModelRef != "switch" {
		t.Fatalf("first item = %+v", first)
	}
	if first.Values["name"] != "core-1" {
		t.Fatalf("first.Values[name] = %#v, want %q", first.Values["name"], "core-1")
	}
	if n, ok := first.Values["ports"].(json.Number); !ok || n.String() != "24" {
		t.Fatalf("first.Values[ports] = %#v, want json.Number(24)", first.Values["ports"])
	}
	second := got.Items[1]
	if second.ItemKey != "" || second.EntityType != "device" || second.SourceID != "d2" || second.ModelRef != "switch" {
		t.Fatalf("second item = %+v", second)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	for _, key := range []string{"batch_id", "source_system", "source_revision", "dry_run", "items", "counts"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("response missing top-level key %q: %s", key, rec.Body.String())
		}
	}
	var itemRaw []map[string]json.RawMessage
	if err := json.Unmarshal(raw["items"], &itemRaw); err != nil || len(itemRaw) != 1 {
		t.Fatalf("items JSON = %s (err %v), want one item", raw["items"], err)
	}
	for _, key := range []string{"item_key", "entity_type", "source_id", "status", "reason", "ci_id", "changes"} {
		if _, ok := itemRaw[0][key]; !ok {
			t.Fatalf("item missing key %q: %s", key, raw["items"])
		}
	}

	// The changes entries are the public change summary, not the internal
	// ledger Change shape: only snake_case attr_id/old/new may appear.
	var changesRaw []map[string]json.RawMessage
	if err := json.Unmarshal(itemRaw[0]["changes"], &changesRaw); err != nil || len(changesRaw) != 2 {
		t.Fatalf("changes JSON = %s (err %v), want two changes", itemRaw[0]["changes"], err)
	}
	wantChangeKeys := [][]string{
		{"attr_id", "old", "new"},
		{"attr_id", "new"},
	}
	for i, chg := range changesRaw {
		if len(chg) != len(wantChangeKeys[i]) {
			t.Fatalf("change[%d] keys = %v, want %v (raw: %s)", i, mapKeys(chg), wantChangeKeys[i], itemRaw[0]["changes"])
		}
		for _, key := range wantChangeKeys[i] {
			if _, ok := chg[key]; !ok {
				t.Fatalf("change[%d] missing key %q: %s", i, key, itemRaw[0]["changes"])
			}
		}
	}
	var firstChange struct {
		AttrID model.ID `json:"attr_id"`
		Old    string   `json:"old"`
		New    string   `json:"new"`
	}
	firstChangeRaw, err := json.Marshal(changesRaw[0])
	if err != nil {
		t.Fatalf("encode first change: %v", err)
	}
	if err := json.Unmarshal(firstChangeRaw, &firstChange); err != nil {
		t.Fatalf("decode first change: %v", err)
	}
	if firstChange.AttrID != 5 || firstChange.Old != "core-0" || firstChange.New != "core-1" {
		t.Fatalf("first change = %+v", firstChange)
	}

	var decoded batchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if decoded.BatchID != "batch-1" || decoded.SourceSystem != "cmdb-sync" ||
		decoded.SourceRevision != "rev-7" || !decoded.DryRun {
		t.Fatalf("decoded header = %+v", decoded)
	}
	if decoded.Counts.Total != 1 || decoded.Counts.Applied != 1 {
		t.Fatalf("decoded counts = %+v", decoded.Counts)
	}
	if len(decoded.Items) != 1 {
		t.Fatalf("decoded items = %d, want 1", len(decoded.Items))
	}
	item := decoded.Items[0]
	if item.ItemKey != "device:d1" || item.Status != string(cibiz.ProjectionStatusApplied) {
		t.Fatalf("decoded item = %+v", item)
	}
	if item.CIID == nil || *item.CIID != ciID {
		t.Fatalf("decoded ci_id = %v, want %d", item.CIID, ciID)
	}
	if len(item.Changes) != 2 {
		t.Fatalf("decoded changes = %+v, want 2", item.Changes)
	}
	if item.Changes[0].AttrID != 5 || item.Changes[0].Old != "core-0" || item.Changes[0].New != "core-1" {
		t.Fatalf("decoded first change = %+v", item.Changes[0])
	}
	if item.Changes[1].AttrID != 6 || item.Changes[1].Old != nil || item.Changes[1].New != true {
		t.Fatalf("decoded second change = %+v", item.Changes[1])
	}
}

func mapKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestApplyBatchFallsBackToEmailForActor(t *testing.T) {
	svc := &fakeService{}
	claims := &auth.Claims{Kind: "api", Email: "connector@example.com"}
	rec := postBatch(t, newRouter(svc), validBatchBody, claims)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if svc.got.Actor != "connector@example.com" {
		t.Fatalf("Actor = %q, want claims.Email %q", svc.got.Actor, "connector@example.com")
	}
}

func TestApplyBatchRejectsMalformedBody(t *testing.T) {
	oversized := `{"batch_id":"batch-1","source_system":"cmdb-sync","observed_at":"2026-12-22T10:00:00Z","items":[],"pad":"` +
		strings.Repeat("a", 4<<20) + `"}`
	cases := []struct {
		name string
		body string
	}{
		{name: "invalid JSON", body: `{"batch_id":`},
		{name: "bad observed_at", body: `{"batch_id":"batch-1","source_system":"cmdb-sync","observed_at":"2026-12-22 10:30:00","items":[]}`},
		{name: "missing observed_at", body: `{"batch_id":"batch-1","source_system":"cmdb-sync","items":[]}`},
		{name: "trailing garbage", body: validBatchBody + `{"extra":true}`},
		{
			name: "unknown top-level field",
			body: `{"batch_id":"batch-1","source_system":"cmdb-sync","observed_at":"2026-12-22T10:00:00Z","dryRun":true,"items":[]}`,
		},
		{
			name: "unknown item field",
			body: `{"batch_id":"batch-1","source_system":"cmdb-sync","observed_at":"2026-12-22T10:00:00Z","items":[{"item_key":"device:d1","entity_type":"device","source_id":"d1","model":"switch","hostname":"core-1"}]}`,
		},
		{name: "oversized body", body: oversized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			claims := &auth.Claims{Kind: "api", TokenID: "tok_abc"}
			rec := postBatch(t, newRouter(svc), tc.body, claims)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if svc.calls != 0 {
				t.Fatalf("service called %d times, want 0", svc.calls)
			}
			if body := decodeErrorBody(t, rec); body.Code != "invalid" {
				t.Fatalf("code = %q, want %q", body.Code, "invalid")
			}
		})
	}
}

func TestApplyBatchMapsNilResultToInternalError(t *testing.T) {
	svc := &fakeService{nilRes: true}
	claims := &auth.Claims{Kind: "api", TokenID: "tok_abc"}
	rec := postBatch(t, newRouter(svc), validBatchBody, claims)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	if body := decodeErrorBody(t, rec); body.Code != "internal" {
		t.Fatalf("code = %q, want %q", body.Code, "internal")
	}
}

func TestApplyBatchMapsDomainErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
		code string
	}{
		{
			name: "conflict",
			err:  fmt.Errorf("%w: batch exists", errs.ErrConflict),
			want: http.StatusConflict,
			code: "conflict",
		},
		{
			name: "biz batch conflict",
			err:  fmt.Errorf("%w: batch %q belongs to another source", cibiz.ErrProjectionBatchConflict, "batch-1"),
			want: http.StatusConflict,
			code: "conflict",
		},
		{
			name: "invalid",
			err:  fmt.Errorf("%w: source_system is required", errs.ErrInvalid),
			want: http.StatusBadRequest,
			code: "invalid",
		},
		{
			name: "unexpected",
			err:  errors.New("database unavailable"),
			want: http.StatusInternalServerError,
			code: "internal",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{err: tc.err}
			claims := &auth.Claims{Kind: "api", TokenID: "tok_abc"}
			rec := postBatch(t, newRouter(svc), validBatchBody, claims)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
			if svc.calls != 1 {
				t.Fatalf("service calls = %d, want 1", svc.calls)
			}
			if body := decodeErrorBody(t, rec); body.Code != tc.code {
				t.Fatalf("code = %q, want %q", body.Code, tc.code)
			}
		})
	}
}

func TestQueryStatusesReturnsIdentityStateAndRejectsUnknownFields(t *testing.T) {
	ciID := int32(42)
	observed := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	projected := observed.Add(time.Minute)
	svc := &fakeService{statusRes: []cibiz.ProjectionStatus{{
		EntityType: "device", SourceID: "s1", State: "synced", CIID: &ciID,
		Reason: "", BatchID: "b1", IdentityState: "active",
		ObservedAt: &observed, ProjectedAt: &projected,
	}}}
	r := newRouter(svc)
	req := httptest.NewRequest(http.MethodPost, "/v1/cmdb/projection/v1/statuses",
		strings.NewReader(`{"source_system":"manager","items":[{"entity_type":"device","source_id":"s1"}]}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var out statusesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 1 || out.Items[0].State != "synced" || out.Items[0].CIID == nil || *out.Items[0].CIID != 42 || out.Items[0].ProjectedAt == "" {
		t.Fatalf("response = %+v", out)
	}
	if svc.statusGotSource != "manager" || len(svc.statusGotItems) != 1 || svc.statusGotItems[0].SourceID != "s1" {
		t.Fatalf("service input = %q %+v", svc.statusGotSource, svc.statusGotItems)
	}

	// Unknown fields must be rejected rather than silently ignored.
	bad := httptest.NewRequest(http.MethodPost, "/v1/cmdb/projection/v1/statuses",
		strings.NewReader(`{"source_system":"manager","items":[],"unexpected":true}`))
	badRec := httptest.NewRecorder()
	r.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", badRec.Code)
	}
}

func TestResolveIdentitiesReturnsDeterministicStatus(t *testing.T) {
	ciID := model.ID(42)
	conf := 1.0
	observed := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	svc := &fakeService{resolveRes: []cibiz.IdentityResolution{{
		SourceSystem: "vcenter", EntityType: "vm", SourceID: "s1",
		Status: cibiz.IdentityResolutionMatched, CIID: &ciID,
		CanonicalKey: "vcenter:vm:s1", Confidence: &conf,
		EvidenceSource: cibiz.IdentityEvidenceSource, IdentityState: "active",
		ObservedAt: &observed,
	}}}
	r := newRouter(svc)
	req := httptest.NewRequest(http.MethodPost, "/v1/cmdb/identities/resolve",
		strings.NewReader(`{"source_system":"vcenter","items":[{"entity_type":"vm","source_id":"s1"}]}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var out resolveIdentitiesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Items) != 1 || out.Items[0].Status != cibiz.IdentityResolutionMatched ||
		out.Items[0].CIID == nil || *out.Items[0].CIID != 42 ||
		out.Items[0].Confidence == nil || *out.Items[0].Confidence != 1 ||
		out.Items[0].ObservedAt == "" || out.Items[0].EvidenceSource != cibiz.IdentityEvidenceSource {
		t.Fatalf("response = %+v", out)
	}
	if svc.resolveGotSource != "vcenter" || len(svc.resolveGotItems) != 1 || svc.resolveGotItems[0].SourceID != "s1" {
		t.Fatalf("service input = %q %+v", svc.resolveGotSource, svc.resolveGotItems)
	}

	bad := httptest.NewRequest(http.MethodPost, "/v1/cmdb/identities/resolve",
		strings.NewReader(`{"source_system":"vcenter","items":[],"unexpected":true}`))
	badRec := httptest.NewRecorder()
	r.ServeHTTP(badRec, bad)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", badRec.Code)
	}
}

func TestLinkIdentityRequiresAdminAndForwards(t *testing.T) {
	svc := &fakeService{linkRes: &cibiz.IdentityLinkResult{CIID: 42, Created: true, IdentityState: "active"}}
	r := newRouter(svc)
	body := `{"source_system":"manager","entity_type":"topology_node","source_id":"7","ci_id":42,"identity_kind":"topology_node"}`
	cases := []struct {
		name   string
		claims *auth.Claims
		want   int
	}{
		{"missing claims", nil, http.StatusForbidden},
		{"ordinary user", &auth.Claims{UserID: 7, Role: "user"}, http.StatusForbidden},
		{"machine token", &auth.Claims{Kind: "api", TokenID: "tok"}, http.StatusForbidden},
		{"admin", &auth.Claims{UserID: 1, Role: "admin"}, http.StatusOK},
		{"superuser", &auth.Claims{UserID: 1, IsSuperuser: true}, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc.linkCalls = 0
			req := httptest.NewRequest(http.MethodPost, "/v1/cmdb/identities/link", strings.NewReader(body))
			if tc.claims != nil {
				req = req.WithContext(auth.WithClaims(req.Context(), tc.claims))
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == http.StatusOK {
				if svc.linkCalls != 1 || svc.linkGot.SourceSystem != "manager" || svc.linkGot.EntityType != "topology_node" || svc.linkGot.SourceID != "7" || svc.linkGot.CIID != 42 {
					t.Fatalf("forwarded = %d %+v", svc.linkCalls, svc.linkGot)
				}
			} else if svc.linkCalls != 0 {
				t.Fatalf("rejected request called service %d times", svc.linkCalls)
			}
		})
	}
}
