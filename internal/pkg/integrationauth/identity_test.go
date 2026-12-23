package integrationauth

import "testing"

func TestAPIScopesAddsCMDBWithoutChangingMCP(t *testing.T) {
	mcp := Scopes()
	for _, scope := range []string{"cmdb:read", "cmdb:write", "cmdb:projection"} {
		if contains(mcp, scope) {
			t.Fatalf("MCP scopes must not contain %s", scope)
		}
		if !contains(APIScopes(), scope) {
			t.Fatalf("API scopes missing %s", scope)
		}
	}
	if !contains(mcp, "infra-sync:read") {
		t.Fatal("MCP scopes must include infra-sync:read")
	}
	if !contains(APIScopes(), "infra-sync:read") {
		t.Fatal("API scopes must include infra-sync:read")
	}
	if !contains(ScopesFor(AudienceAPI), "infra-sync:read") {
		t.Fatal("API audience must include infra-sync:read")
	}
	if len(ScopesFor(Audience)) != len(mcp) {
		t.Fatal("MCP audience must keep the MCP scope set")
	}
	if !contains(ScopesFor(AudienceAPI), "cmdb:read") {
		t.Fatal("API audience must include CMDB scopes")
	}
	if !contains(ScopesFor(AudienceAPI), "cmdb:projection") {
		t.Fatal("API audience must include cmdb:projection")
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
