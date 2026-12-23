package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func envFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

// fakeServices stands up a minimal manager (token + snapshots) and CMDB
// (projection batch) pair for run(--once) tests.
type fakeServices struct {
	manager *httptest.Server
	cmdb    *httptest.Server

	mu          sync.Mutex
	devices     []map[string]any
	batchIDs    []string
	dryRuns     []bool
	cmdbStatus  int
	cmdbBody    string
	snapshotHit atomic.Int32
}

func newFakeServices(t *testing.T) *fakeServices {
	t.Helper()
	fs := &fakeServices{
		devices: []map[string]any{{
			"source_id":   "dev-1",
			"revision":    "rev-1",
			"observed_at": "2026-06-01T11:59:00Z",
			"values": map[string]any{
				"name":     "web-01",
				"hostname": "host-01",
				"roles":    []string{"server"},
			},
		}},
	}
	snapshotAt := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	fs.manager = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/aksk/token":
			var req struct {
				AccessKey string `json:"access_key"`
				SecretKey string `json:"secret_key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AccessKey != "ak_test" || req.SecretKey != "sk_test" {
				http.Error(w, "bad credentials", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "tok-1",
				"token_type":   "Bearer",
				"expires_in":   3600,
			})
		case "/api/v1/infra-sync/v1/devices":
			fs.snapshotHit.Add(1)
			if r.Header.Get("Authorization") != "Bearer tok-1" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			fs.mu.Lock()
			devices := fs.devices
			fs.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entity":      "device",
				"snapshot_at": snapshotAt,
				"items":       devices,
				"total":       len(devices),
			})
		case "/api/v1/infra-sync/v1/k8s/clusters", "/api/v1/infra-sync/v1/k8s/nodes":
			if r.Header.Get("Authorization") != "Bearer tok-1" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entity":      "empty",
				"snapshot_at": snapshotAt,
				"items":       []any{},
				"total":       0,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fs.manager.Close)

	fs.cmdb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/cmdb/projection/v1/batches" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			BatchID string `json:"batch_id"`
			DryRun  bool   `json:"dry_run"`
			Items   []any  `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		fs.mu.Lock()
		fs.batchIDs = append(fs.batchIDs, req.BatchID)
		fs.dryRuns = append(fs.dryRuns, req.DryRun)
		status, body := fs.cmdbStatus, fs.cmdbBody
		fs.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"batch_id": req.BatchID,
			"items":    []any{},
			"counts": map[string]int{
				"total":     len(req.Items),
				"applied":   len(req.Items),
				"unchanged": 0,
				"conflict":  0,
				"rejected":  0,
			},
		})
	}))
	t.Cleanup(fs.cmdb.Close)
	return fs
}

func (fs *fakeServices) env() map[string]string {
	return map[string]string{
		"NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL": fs.manager.URL,
		"NEXUS_HILBERT_INFRA_SYNC_CMDB_URL":    fs.cmdb.URL,
		"NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY":  "ak_test",
		"NEXUS_HILBERT_INFRA_SYNC_SECRET_KEY":  "sk_test",
		"NEXUS_HILBERT_INFRA_SYNC_HTTP_ADDR":   "127.0.0.1:0",
	}
}

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--version"}, envFrom(nil), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), serviceName) {
		t.Fatalf("stdout = %q, want service name", stdout.String())
	}
}

func TestRunMissingConfigFailsStartup(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--once"}, envFrom(map[string]string{
		"NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY": "ak_test",
	}), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "SECRET_KEY") {
		t.Fatalf("stderr = %q, want missing secret key error", stderr.String())
	}
}

func TestRunUnknownArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--bogus"}, envFrom(nil), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("exit code = %d, want nonzero", code)
	}
}

func TestRunOnceSuccess(t *testing.T) {
	fs := newFakeServices(t)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--once"}, envFrom(fs.env()), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if hits := fs.snapshotHit.Load(); hits != 1 {
		t.Fatalf("device snapshot hits = %d, want 1", hits)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.batchIDs) != 1 || !strings.HasPrefix(fs.batchIDs[0], "manager-device-0-") {
		t.Fatalf("batch IDs = %v", fs.batchIDs)
	}
	if len(fs.dryRuns) != 1 || fs.dryRuns[0] {
		t.Fatalf("dry runs = %v, want false", fs.dryRuns)
	}
}

func TestRunOnceDryRunFlag(t *testing.T) {
	fs := newFakeServices(t)
	env := fs.env()
	env["NEXUS_HILBERT_INFRA_SYNC_DRY_RUN"] = "true"
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--once"}, envFrom(env), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.dryRuns) != 1 || !fs.dryRuns[0] {
		t.Fatalf("dry runs = %v, want true", fs.dryRuns)
	}
}

func TestRunOnceCMDBErrorExitsNonzero(t *testing.T) {
	fs := newFakeServices(t)
	fs.cmdbStatus = http.StatusInternalServerError
	fs.cmdbBody = "cmdb unavailable"
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--once"}, envFrom(fs.env()), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestRunOnceInvalidIntervalFailsStartup(t *testing.T) {
	fs := newFakeServices(t)
	env := fs.env()
	env["NEXUS_HILBERT_INFRA_SYNC_INTERVAL"] = "0s"
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"--once"}, envFrom(env), &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "INTERVAL") {
		t.Fatalf("stderr = %q, want interval error", stderr.String())
	}
}

func TestRunDaemonStartsHealthAndStopsOnCancel(t *testing.T) {
	fs := newFakeServices(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, envFrom(fs.env()), &stdout, &stderr) }()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && fs.snapshotHit.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if fs.snapshotHit.Load() == 0 {
		t.Fatal("daemon did not run an initial sync")
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("daemon did not stop on context cancellation")
	}
}

func TestHealthHandler(t *testing.T) {
	h := newHealthHandler()
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/healthz", "ok"},
		{"/readyz", "ready"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", tc.path, rec.Code)
		}
		if rec.Body.String() != tc.want {
			t.Errorf("GET %s body = %q, want %q", tc.path, rec.Body.String(), tc.want)
		}
	}
}
