package apiscope

import (
	"sort"
	"strings"
)

// managerReadDeniedPrefixes are manager paths a machine token must not reach
// even when the operation itself only reads. They expose identity, secrets,
// approvals, session state or administrator-only configuration.
var managerReadDeniedPrefixes = []string{
	"/v1/iam/",
	"/v1/users",
	"/v1/orgs",
	"/v1/admin/",
	"/v1/audit",
	"/v1/approvals",
	"/v1/settings",
	"/v1/secrets",
	"/v1/credentials",
	"/v1/webshell",
	"/v1/mcp-servers",
	"/v1/edge-enrollment-profiles",
	// Custom skill CRUD is admin-only at the handler (requireAdmin); keep it
	// out of the machine-token surface.
	"/v1/skills/custom",
	"/v1/infra-sync/settings",
	// IM app management is admin-only at the handler (requireAdmin), so a
	// machine token can never succeed there; keep im:read out of the
	// advertised machine surface instead of offering a scope that always 403s.
	"/v1/im/",
	// Shadow reconciliation enumerates topology inventory and is admin-only at
	// the handler (requireAdmin); keep it console-only.
	"/v1/topology/shadow-reconciliation",
}

// managerReadDeniedSubstrings catch secret-bearing or administrator-only read
// paths whose route spelling does not match the prefix list above, such as
// /v1/credential-types, /v1/system-settings and /v1/mcp/servers.
var managerReadDeniedSubstrings = []string{
	"/shell",
	"credential",
	"system-settings",
	"/mcp/servers",
}

// managerMachineWrites is the reviewed manager write surface for machine
// tokens. Infrastructure sync request claim/result are limited to the
// connector workflow; all other manager writes stay console-only.
var managerMachineWrites = map[string]bool{
	"POST /v1/infra-sync/v1/requests/claim":       true,
	"POST /v1/infra-sync/v1/requests/{id}/result": true,
}

// cmdbMachineReadDeniedPrefixes are CMDB read paths that are admin-only at
// the handler (for example access-audit queries). Keep them out of the
// advertised machine surface even though their catalog scope is cmdb:read.
var cmdbMachineReadDeniedPrefixes = []string{
	"/v1/cmdb/audit/access",
	"/v1/cmdb/acl/",
}

// cmdbMachineWrites is the reviewed write surface for CMDB machine tokens. It
// is limited to instance, relation and projection batch changes; discovery,
// IPAM/DCIM, imports, rollbacks and schema management stay console-only.
var cmdbMachineWrites = map[string]bool{
	"POST /v1/cmdb/instances":                       true,
	"PUT /v1/cmdb/instances":                        true,
	"PUT /v1/cmdb/instances/{id}":                   true,
	"DELETE /v1/cmdb/instances/{id}":                true,
	"POST /v1/cmdb/ci-relations/batch":              true,
	"POST /v1/cmdb/ci-relations/{first}/{second}":   true,
	"DELETE /v1/cmdb/ci-relations/{first}/{second}": true,
	"DELETE /v1/cmdb/ci-relations/{id}":             true,
	"POST /v1/cmdb/projection/v1/batches":           true,
}

// MachineCallable reports whether a machine token may call op. Reads are
// callable unless they expose administrator-only or secret-bearing data;
// writes are callable only when explicitly reviewed.
func MachineCallable(op Operation) bool {
	if op.Service == ServiceCMDB {
		if strings.HasSuffix(op.Scope, ":read") {
			for _, prefix := range cmdbMachineReadDeniedPrefixes {
				if strings.HasPrefix(op.Path, prefix) {
					return false
				}
			}
			return true
		}
		return cmdbMachineWrites[op.Method+" "+op.Path]
	}
	if !strings.HasSuffix(op.Scope, ":read") {
		return managerMachineWrites[op.Method+" "+op.Path]
	}
	for _, prefix := range managerReadDeniedPrefixes {
		if strings.HasPrefix(op.Path, prefix) {
			return false
		}
	}
	for _, fragment := range managerReadDeniedSubstrings {
		if strings.Contains(op.Path, fragment) {
			return false
		}
	}
	return true
}

// MachineScopes lists the scopes that grant at least one machine-callable
// operation, sorted and deduplicated.
func MachineScopes() []string {
	ops, err := Operations()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool, len(ops))
	for _, op := range ops {
		if MachineCallable(op) {
			seen[op.Scope] = true
		}
	}
	out := make([]string, 0, len(seen))
	for scope := range seen {
		out = append(out, scope)
	}
	sort.Strings(out)
	return out
}
