package authscope

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/pkg/apiscope"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// testRouter mounts the middleware exactly as the manager and CMDB routers do:
// a protected group inside the /api mount, so chi's RoutePattern carries the
// /api prefix the middleware must strip before the catalog lookup.
func testRouter(service string) http.Handler {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	r := chi.NewRouter()
	r.Route("/api", func(api chi.Router) {
		api.Group(func(protected chi.Router) {
			protected.Use(Middleware(service, testLogger()))
			protected.Post("/v1/cmdb/ci/s", ok)
			protected.Post("/v1/cmdb/instances", ok)
			protected.Post("/v1/cmdb/projection/v1/batches", ok)
			protected.Get("/v1/unregistered/route", ok)
		})
	})
	return r
}

func TestMiddlewareGatesMachineTokens(t *testing.T) {
	handler := testRouter(apiscope.ServiceCMDB)

	cases := []struct {
		name   string
		claims *auth.Claims // nil means no verified claims on the context
		method string
		path   string
		want   int
	}{
		{
			name:   "machine read is allowed",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/ci/s",
			want:   http.StatusOK,
		},
		{
			name:   "machine write without write scope is denied",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/instances",
			want:   http.StatusForbidden,
		},
		{
			name:   "machine write with read and write scopes is allowed",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read", "cmdb:write"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/instances",
			want:   http.StatusOK,
		},
		{
			name:   "machine projection write with read and projection scopes is allowed",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read", "cmdb:projection"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/projection/v1/batches",
			want:   http.StatusOK,
		},
		{
			name:   "machine projection write without projection scope is denied",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read", "cmdb:write"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/projection/v1/batches",
			want:   http.StatusForbidden,
		},
		{
			name:   "machine projection write without read scope is denied",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:projection"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/projection/v1/batches",
			want:   http.StatusForbidden,
		},
		{
			// The middleware lets ordinary user tokens through; the projection
			// handler itself refuses sessions that are not machine tokens.
			name:   "ordinary user token passes through projection route",
			claims: &auth.Claims{Role: "user"},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/projection/v1/batches",
			want:   http.StatusOK,
		},
		{
			name:   "machine token on an unregistered route is denied",
			claims: &auth.Claims{Kind: "api", Scopes: []string{"cmdb:read"}},
			method: http.MethodGet,
			path:   "/api/v1/unregistered/route",
			want:   http.StatusForbidden,
		},
		{
			name:   "ordinary user token passes through unregistered routes",
			claims: &auth.Claims{Role: "admin"},
			method: http.MethodGet,
			path:   "/api/v1/unregistered/route",
			want:   http.StatusOK,
		},
		{
			name:   "unknown non-empty kind fails closed even on an allowed route",
			claims: &auth.Claims{Kind: "edge", Scopes: []string{"cmdb:read"}},
			method: http.MethodPost,
			path:   "/api/v1/cmdb/ci/s",
			want:   http.StatusForbidden,
		},
		{
			name:   "request without claims passes through",
			claims: nil,
			method: http.MethodGet,
			path:   "/api/v1/unregistered/route",
			want:   http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.claims != nil {
				req = req.WithContext(auth.WithClaims(req.Context(), tc.claims))
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d %q, want %d", tc.method, tc.path, rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

// A machine token with the right scope must still be denied when the operation
// is registered but not machine-callable (manager credential/settings reads).
func TestMiddlewareDeniesRegisteredButNonCallableOperation(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r := chi.NewRouter()
	r.Route("/api", func(api chi.Router) {
		api.Group(func(protected chi.Router) {
			protected.Use(Middleware(apiscope.ServiceManager, testLogger()))
			protected.Get("/v1/users", ok)
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{
		Kind:   "api",
		Scopes: []string{"iam:read"},
	}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /api/v1/users with a machine token = %d %q, want 403", rec.Code, rec.Body.String())
	}
}
