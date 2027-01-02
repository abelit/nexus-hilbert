package pages_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pagesbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/pages"
	pagesdata "github.com/abelit/nexus-hilbert/internal/manager/data/pages"
	pagesmodel "github.com/abelit/nexus-hilbert/internal/manager/model/pages"
	"github.com/abelit/nexus-hilbert/internal/manager/server/pages"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/go-chi/chi/v5"
)

func TestPageRoutesAuthenticationSharingAndDeletion(t *testing.T) {
	const secret = "page-test-secret"
	s := pagesdata.FileStore{Dir: t.TempDir()}
	id, path, err := s.SavePage(context.Background(), "Report", "<h1>Report</h1>")
	if err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSigner(secret, time.Hour, time.Hour)
	token, err := signer.SignAccess(auth.Claims{UserID: 1, Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	h := pages.NewHandler(s, secret)
	mux := chi.NewRouter()
	mux.Route("/api", func(r chi.Router) {
		h.RegisterPublic(r)
		r.Group(func(protected chi.Router) { protected.Use(auth.Middleware(signer)); h.RegisterProtected(protected) })
	})
	request := func(method, path string, authenticated bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if authenticated {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	for _, route := range []struct{ method, path string }{{"GET", path}, {"GET", "/api/v1/pages"}, {"DELETE", "/api/v1/pages/" + id}, {"POST", "/api/v1/pages/" + id + "/share"}} {
		if w := request(route.method, route.path, false); w.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated %s: %d", route.path, w.Code)
		}
	}
	if w := request("GET", path, true); w.Code != 200 || w.Body.String() != "<h1>Report</h1>" || w.Header().Get("Content-Security-Policy") != "sandbox allow-popups allow-downloads" {
		t.Fatalf("read = %d %s %v", w.Code, w.Body, w.Header())
	}
	w := request("POST", "/api/v1/pages/"+id+"/share", true)
	var share struct {
		Path      string    `json:"path"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &share); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || time.Until(share.ExpiresAt) < 29*24*time.Hour {
		t.Fatalf("share = %d %+v", w.Code, share)
	}
	if w := request("GET", share.Path, false); w.Code != 200 {
		t.Fatalf("public share = %d", w.Code)
	}
	expired := pagesbiz.MintShareToken(secret, id, time.Now().Add(-time.Hour))
	for _, invalid := range []string{"invalid", expired} {
		if w := request("GET", "/api/p/"+invalid, false); w.Code != 404 {
			t.Fatalf("invalid share = %d", w.Code)
		}
	}
	if w := request("DELETE", "/api/v1/pages/"+id, true); w.Code != 204 {
		t.Fatalf("delete = %d", w.Code)
	}
	if w := request("GET", share.Path, false); w.Code != 404 {
		t.Fatalf("deleted share = %d", w.Code)
	}
}

func TestSlideRoutesUseSandboxedScriptPolicyAndMetadata(t *testing.T) {
	const pageCSP = "sandbox allow-popups allow-downloads"
	const slidesCSP = "sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"
	const secret = "page-test-secret"
	s := pagesdata.FileStore{Dir: t.TempDir()}
	id, _, err := s.SaveSlides(t.Context(), "Deck", "<html>deck</html>", 4)
	if err != nil {
		t.Fatal(err)
	}
	const legacyID = "0123456789abcdef"
	if err := os.WriteFile(filepath.Join(s.Dir, legacyID+".html"), []byte("<html>legacy</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	signer := auth.NewSigner(secret, time.Hour, time.Hour)
	token, err := signer.SignAccess(auth.Claims{UserID: 1, Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	h := pages.NewHandler(s, secret)
	mux := chi.NewRouter()
	mux.Route("/api", func(r chi.Router) {
		h.RegisterPublic(r)
		r.Group(func(protected chi.Router) { protected.Use(auth.Middleware(signer)); h.RegisterProtected(protected) })
	})
	request := func(method, path string, authenticated bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		if authenticated {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	w := request("GET", "/api/pages/"+id, true)
	if w.Code != 200 || w.Body.String() != "<html>deck</html>" || w.Header().Get("Content-Security-Policy") != slidesCSP ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("slides read = %d %q %v", w.Code, w.Body, w.Header())
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "allow-scripts") || strings.Contains(w.Header().Get("Content-Security-Policy"), "allow-same-origin") {
		t.Fatalf("slides CSP = %q", w.Header().Get("Content-Security-Policy"))
	}
	if w := request("GET", "/api/pages/"+legacyID, true); w.Code != 200 || w.Header().Get("Content-Security-Policy") != pageCSP {
		t.Fatalf("legacy read = %d %v", w.Code, w.Header())
	}

	w = request("POST", "/api/v1/pages/"+id+"/share", true)
	var share struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &share); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || share.Path == "" {
		t.Fatalf("share = %d %+v", w.Code, share)
	}
	if w := request("GET", share.Path, false); w.Code != 200 || w.Header().Get("Content-Security-Policy") != slidesCSP {
		t.Fatalf("public slides share = %d %v", w.Code, w.Header())
	}

	w = request("GET", "/api/v1/pages/"+id, true)
	if w.Code != 200 {
		t.Fatalf("metadata = %d %s", w.Code, w.Body)
	}
	var meta pagesmodel.Metadata
	if err := json.Unmarshal(w.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Kind != "slides" || meta.SlideCount != 4 || meta.Title != "Deck" {
		t.Fatalf("metadata = %+v", meta)
	}
	if w := request("GET", "/api/v1/pages/"+id, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated metadata = %d", w.Code)
	}
	for _, missing := range []string{"0123456789abcdef01234567", "invalid"} {
		if w := request("GET", "/api/v1/pages/"+missing, true); w.Code != http.StatusNotFound {
			t.Fatalf("missing metadata %s = %d", missing, w.Code)
		}
	}

	if w := request("DELETE", "/api/v1/pages/"+id, true); w.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", w.Code)
	}
	if w := request("GET", "/api/v1/pages/"+id, true); w.Code != http.StatusNotFound {
		t.Fatalf("deleted metadata = %d", w.Code)
	}
	if w := request("GET", share.Path, false); w.Code != http.StatusNotFound {
		t.Fatalf("deleted share = %d", w.Code)
	}
}
