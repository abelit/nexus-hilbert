// Package authscope enforces the fixed API catalog against machine JWTs.
//
// Ordinary user tokens carry no Kind and keep their historical behavior. A
// token issued by the AK/SK exchange has Kind "api": it may only call
// operations the catalog marks machine-callable and only when every required
// scope was granted to the access key. This is the HTTP-layer counterpart to
// the catalog used by the console.
package authscope

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/abelit/nexus-hilbert/internal/pkg/apiscope"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Middleware rejects machine JWTs that reach an operation the catalog does not
// allow or that lack one of its required scopes. service selects the catalog
// partition (apiscope.ServiceManager or apiscope.ServiceCMDB). Requests without
// verified claims, and ordinary user tokens (Kind empty), pass unchanged.
func Middleware(service string, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := auth.ClaimsFrom(r.Context())
			if !ok || claims == nil || claims.Kind == "" {
				// No verified claims, or an ordinary user login token: keep the
				// historical behavior.
				next.ServeHTTP(w, r)
				return
			}
			// Fail closed on token kinds this middleware does not know. Only
			// "api" machine tokens are scope-limited; any future kind must be
			// explicitly taught here rather than silently inheriting full
			// user access.
			if claims.Kind != "api" {
				log.Warn("authscope: unknown token kind", "kind", claims.Kind, "token_id", claims.TokenID, "method", r.Method)
				http.Error(w, errs.ErrForbidden.Error(), http.StatusForbidden)
				return
			}

			// RoutePattern is the registered template (for example
			// /api/v1/cmdb/instances/{id}), never the concrete path, so the
			// catalog cannot be bypassed with path spelling or ids. The /api
			// mount prefix is not part of the catalog.
			route := chi.RouteContext(r.Context()).RoutePattern()
			route = strings.TrimPrefix(route, "/api")

			op, found := apiscope.Lookup(service, r.Method, route)
			if !found || !apiscope.MachineCallable(op) {
				log.Warn("authscope: denied", "token_id", claims.TokenID, "method", r.Method, "route", route)
				http.Error(w, errs.ErrForbidden.Error(), http.StatusForbidden)
				return
			}
			for _, scope := range op.RequiredScopes() {
				if !slices.Contains(claims.Scopes, scope) {
					log.Warn("authscope: missing scope", "token_id", claims.TokenID, "method", r.Method, "route", route)
					http.Error(w, errs.ErrForbidden.Error(), http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
