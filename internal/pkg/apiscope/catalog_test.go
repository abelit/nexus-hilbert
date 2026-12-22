package apiscope

import "testing"

func TestCatalogLoadsManagerOperations(t *testing.T) {
	ops, err := Operations()
	if err != nil {
		t.Fatalf("Operations: %v", err)
	}
	if len(ops) < 292 {
		t.Fatalf("operations = %d, want at least 292", len(ops))
	}
	if len(OperationsFor(ServiceManager)) != 292 {
		t.Fatalf("manager operations = %d, want 292", len(OperationsFor(ServiceManager)))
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

	syncOp, ok := Lookup(ServiceManager, "GET", "/v1/alert-bindings/sync")
	if !ok {
		t.Fatal("missing catalog operation GET /v1/alert-bindings/sync")
	}
	if syncOp.Scope != "alert-bindings:read" || syncOp.Module != "alert-bindings" {
		t.Fatalf("sync operation = %+v", syncOp)
	}
	if syncOp.Mutation() {
		t.Fatal("GET /v1/alert-bindings/sync must not be a mutation")
	}
	if !MachineCallable(syncOp) {
		t.Fatal("GET /v1/alert-bindings/sync must be machine-callable")
	}

	projectionOp, ok := Lookup(ServiceCMDB, "POST", "/v1/cmdb/projection/v1/batches")
	if !ok {
		t.Fatal("missing catalog operation POST /v1/cmdb/projection/v1/batches")
	}
	if projectionOp.Scope != "cmdb:projection" || projectionOp.Module != "cmdb" {
		t.Fatalf("projection operation = %+v", projectionOp)
	}
	if !projectionOp.Mutation() {
		t.Fatal("POST /v1/cmdb/projection/v1/batches must be a mutation")
	}
	projectionScopes := projectionOp.RequiredScopes()
	if len(projectionScopes) != 2 || projectionScopes[0] != "cmdb:read" || projectionScopes[1] != "cmdb:projection" {
		t.Fatalf("projection required scopes = %v", projectionScopes)
	}
	if !MachineCallable(projectionOp) {
		t.Fatal("POST /v1/cmdb/projection/v1/batches must be machine-callable")
	}
}
