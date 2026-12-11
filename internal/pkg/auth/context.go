package auth

import "context"

type claimsKey struct{}

// WithClaims stores verified JWT claims on ctx. It is kept separate from
// tenantctx.Tenant so the tenant value stays comparable and unchanged for
// existing callers.
func WithClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, claimsKey{}, c)
}

// ClaimsFrom returns the verified JWT claims stored by Middleware, if any.
func ClaimsFrom(ctx context.Context) (*Claims, bool) {
	c, ok := ctx.Value(claimsKey{}).(*Claims)
	return c, ok
}
