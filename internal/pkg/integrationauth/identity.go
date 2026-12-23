// Package integrationauth defines the request identity shared by IAM and
// external integrations. It carries no credential secret.
package integrationauth

import (
	"context"
	"slices"

	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

const Audience = "external-mcp"

// AudienceAPI is the audience for PATs that call the HTTP API directly rather
// than through the external MCP engine.
const AudienceAPI = "api"

type Identity struct {
	TokenID string
	Owner   tenantctx.Tenant
	Scopes  []string
}

func (i Identity) Allows(scopes ...string) bool {
	for _, scope := range scopes {
		if !slices.Contains(i.Scopes, scope) {
			return false
		}
	}
	return true
}

// ScopesFor returns the scope contract for an audience. Unknown audiences keep
// the external MCP set so existing tokens cannot gain scopes by accident.
func ScopesFor(audience string) []string {
	if audience == AudienceAPI {
		return APIScopes()
	}
	return Scopes()
}

// APIScopes is the MCP scope set plus the CMDB scopes the HTTP API exposes.
// Scopes returns a new slice, so appending here cannot mutate the MCP contract.
func APIScopes() []string {
	out := Scopes()
	return append(out, "cmdb:read", "cmdb:write", "cmdb:projection", "infra-sync:write")
}

// Scopes is returned as a new slice so callers cannot mutate the contract.
func Scopes() []string {
	return []string{
		"agent-traces:read",
		"agents:delete",
		"agents:execute",
		"agents:read",
		"agents:write",
		"alert-bindings:read",
		"alert-rules:delete",
		"alert-rules:read",
		"alert-rules:write",
		"alerts:execute",
		"alerts:read",
		"alerts:write",
		"apm:delete",
		"apm:read",
		"apm:write",
		"approvals:read",
		"audit:read",
		"credentials:delete",
		"credentials:read",
		"credentials:write",
		"databases:read",
		"devices:delete",
		"devices:read",
		"devices:write",
		"edges:delete",
		"edges:execute",
		"edges:read",
		"edges:write",
		"flows:delete",
		"flows:execute",
		"flows:read",
		"flows:write",
		"host-files:read",
		"host:execute",
		"iam:delete",
		"iam:read",
		"iam:write",
		"im:delete",
		"im:execute",
		"im:read",
		"im:write",
		"infra-sync:read",
		"integrations:execute",
		"integrations:read",
		"integrations:write",
		"k8s:delete",
		"k8s:execute",
		"k8s:read",
		"k8s:write",
		"knowledge:delete",
		"knowledge:execute",
		"knowledge:read",
		"knowledge:write",
		"logs:execute",
		"logs:read",
		"logs:write",
		"marketplace:delete",
		"marketplace:read",
		"marketplace:write",
		"mcp-servers:delete",
		"mcp-servers:execute",
		"mcp-servers:read",
		"mcp-servers:write",
		"metrics:read",
		"monitor:delete",
		"monitor:read",
		"monitor:write",
		"network:execute",
		"network:read",
		"network:write",
		"notifications:delete",
		"notifications:execute",
		"notifications:read",
		"notifications:write",
		"operator-runs:execute",
		"operator-runs:read",
		"packet-captures:execute",
		"packet-captures:read",
		"pages:delete",
		"pages:read",
		"pages:write",
		"profiles:read",
		"reports:delete",
		"reports:execute",
		"reports:read",
		"reports:write",
		"settings:delete",
		"settings:execute",
		"settings:read",
		"settings:write",
		"skills:execute",
		"skills:read",
		"system:read",
		"topology:delete",
		"topology:read",
		"topology:write",
		"traces:read",
		"webshell:delete",
		"webshell:read",
	}
}

type contextKey struct{}

func With(ctx context.Context, identity Identity) context.Context {
	return context.WithValue(tenantctx.With(ctx, identity.Owner), contextKey{}, identity)
}

func From(ctx context.Context) (Identity, bool) {
	i, ok := ctx.Value(contextKey{}).(Identity)
	return i, ok
}
