package systemupgrade

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckDetectsNewerRelease(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest" {
			t.Fatalf("path = %q, want /latest", r.URL.Path)
		}
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "nexus-hilbert/") {
			t.Fatalf("User-Agent = %q, want nexus-hilbert/ prefix", ua)
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{
			"tag_name":"v0.8.10",
			"html_url":"https://github.com/abelit/nexus-hilbert/releases/tag/v0.8.10",
			"published_at":"2026-06-10T00:00:00Z"
		}`)); err != nil {
			t.Fatalf("write response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		CurrentVersion: "v0.8.4",
		ReleaseAPIURL:  srv.URL + "/latest",
		DownloadBase:   "https://mirror.example.test/dl",
	}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if !info.UpdateAvailable {
		t.Fatalf("UpdateAvailable = false, want true")
	}
	if !info.ComparisonSupported {
		t.Fatalf("ComparisonSupported = false, want true")
	}
	if info.LatestVersion != "v0.8.10" {
		t.Fatalf("LatestVersion = %q", info.LatestVersion)
	}
	if len(info.Commands) != 3 {
		t.Fatalf("commands = %d, want 3", len(info.Commands))
	}
	if info.Commands[0].ID != "linux-amd64" || info.Commands[1].ID != "linux-arm64" || info.Commands[2].ID != "auto" {
		t.Fatalf("commands = %+v, want amd64, arm64, auto-detect", info.Commands)
	}
	wantAMD64Command := strings.Join([]string{
		"curl -fL -O https://mirror.example.test/dl/v0.8.10/nexus-hilbert-v0.8.10-linux-amd64.tar.xz || wget https://mirror.example.test/dl/v0.8.10/nexus-hilbert-v0.8.10-linux-amd64.tar.xz",
		"tar xf nexus-hilbert-v0.8.10-linux-amd64.tar.xz && cd nexus-hilbert-v0.8.10-linux-amd64",
		"sudo ./upgrade.sh",
	}, "\n")
	if info.Commands[0].Command != wantAMD64Command {
		t.Fatalf("amd64 command = %q, want %q", info.Commands[0].Command, wantAMD64Command)
	}
	if !strings.Contains(info.Commands[2].Command, `PKG="nexus-hilbert-v0.8.10-linux-${ARCH}"`) {
		t.Fatalf("auto command does not select an architecture-specific package: %s", info.Commands[2].Command)
	}
}

func TestDefaultReleaseSourceUsesForkGitHub(t *testing.T) {
	t.Parallel()
	got := normalizeReleaseURLs(Config{})
	want := []string{
		"https://github.com/abelit/nexus-hilbert/releases/latest/download/latest.json",
		"https://api.github.com/repos/abelit/nexus-hilbert/releases/latest",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("default release sources = %v, want %v", got, want)
	}
}

func TestDefaultDownloadBaseUsesForkReleases(t *testing.T) {
	t.Parallel()
	svc := New(Config{CurrentVersion: "v0.8.4"}, nil)
	info := svc.buildInfo(&releaseInfo{latestVersion: "v0.8.10"}, "")
	wantURL := "https://github.com/abelit/nexus-hilbert/releases/download/v0.8.10/nexus-hilbert-v0.8.10-linux-amd64.tar.xz"
	if !strings.Contains(info.Commands[0].Command, wantURL) {
		t.Fatalf("default amd64 command = %q, want %q", info.Commands[0].Command, wantURL)
	}
}

func TestCheckReportsNoUpdateWhenCurrentMatchesLatest(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"tag_name":"v0.8.4"}`)); err != nil {
			t.Fatalf("write response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{CurrentVersion: "v0.8.4", ReleaseAPIURL: srv.URL}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if info.UpdateAvailable {
		t.Fatalf("UpdateAvailable = true, want false")
	}
	if !info.ComparisonSupported {
		t.Fatalf("ComparisonSupported = false, want true")
	}
}

func TestCheckKeepsDevVersionNonComparable(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"tag_name":"v0.8.4"}`)); err != nil {
			t.Fatalf("write response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{CurrentVersion: "dev", ReleaseAPIURL: srv.URL}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if info.ComparisonSupported {
		t.Fatalf("ComparisonSupported = true, want false")
	}
	if info.UpdateAvailable {
		t.Fatalf("UpdateAvailable = true, want false for non-comparable current")
	}
}

func TestCheckReturnsErrorOnBadReleaseResponse(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{CurrentVersion: "v0.8.4", ReleaseAPIURL: srv.URL}, srv.Client())
	_, err := svc.Check(context.Background())
	if err == nil {
		t.Fatalf("Check returned nil error")
	}
	if !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("error = %v, want HTTP 429", err)
	}
}

func TestCheckUsesOfficialMetadataBeforeGitHubFallback(t *testing.T) {
	t.Parallel()
	var githubCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl/latest.json":
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{
				"version":"v0.8.10",
				"release_url":"https://github.com/abelit/nexus-hilbert/releases/tag/v0.8.10",
				"download_base":"https://mirror.example.test/dl"
			}`)); err != nil {
				t.Fatalf("write response: %v", err)
			}
		case "/github/latest":
			githubCalled = true
			http.Error(w, "github should not be called", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		CurrentVersion: "v0.8.4",
		ReleaseAPIURLs: []string{
			srv.URL + "/dl/latest.json",
			srv.URL + "/github/latest",
		},
	}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if githubCalled {
		t.Fatalf("GitHub fallback was called despite official metadata success")
	}
	if !info.UpdateAvailable {
		t.Fatalf("UpdateAvailable = false, want true")
	}
	if !strings.Contains(info.Commands[0].Command, "https://mirror.example.test/dl") {
		t.Fatalf("command does not use metadata download_base: %s", info.Commands[0].Command)
	}
}

func TestCheckFallsBackToGitHubMetadata(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl/latest.json":
			http.Error(w, "metadata not synced yet", http.StatusNotFound)
		case "/github/latest":
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{"tag_name":"v0.8.5"}`)); err != nil {
				t.Fatalf("write response: %v", err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		CurrentVersion: "v0.8.4",
		ReleaseAPIURLs: []string{
			srv.URL + "/dl/latest.json",
			srv.URL + "/github/latest",
		},
	}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if info.LatestVersion != "v0.8.5" {
		t.Fatalf("LatestVersion = %q, want v0.8.5", info.LatestVersion)
	}
	if !info.UpdateAvailable {
		t.Fatalf("UpdateAvailable = false, want true")
	}
}

type stubSettings map[string]string

func (s stubSettings) GetUncached(_ context.Context, category, key string) (string, bool, error) {
	value, ok := s[category+"/"+key]
	return value, ok, nil
}

type failingSettings struct{}

func (failingSettings) GetUncached(context.Context, string, string) (string, bool, error) {
	return "", false, errors.New("settings store unavailable")
}

func TestCheckUsesAdminConfiguredReleaseSource(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mirror/latest.json":
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{"version":"v0.8.10"}`)); err != nil {
				t.Fatalf("write response: %v", err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		CurrentVersion: "v0.8.4",
		ReleaseAPIURLs: []string{"http://127.0.0.1:1/unreachable"},
		DownloadBase:   "https://env.example.test/dl",
		Settings: stubSettings{
			"upgrade/release_api_urls": srv.URL + "/mirror/latest.json",
			"upgrade/download_base":    "https://mirror.example.test/dl",
		},
	}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if info.LatestVersion != "v0.8.10" {
		t.Fatalf("LatestVersion = %q", info.LatestVersion)
	}
	if !strings.Contains(info.Commands[0].Command, "https://mirror.example.test/dl") {
		t.Fatalf("command does not use the admin-configured download base: %s", info.Commands[0].Command)
	}
}

func TestCheckFallsBackToConfigWhenSettingsReadFails(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"tag_name":"v0.8.10"}`)); err != nil {
			t.Fatalf("write response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		CurrentVersion: "v0.8.4",
		ReleaseAPIURLs: []string{srv.URL},
		DownloadBase:   "https://env.example.test/dl",
		Settings:       failingSettings{},
	}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if !strings.Contains(info.Commands[0].Command, "https://env.example.test/dl") {
		t.Fatalf("command does not use the env download base: %s", info.Commands[0].Command)
	}
}

func TestSplitReleaseURLsKeepsOrderAndDeduplicates(t *testing.T) {
	t.Parallel()
	got := splitReleaseURLs("https://a.example/latest.json,\nhttps://b.example/latest.json\nhttps://a.example/latest.json")
	want := []string{"https://a.example/latest.json", "https://b.example/latest.json"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("splitReleaseURLs = %v, want %v", got, want)
	}
}

func TestCheckAcceptsPlainTextVersionMetadata(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		if _, err := w.Write([]byte("v0.8.6\n")); err != nil {
			t.Fatalf("write response: %v", err)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{CurrentVersion: "v0.8.4", ReleaseAPIURL: srv.URL}, srv.Client())
	info, err := svc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check returned error: %v", err)
	}
	if info.LatestVersion != "v0.8.6" {
		t.Fatalf("LatestVersion = %q, want v0.8.6", info.LatestVersion)
	}
}
