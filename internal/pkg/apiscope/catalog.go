// Package apiscope provides the fixed catalog of Nexus Hilbert HTTP API
// operations shared by the console and machine-callable entry points. It is
// business-domain agnostic and imports nothing outside internal/pkg.
package apiscope

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

// ServiceManager and ServiceCMDB identify the product service an operation
// belongs to. Catalog entries without an explicit service default to
// ServiceManager for backward compatibility with the manager catalog.
const (
	ServiceManager = "manager"
	ServiceCMDB    = "cmdb"
)

// Operation is one fixed API action from the catalog.
type Operation struct {
	ID          string          `json:"id"`
	Service     string          `json:"service,omitempty"`
	Module      string          `json:"module"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Scope       string          `json:"scope"`
	Description string          `json:"description"`
	Query       []string        `json:"query"`
	BodySchema  json.RawMessage `json:"body_schema"`
	Source      string          `json:"source"`
}

// Mutation reports whether the operation changes state. Read-only operations
// use a scope ending in ":read".
func (op Operation) Mutation() bool { return !strings.HasSuffix(op.Scope, ":read") }

// RequiredScopes lists the scopes needed to call the operation. Mutations also
// require the module's read scope so the caller can inspect the target first.
func (op Operation) RequiredScopes() []string {
	if op.Mutation() {
		return []string{op.Module + ":read", op.Scope}
	}
	return []string{op.Scope}
}

//go:embed api_catalog.json
var catalogJSON []byte

var (
	catalogOnce sync.Once
	catalogOps  []Operation
	catalogErr  error
)

// RawJSON returns the embedded catalog bytes unchanged. Callers that need
// their own types can unmarshal it directly.
func RawJSON() []byte { return catalogJSON }

// Operations parses the embedded catalog once and returns every operation.
func Operations() ([]Operation, error) {
	catalogOnce.Do(func() {
		catalogErr = json.Unmarshal(catalogJSON, &catalogOps)
	})
	if catalogErr != nil {
		return nil, catalogErr
	}
	return catalogOps, nil
}

// OperationsFor returns the operations that apply to service. Entries with an
// empty Service belong to every service.
func OperationsFor(service string) []Operation {
	ops, err := Operations()
	if err != nil {
		return nil
	}
	out := make([]Operation, 0, len(ops))
	for _, op := range ops {
		if op.Service == "" || op.Service == service {
			out = append(out, op)
		}
	}
	return out
}

// Lookup finds an operation by service, method and concrete route template.
func Lookup(service, method, route string) (Operation, bool) {
	ops, err := Operations()
	if err != nil {
		return Operation{}, false
	}
	key := method + " " + route
	for _, op := range ops {
		if (op.Service == "" || op.Service == service) && op.Method+" "+op.Path == key {
			return op, true
		}
	}
	return Operation{}, false
}
