package alertbinding_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
)

func TestAlertmanagerClientFetchesAlerts(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"labels":{"alertname":"NodeDown"},"annotations":{"summary":"down"},"startsAt":"2026-12-22T08:00:00Z","endsAt":"0001-01-01T00:00:00Z","generatorURL":"http://prom/graph","fingerprint":"abc123","status":{"state":"active"}}]`))
	}))
	defer srv.Close()

	client, err := alertbinding.NewAlertmanagerClient(srv.URL, "am-token", "", "", false, "", srv.Client())
	if err != nil {
		t.Fatalf("NewAlertmanagerClient: %v", err)
	}
	if !client.Configured() {
		t.Fatal("client should be configured")
	}
	alerts, err := client.Alerts(context.Background())
	if err != nil {
		t.Fatalf("Alerts: %v", err)
	}
	if gotPath != "/api/v2/alerts" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer am-token" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if len(alerts) != 1 || alerts[0].Fingerprint != "abc123" || alerts[0].Status.State != "active" {
		t.Fatalf("alerts = %+v", alerts)
	}
}

func TestAlertmanagerClientBasicAuthAndErrors(t *testing.T) {
	var gotUser, gotPass string
	var hasBasic bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser, gotPass, hasBasic = r.BasicAuth()
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	client, err := alertbinding.NewAlertmanagerClient(srv.URL, "", "alice", "secret", false, "", srv.Client())
	if err != nil {
		t.Fatalf("NewAlertmanagerClient: %v", err)
	}
	alerts, err := client.Alerts(context.Background())
	if err != nil {
		t.Fatalf("Alerts: %v", err)
	}
	if len(alerts) != 0 {
		t.Fatalf("alerts = %+v", alerts)
	}
	if !hasBasic || gotUser != "alice" || gotPass != "secret" {
		t.Fatalf("basic auth = %v %q/%q", hasBasic, gotUser, gotPass)
	}

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failing.Close()
	client, _ = alertbinding.NewAlertmanagerClient(failing.URL, "", "", "", false, "", failing.Client())
	if _, err := client.Alerts(context.Background()); !errors.Is(err, alertbinding.ErrSampleSourceUpstream) {
		t.Fatalf("err = %v, want ErrSampleSourceUpstream", err)
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{`))
	}))
	defer badJSON.Close()
	client, _ = alertbinding.NewAlertmanagerClient(badJSON.URL, "", "", "", false, "", badJSON.Client())
	if _, err := client.Alerts(context.Background()); !errors.Is(err, alertbinding.ErrSampleSourceUpstream) {
		t.Fatalf("bad JSON err = %v, want ErrSampleSourceUpstream", err)
	}
}

func TestAlertmanagerClientNotConfiguredAndTimeout(t *testing.T) {
	client, err := alertbinding.NewAlertmanagerClient("", "", "", "", false, "", nil)
	if err != nil {
		t.Fatalf("NewAlertmanagerClient: %v", err)
	}
	if client.Configured() {
		t.Fatal("empty URL should not be configured")
	}
	if _, err := client.Alerts(context.Background()); !errors.Is(err, alertbinding.ErrSampleSourceNotConfigured) {
		t.Fatalf("err = %v, want ErrSampleSourceNotConfigured", err)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer slow.Close()
	timeoutClient := &http.Client{Timeout: 10 * time.Millisecond}
	client, err = alertbinding.NewAlertmanagerClient(slow.URL, "", "", "", false, "", timeoutClient)
	if err != nil {
		t.Fatalf("NewAlertmanagerClient: %v", err)
	}
	if _, err := client.Alerts(context.Background()); !errors.Is(err, alertbinding.ErrSampleSourceTimeout) {
		t.Fatalf("timeout err = %v, want ErrSampleSourceTimeout", err)
	}
}
