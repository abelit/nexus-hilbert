package infrasync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	devicesPath  = "/v1/infra-sync/v1/devices"
	clustersPath = "/v1/infra-sync/v1/k8s/clusters"
	nodesPath    = "/v1/infra-sync/v1/k8s/nodes"
)

type fakeService struct {
	calls  []string
	cursor uint64
	limit  int
	page   *infrasyncbiz.SnapshotPage
	err    error
}

func (f *fakeService) record(kind string, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error) {
	f.calls = append(f.calls, kind)
	f.cursor, f.limit = cursor, limit
	if f.err != nil {
		return nil, f.err
	}
	return f.page, nil
}

func (f *fakeService) SnapshotDevices(_ context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error) {
	return f.record("devices", cursor, limit)
}

func (f *fakeService) SnapshotNetworkDevices(_ context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error) {
	return f.record("network_devices", cursor, limit)
}

func (f *fakeService) SnapshotK8sClusters(_ context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error) {
	return f.record("clusters", cursor, limit)
}

func (f *fakeService) SnapshotK8sNodes(_ context.Context, cursor uint64, limit int) (*infrasyncbiz.SnapshotPage, error) {
	return f.record("nodes", cursor, limit)
}

func newRouter(svc Service) chi.Router {
	r := chi.NewRouter()
	NewHandler(svc).RegisterProtected(r)
	return r
}

func get(t *testing.T, r chi.Router, target string, claims *auth.Claims) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if claims != nil {
		req = req.WithContext(auth.WithClaims(req.Context(), claims))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

type errorDTO struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorDTO {
	t.Helper()
	var body errorDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestSnapshotRequiresMachineToken(t *testing.T) {
	cases := []struct {
		name   string
		claims *auth.Claims
	}{
		{name: "no claims", claims: nil},
		{name: "ordinary user", claims: &auth.Claims{UserID: 7, Email: "user@example.com", Role: "admin"}},
		{name: "unknown kind", claims: &auth.Claims{UserID: 7, Kind: "service", TokenID: "tok"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{}
			// Malformed query proves the machine gate runs before parsing.
			rec := get(t, newRouter(svc), devicesPath+"?limit=bad", tc.claims)
			if rec.Code != 403 {
				t.Fatalf("status = %d, want 403 (body: %s)", rec.Code, rec.Body.String())
			}
			if len(svc.calls) != 0 {
				t.Fatalf("service called %v for rejected token", svc.calls)
			}
			if body := decodeError(t, rec); body.Code != "forbidden" {
				t.Fatalf("code = %q, want forbidden", body.Code)
			}
		})
	}

	svc := &fakeService{page: &infrasyncbiz.SnapshotPage{Entity: "device"}}
	rec := get(t, newRouter(svc), devicesPath, &auth.Claims{Kind: "api", TokenID: "tok_1", Scopes: []string{"infra-sync:read"}})
	if rec.Code != 200 {
		t.Fatalf("machine status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if len(svc.calls) != 1 || svc.calls[0] != "devices" {
		t.Fatalf("calls = %v", svc.calls)
	}
}

func TestSnapshotQueryParsingAndValidation(t *testing.T) {
	machine := &auth.Claims{Kind: "api", TokenID: "tok_1"}
	valid := []struct {
		query      string
		wantCursor uint64
		wantLimit  int
	}{
		{"", 0, infrasyncbiz.DefaultSnapshotLimit},
		{"?cursor=42&limit=10", 42, 10},
		{"?cursor=0&limit=500", 0, 500},
		{"?limit=1", 0, 1},
	}
	for _, tc := range valid {
		svc := &fakeService{page: &infrasyncbiz.SnapshotPage{Entity: "device"}}
		rec := get(t, newRouter(svc), devicesPath+tc.query, machine)
		if rec.Code != 200 {
			t.Fatalf("query %q status = %d, body %s", tc.query, rec.Code, rec.Body.String())
		}
		if svc.cursor != tc.wantCursor || svc.limit != tc.wantLimit {
			t.Fatalf("query %q -> cursor %d limit %d, want %d %d", tc.query, svc.cursor, svc.limit, tc.wantCursor, tc.wantLimit)
		}
	}

	invalid := []string{
		"?cursor=-1",
		"?cursor=abc",
		"?cursor=1.5",
		"?cursor=18446744073709551616",
		"?limit=0",
		"?limit=-1",
		"?limit=501",
		"?limit=abc",
		"?cursor=1&limit=0",
	}
	for _, query := range invalid {
		svc := &fakeService{page: &infrasyncbiz.SnapshotPage{Entity: "device"}}
		rec := get(t, newRouter(svc), devicesPath+query, machine)
		if rec.Code != 400 {
			t.Fatalf("query %q status = %d, want 400 (body: %s)", query, rec.Code, rec.Body.String())
		}
		if len(svc.calls) != 0 {
			t.Fatalf("query %q called service %v", query, svc.calls)
		}
		if body := decodeError(t, rec); body.Code != "invalid" {
			t.Fatalf("query %q code = %q, want invalid", query, body.Code)
		}
	}
}

func TestSnapshotResponseShapeAndUTCTimestamps(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	snapshotAt := time.Date(2026, 12, 23, 12, 0, 0, 500, loc)
	observed := time.Date(2026, 12, 22, 10, 30, 0, 123456789, loc)
	deletedAt := time.Date(2026, 12, 22, 11, 0, 0, 987654321, loc)
	page := &infrasyncbiz.SnapshotPage{
		Entity:     infrasyncbiz.EntityDevice,
		SnapshotAt: snapshotAt,
		Total:      2,
		NextCursor: "9",
		Items: []infrasyncbiz.SnapshotItem{
			{
				SourceID:   "abc",
				Revision:   "2026-12-22T02:30:00.123456789Z",
				ObservedAt: observed,
				Values:     map[string]any{"hostname": "h1", "roles": []string{}},
			},
			{
				SourceID:   "def",
				Revision:   "2026-12-22T03:00:00.987654321Z",
				ObservedAt: deletedAt,
				Deleted:    true,
				DeletedAt:  &deletedAt,
				Values:     map[string]any{"hostname": "h2"},
			},
		},
	}
	svc := &fakeService{page: page}
	rec := get(t, newRouter(svc), devicesPath, &auth.Claims{Kind: "api", TokenID: "tok"})
	if rec.Code != 200 {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var raw struct {
		Entity     string            `json:"entity"`
		SnapshotAt string            `json:"snapshot_at"`
		Items      []json.RawMessage `json:"items"`
		NextCursor string            `json:"next_cursor"`
		Total      int64             `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode response: %v (%s)", err, rec.Body.String())
	}
	if raw.Entity != "device" || raw.SnapshotAt != "2026-12-23T04:00:00.0000005Z" || raw.Total != 2 || raw.NextCursor != "9" {
		t.Fatalf("response = %+v", raw)
	}
	if len(raw.Items) != 2 {
		t.Fatalf("items = %d", len(raw.Items))
	}
	var live map[string]any
	if err := json.Unmarshal(raw.Items[0], &live); err != nil {
		t.Fatal(err)
	}
	if live["source_id"] != "abc" || live["observed_at"] != "2026-12-22T02:30:00.123456789Z" || live["deleted"] != false {
		t.Fatalf("live item = %#v", live)
	}
	if _, ok := live["deleted_at"]; ok {
		t.Fatalf("live item must omit deleted_at: %#v", live)
	}
	for _, key := range []string{"source_id", "revision", "observed_at", "deleted", "values"} {
		if _, ok := live[key]; !ok {
			t.Fatalf("live item missing %q: %#v", key, live)
		}
	}
	var deleted map[string]any
	if err := json.Unmarshal(raw.Items[1], &deleted); err != nil {
		t.Fatal(err)
	}
	if deleted["deleted"] != true || deleted["deleted_at"] != "2026-12-22T03:00:00.987654321Z" {
		t.Fatalf("deleted item = %#v", deleted)
	}
}

func TestSnapshotResponseOmitsEmptyNextCursorAndReturnsEmptyItemsArray(t *testing.T) {
	page := &infrasyncbiz.SnapshotPage{
		Entity:     infrasyncbiz.EntityK8sNode,
		SnapshotAt: time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
		Total:      0,
	}
	svc := &fakeService{page: page}
	rec := get(t, newRouter(svc), nodesPath, &auth.Claims{Kind: "api"})
	if rec.Code != 200 {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "next_cursor") {
		t.Fatalf("empty next_cursor must be omitted: %s", body)
	}
	if !strings.Contains(body, `"items":[]`) {
		t.Fatalf("items must be an empty array: %s", body)
	}
}

func TestSnapshotRoutesUseMatchingServiceMethod(t *testing.T) {
	for _, tc := range []struct {
		path string
		call string
	}{
		{devicesPath, "devices"},
		{clustersPath, "clusters"},
		{nodesPath, "nodes"},
	} {
		svc := &fakeService{page: &infrasyncbiz.SnapshotPage{Entity: tc.call}}
		rec := get(t, newRouter(svc), tc.path, &auth.Claims{Kind: "api"})
		if rec.Code != 200 {
			t.Fatalf("%s status = %d, body %s", tc.path, rec.Code, rec.Body.String())
		}
		if len(svc.calls) != 1 || svc.calls[0] != tc.call {
			t.Fatalf("%s calls = %v, want %s", tc.path, svc.calls, tc.call)
		}
	}
}

func TestSnapshotMapsServiceErrors(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		status   int
		code     string
		contains string
	}{
		{name: "invalid", err: errs.ErrInvalid, status: 400, code: "invalid"},
		{name: "forbidden", err: errs.ErrForbidden, status: 403, code: "forbidden"},
		{name: "not found", err: errs.ErrNotFound, status: 404, code: "not_found"},
		{name: "conflict", err: errs.ErrConflict, status: 409, code: "conflict"},
		{name: "internal", err: errors.New("dsn password leaked"), status: 500, code: "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeService{err: tc.err}
			rec := get(t, newRouter(svc), clustersPath, &auth.Claims{Kind: "api"})
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.status, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Code != tc.code {
				t.Fatalf("code = %q, want %q", body.Code, tc.code)
			}
			if tc.status == 500 {
				if strings.Contains(body.Error, "dsn password") || body.Error != "internal server error" {
					t.Fatalf("internal error leaked details: %q", body.Error)
				}
			} else if body.Error == "" {
				t.Fatal("expected error message")
			}
		})
	}
}

func TestSnapshotNilPageReturnsInternalError(t *testing.T) {
	svc := &fakeService{page: nil}
	rec := get(t, newRouter(svc), devicesPath, &auth.Claims{Kind: "api"})
	if rec.Code != 500 {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if body := decodeError(t, rec); body.Code != "internal" {
		t.Fatalf("code = %q", body.Code)
	}
}
