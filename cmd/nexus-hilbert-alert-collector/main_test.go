package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCollectorDryRunValidatesAndPrintsPayload(t *testing.T) {
	input := `{"case_id":9,"check_type":"availability_probe","status":"passed","summary":"probe ok","observed_at":"2026-12-31T06:00:00Z"}` + "\n"
	var stdout, stderr bytes.Buffer
	code := run([]string{"-dry-run", "-input", "-"}, strings.NewReader(input), &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	require.Contains(t, stdout.String(), `"check_type":"availability_probe"`)
	require.NotContains(t, stdout.String(), `"case_id"`)
	require.Contains(t, stdout.String(), "processed=1 succeeded=1 failed=0")
}

func TestCollectorPostsWithAuthIdempotencyAndRetriesTransientFailure(t *testing.T) {
	var calls atomic.Int32
	var gotAuth, gotKey, gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("Idempotency-Key")
		gotPath = r.URL.Path
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		if n == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()

	input := `{"case_id":9,"check_type":"key_metric","status":"passed","error_rate":0.01,"latency_ms":120,"source":"synthetic_txn","observed_at":"2026-12-31T06:00:00Z"}` + "\n"
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-manager-url", server.URL, "-token", "test-token", "-input", "-", "-retry-delay", "1ms",
	}, strings.NewReader(input), &stdout, &stderr)
	require.Equal(t, 0, code, stderr.String())
	require.Equal(t, int32(2), calls.Load())
	require.Equal(t, "Bearer test-token", gotAuth)
	require.Equal(t, "/api/v1/alert-cases/9/recovery-checks", gotPath)
	require.True(t, strings.HasPrefix(gotKey, "alert-collector-"))
	require.NotContains(t, gotBody, "case_id")
	require.Equal(t, "key_metric", gotBody["check_type"])
	require.Equal(t, "passed", gotBody["status"])
	require.Equal(t, "synthetic_txn", gotBody["source"])
	require.InDelta(t, 0.01, gotBody["error_rate"], 1e-9)
	require.InDelta(t, 120.0, gotBody["latency_ms"], 1e-9)
	require.Contains(t, stdout.String(), "processed=1 succeeded=1 failed=0")
	require.NotContains(t, stdout.String(), "test-token")
}

func TestCollectorDoesNotRetryClientErrorsAndReadsTokenFile(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		require.Equal(t, "file-token", r.Header.Get("Authorization")[len("Bearer "):])
		http.Error(w, "bad", http.StatusBadRequest)
	}))
	defer server.Close()
	tokenPath := filepath.Join(t.TempDir(), "token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("file-token\n"), 0o600))

	input := `{"case_id":9,"check_type":"availability_probe","status":"unknown"}` + "\n"
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-manager-url", server.URL, "-token-file", tokenPath, "-input", "-", "-retry-delay", "1ms",
	}, strings.NewReader(input), &stdout, &stderr)
	require.Equal(t, 1, code)
	require.Equal(t, int32(1), calls.Load(), "4xx must not be retried")
	require.Contains(t, stdout.String(), "failed=1")
	require.NotContains(t, stderr.String(), "file-token")
}

func TestCollectorRejectsInvalidRecord(t *testing.T) {
	input := `{"case_id":9,"check_type":"key_metric","status":"passed"}` + "\n" +
		`{"case_id":9,"check_type":"availability_probe","status":"passed","observed_at":"2026-12-31T06:00:00Z","valid_until":"2026-12-31T05:00:00Z"}` + "\n"
	var stdout, stderr bytes.Buffer
	code := run([]string{"-dry-run", "-input", "-"}, strings.NewReader(input), &stdout, &stderr)
	require.Equal(t, 1, code)
	require.Contains(t, stdout.String(), "key_metric requires error_rate or latency_ms")
	require.Contains(t, stdout.String(), "valid_until must be after observed_at")
	require.Contains(t, stdout.String(), "failed=2")
}
