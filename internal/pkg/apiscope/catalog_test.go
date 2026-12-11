package apiscope

import "testing"

func TestCatalogLoadsManagerOperations(t *testing.T) {
	ops, err := Operations()
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if len(ops) < 289 {
		t.Fatalf("operations = %d, want at least 289", len(ops))
	}
	if len(OperationsFor(ServiceManager)) != 289 {
		t.Fatalf("manager operations = %d, want 289", len(OperationsFor(ServiceManager)))
	}
	op, ok := Lookup(ServiceManager, "GET", "/v1/apm/services")
	if !ok || op.Scope != "apm:read" {
		t.Fatalf("lookup = %+v, %v", op, ok)
	}
	if op.Mutation() {
		t.Fatal("GET must not be a mutation")
	}
	op, ok = Lookup(ServiceManager, "POST", "/v1/topology/nodes")
	if !ok || !op.Mutation() {
		t.Fatalf("write lookup = %+v, %v", op, ok)
	}
	required := op.RequiredScopes()
	if len(required) != 2 || required[0] != "topology:read" || required[1] != "topology:write" {
		t.Fatalf("required scopes = %v", required)
	}
}
