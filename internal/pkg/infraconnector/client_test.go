package infraconnector

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testConfig(managerURL, cmdbURL string) Config {
	return Config{
		ManagerURL:      managerURL,
		CMDBURL:         cmdbURL,
		AccessKey:       "ak_test",
		SecretKey:       "sk_test_secret",
		Interval:        time.Second,
		HTTPTimeout:     5 * time.Second,
		BatchSize:       200,
		DryRun:          false,
		SourceSystem:    "manager",
		DeviceModel:     "host",
		K8sClusterModel: "k8s_cluster",
		K8sNodeModel:    "k8s_node",
		HTTPAddr:        ":0",
	}
}

// newTokenServer serves the manager AK/SK exchange endpoint, issuing tokens in
// order (repeating the last one if exhausted) for expiresIn seconds.
func newTokenServer(t *testing.T, tokens []string, expiresIn int64) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var exchanges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != tokenPath {
			http.NotFound(w, r)
			return
		}
		var req exchangeRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode exchange request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.AccessKey != "ak_test" || req.SecretKey != "sk_test_secret" {
			t.Errorf("exchange credentials = %q/%q", req.AccessKey, req.SecretKey)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		n := int(exchanges.Add(1))
		idx := n - 1
		if idx >= len(tokens) {
			idx = len(tokens) - 1
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(exchangeResponse{
			AccessToken: tokens[idx],
			TokenType:   "Bearer",
			ExpiresIn:   expiresIn,
		})
	}))
	t.Cleanup(srv.Close)
	return srv, &exchanges
}

func TestTokenSourceCachesAndRefreshes(t *testing.T) {
	tokenSrv, exchanges := newTokenServer(t, []string{"tok-1", "tok-2"}, 120)
	client := NewClient(testConfig(tokenSrv.URL, tokenSrv.URL))
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	client.tokens.now = func() time.Time { return now }

	got, err := client.tokens.Token(context.Background())
	if err != nil {
		t.Fatalf("Token() error = %v", err)
	}
	if got != "tok-1" {
		t.Fatalf("Token() = %q, want tok-1", got)
	}
	if n := exchanges.Load(); n != 1 {
		t.Fatalf("exchanges = %d, want 1", n)
	}

	// Still cached: 120s expiry minus 60s skew leaves 60s of validity.
	now = now.Add(59 * time.Second)
	got, err = client.tokens.Token(context.Background())
	if err != nil {
		t.Fatalf("Token() cached error = %v", err)
	}
	if got != "tok-1" || exchanges.Load() != 1 {
		t.Fatalf("cached Token() = %q exchanges=%d, want tok-1/1", got, exchanges.Load())
	}

	// Past expires_in - 60s, the next call exchanges again.
	now = now.Add(2 * time.Second)
	got, err = client.tokens.Token(context.Background())
	if err != nil {
		t.Fatalf("Token() refresh error = %v", err)
	}
	if got != "tok-2" || exchanges.Load() != 2 {
		t.Fatalf("refreshed Token() = %q exchanges=%d, want tok-2/2", got, exchanges.Load())
	}
}

func TestTokenSourceConcurrentCallersExchangeOnce(t *testing.T) {
	var exchanges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(exchangeResponse{AccessToken: "tok-shared", TokenType: "Bearer", ExpiresIn: 3600})
	}))
	defer srv.Close()

	client := NewClient(testConfig(srv.URL, srv.URL))
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := client.tokens.Token(context.Background())
			if err != nil {
				errs <- err
				return
			}
			if tok != "tok-shared" {
				errs <- fmt.Errorf("token = %q", tok)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Token() error = %v", err)
	}
	if n := exchanges.Load(); n != 1 {
		t.Fatalf("exchanges = %d, want 1", n)
	}
}

func TestTokenExchangeErrorDoesNotLeakSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
	}))
	defer srv.Close()
	client := NewClient(testConfig(srv.URL, srv.URL))

	_, err := client.tokens.Token(context.Background())
	if err == nil {
		t.Fatal("Token() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "invalid credentials") {
		t.Fatalf("error = %q, want status and bounded body", err)
	}
	if strings.Contains(err.Error(), "sk_test_secret") || strings.Contains(err.Error(), "ak_test") {
		t.Fatalf("error leaked credentials: %q", err)
	}
}

func TestClientRefreshesTokenOn401(t *testing.T) {
	tokenSrv, exchanges := newTokenServer(t, []string{"tok-stale", "tok-fresh"}, 3600)
	var gotAuth []string
	snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		gotAuth = append(gotAuth, auth)
		if auth != "Bearer tok-fresh" {
			http.Error(w, "token expired", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != devicesSnapshotPath {
			http.NotFound(w, r)
			return
		}
		snapshotAt := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		_ = json.NewEncoder(w).Encode(snapshotPageResponse{
			Entity:     EntityDevice,
			SnapshotAt: snapshotAt,
			Total:      1,
			Items: []SnapshotItem{{
				SourceID:   "dev-1",
				Revision:   "r1",
				ObservedAt: snapshotAt,
				Values:     map[string]any{"hostname": "web-01"},
			}},
		})
	}))
	defer snapshotSrv.Close()

	cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
	// Token exchange must hit the token server, not the snapshot server.
	cfg.ManagerURL = snapshotSrv.URL
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	snap, err := client.SnapshotDevices(context.Background())
	if err != nil {
		t.Fatalf("SnapshotDevices() error = %v", err)
	}
	if len(snap.Items) != 1 || snap.Items[0].SourceID != "dev-1" {
		t.Fatalf("snapshot items = %+v", snap.Items)
	}
	if n := exchanges.Load(); n != 2 {
		t.Fatalf("exchanges = %d, want 2", n)
	}
	if len(gotAuth) != 2 || gotAuth[0] != "Bearer tok-stale" || gotAuth[1] != "Bearer tok-fresh" {
		t.Fatalf("Authorization headers = %v", gotAuth)
	}
}

func TestSnapshotPagination(t *testing.T) {
	tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
	firstAt := time.Date(2026, 6, 1, 12, 0, 0, 123000000, time.UTC)
	secondAt := firstAt.Add(time.Minute)
	var requests []string
	var mu sync.Mutex
	snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != devicesSnapshotPath {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		requests = append(requests, r.URL.RawQuery)
		mu.Unlock()

		limit := r.URL.Query().Get("limit")
		if limit != "100" {
			t.Errorf("limit = %q, want 100", limit)
		}
		switch r.URL.Query().Get("cursor") {
		case "":
			_ = json.NewEncoder(w).Encode(snapshotPageResponse{
				Entity:     EntityDevice,
				SnapshotAt: firstAt,
				NextCursor: "cursor-2",
				Total:      3,
				Items: []SnapshotItem{
					{SourceID: "dev-1", ObservedAt: firstAt, Values: map[string]any{"cpu_count": 8, "mem_total_bytes": int64(17_179_869_184)}},
					{SourceID: "dev-2", ObservedAt: firstAt, Values: map[string]any{"hostname": "web-02"}},
				},
			})
		case "cursor-2":
			_ = json.NewEncoder(w).Encode(snapshotPageResponse{
				Entity:     EntityDevice,
				SnapshotAt: secondAt,
				Total:      3,
				Items: []SnapshotItem{
					{SourceID: "dev-3", ObservedAt: secondAt, Deleted: true},
				},
			})
		default:
			t.Errorf("unexpected cursor %q", r.URL.Query().Get("cursor"))
			http.Error(w, "bad cursor", http.StatusBadRequest)
		}
	}))
	defer snapshotSrv.Close()

	cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	snap, err := client.SnapshotDevices(context.Background())
	if err != nil {
		t.Fatalf("SnapshotDevices() error = %v", err)
	}
	if len(snap.Items) != 3 || snap.Total != 3 || snap.TotalSeen != 3 {
		t.Fatalf("snapshot = items %d total %d seen %d", len(snap.Items), snap.Total, snap.TotalSeen)
	}
	if snap.Entity != EntityDevice {
		t.Errorf("Entity = %q", snap.Entity)
	}
	if !snap.SnapshotAt.Equal(firstAt) || snap.SnapshotAt.Location() != time.UTC {
		t.Errorf("SnapshotAt = %v, want first page %v UTC", snap.SnapshotAt, firstAt)
	}
	if !snap.Items[2].Deleted {
		t.Error("third item should be deleted")
	}
	// Numeric values are preserved exactly via UseNumber.
	if got := fmt.Sprint(snap.Items[0].Values["cpu_count"]); got != "8" {
		t.Errorf("cpu_count = %q, want 8", got)
	}
	if got := fmt.Sprint(snap.Items[0].Values["mem_total_bytes"]); got != "17179869184" {
		t.Errorf("mem_total_bytes = %q, want 17179869184", got)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %v, want 2", requests)
	}
	if !strings.Contains(requests[1], "cursor=cursor-2") {
		t.Errorf("second request query = %q, want cursor", requests[1])
	}
}

func TestSnapshotEntityPaths(t *testing.T) {
	tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
	var paths []string
	snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		entity := map[string]string{
			devicesSnapshotPath:  EntityDevice,
			clustersSnapshotPath: EntityK8sCluster,
			nodesSnapshotPath:    EntityK8sNode,
		}[r.URL.Path]
		_ = json.NewEncoder(w).Encode(snapshotPageResponse{
			Entity:     entity,
			SnapshotAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			Total:      0,
			Items:      []SnapshotItem{},
		})
	}))
	defer snapshotSrv.Close()

	cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	if _, err := client.SnapshotDevices(context.Background()); err != nil {
		t.Fatalf("SnapshotDevices() error = %v", err)
	}
	if _, err := client.SnapshotK8sClusters(context.Background()); err != nil {
		t.Fatalf("SnapshotK8sClusters() error = %v", err)
	}
	if _, err := client.SnapshotK8sNodes(context.Background()); err != nil {
		t.Fatalf("SnapshotK8sNodes() error = %v", err)
	}
	want := []string{devicesSnapshotPath, clustersSnapshotPath, nodesSnapshotPath}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", paths, want)
	}
}

func TestSnapshotRejectsRepeatedCursor(t *testing.T) {
	tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
	snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(snapshotPageResponse{
			Entity:     EntityDevice,
			SnapshotAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
			NextCursor: "loop",
			Total:      1,
		})
	}))
	defer snapshotSrv.Close()

	cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	_, err := client.SnapshotDevices(context.Background())
	if err == nil || !strings.Contains(err.Error(), "next_cursor repeated") {
		t.Fatalf("SnapshotDevices() error = %v, want repeated cursor error", err)
	}
}

func TestSnapshotErrorStatusAndBodyLimit(t *testing.T) {
	t.Run("status error", func(t *testing.T) {
		tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
		snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "manager exploded", http.StatusInternalServerError)
		}))
		defer snapshotSrv.Close()
		cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
		client := NewClient(cfg)
		client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

		_, err := client.SnapshotDevices(context.Background())
		if err == nil {
			t.Fatal("SnapshotDevices() error = nil, want error")
		}
		if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "manager exploded") {
			t.Fatalf("error = %q, want status and body", err)
		}
		if strings.Contains(err.Error(), "tok-1") {
			t.Fatalf("error leaked token: %q", err)
		}
	})

	t.Run("body limit", func(t *testing.T) {
		tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
		snapshotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("a", maxResponseBodyBytes+1))
		}))
		defer snapshotSrv.Close()
		cfg := testConfig(snapshotSrv.URL, snapshotSrv.URL)
		client := NewClient(cfg)
		client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

		_, err := client.SnapshotDevices(context.Background())
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("SnapshotDevices() error = %v, want body limit error", err)
		}
	})
}

func TestApplyProjectionBatch(t *testing.T) {
	tokenSrv, _ := newTokenServer(t, []string{"tok-1"}, 3600)
	observedAt := time.Date(2026, 6, 1, 12, 0, 0, 123456789, time.UTC)

	var got batchRequestCapture
	var rawBody []byte
	cmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != projectionBatchesPath {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		rawBody, _ = io.ReadAll(r.Body)
		_ = json.Unmarshal(rawBody, &got)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"batch_id":        "manager-device-0-deadbeef",
			"source_system":   "manager",
			"source_revision": "abc",
			"dry_run":         true,
			"items": []map[string]any{{
				"item_key":    "device:dev-1",
				"entity_type": "device",
				"source_id":   "dev-1",
				"status":      "applied",
				"reason":      "",
				"ci_id":       42,
				"changes":     []map[string]any{{"attr_id": 7, "old": "a", "new": "b"}},
			}},
			"counts": map[string]int{"total": 1, "applied": 1, "unchanged": 0, "conflict": 0, "rejected": 0},
		})
	}))
	defer cmdbSrv.Close()

	cfg := testConfig(tokenSrv.URL, cmdbSrv.URL)
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	req := BatchRequest{
		BatchID:        "manager-device-0-deadbeef",
		SourceSystem:   "manager",
		SourceRevision: "abc",
		ObservedAt:     observedAt,
		DryRun:         true,
		Items: []BatchItem{{
			ItemKey:    "device:dev-1",
			EntityType: EntityDevice,
			SourceID:   "dev-1",
			Model:      "host",
			Values:     map[string]any{"hostname": "web-01", "cpu_count": 4},
		}},
	}
	res, err := client.ApplyProjectionBatch(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyProjectionBatch() error = %v", err)
	}
	if res.Counts.Applied != 1 || res.Counts.Total != 1 || res.Counts.Rejected != 0 {
		t.Fatalf("counts = %+v", res.Counts)
	}
	if len(res.Items) != 1 || res.Items[0].Status != "applied" || res.Items[0].CIID == nil || *res.Items[0].CIID != 42 {
		t.Fatalf("items = %+v", res.Items)
	}

	// Verify the wire shape uses snake_case fields and RFC3339Nano observed_at.
	if got.BatchID != req.BatchID || got.SourceSystem != "manager" || got.SourceRevision != "abc" || !got.DryRun {
		t.Fatalf("wire request = %+v", got)
	}
	wantObserved := observedAt.Format(time.RFC3339Nano)
	if got.ObservedAt != wantObserved {
		t.Errorf("observed_at = %q, want %q", got.ObservedAt, wantObserved)
	}
	if len(got.Items) != 1 || got.Items[0].ItemKey != "device:dev-1" || got.Items[0].EntityType != "device" ||
		got.Items[0].SourceID != "dev-1" || got.Items[0].Model != "host" {
		t.Fatalf("wire items = %+v", got.Items)
	}
	if got.Items[0].Values["hostname"] != "web-01" {
		t.Fatalf("wire values = %+v", got.Items[0].Values)
	}
}

type batchRequestCapture struct {
	BatchID        string `json:"batch_id"`
	SourceSystem   string `json:"source_system"`
	SourceRevision string `json:"source_revision"`
	ObservedAt     string `json:"observed_at"`
	DryRun         bool   `json:"dry_run"`
	Items          []struct {
		ItemKey    string         `json:"item_key"`
		EntityType string         `json:"entity_type"`
		SourceID   string         `json:"source_id"`
		Model      string         `json:"model"`
		Values     map[string]any `json:"values"`
	} `json:"items"`
}

func TestApplyProjectionBatchErrorStatus(t *testing.T) {
	tokenSrv, _ := newTokenServer(t, []string{"tok-secret-value"}, 3600)
	cmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "cmdb overloaded", http.StatusServiceUnavailable)
	}))
	defer cmdbSrv.Close()

	cfg := testConfig(tokenSrv.URL, cmdbSrv.URL)
	client := NewClient(cfg)
	client.tokens = newTokenSource(tokenSrv.URL, cfg.AccessKey, cfg.SecretKey, client.httpClient, time.Now)

	_, err := client.ApplyProjectionBatch(context.Background(), BatchRequest{
		BatchID:        "b1",
		SourceSystem:   "manager",
		SourceRevision: "rev",
		ObservedAt:     time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
		Items:          []BatchItem{},
	})
	if err == nil {
		t.Fatal("ApplyProjectionBatch() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "cmdb overloaded") {
		t.Fatalf("error = %q, want status and body", err)
	}
	if strings.Contains(err.Error(), "tok-secret-value") {
		t.Fatalf("error leaked token: %q", err)
	}
}
