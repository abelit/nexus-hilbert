package cases

import (
	"testing"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestReportAccessAllowedHonorsFrozenScopeTenantAndRole(t *testing.T) {
	perms := `{"version":1,"policy_version":"m4-report-acl-v1","data_scope":"active:default","tenant_id":"default","allowed_roles":["admin","user","viewer"],"evidence_roles":["admin","user"]}`
	rep := &model.CaseReport{Scope: "active:default", FrozenPermissionsJSON: perms}

	require.True(t, ReportAccessAllowed(rep, 7, "viewer", "", false), "empty tenant resolves to default")
	require.True(t, ReportAccessAllowed(rep, 7, "user", "default", false))
	require.True(t, ReportAccessAllowed(rep, 7, "admin", "default", false))
	require.False(t, ReportAccessAllowed(rep, 7, "guest", "default", false))
	require.False(t, ReportAccessAllowed(rep, 7, "user", "org:team-a", false), "cross-tenant report access must be denied")
	require.True(t, ReportAccessAllowed(rep, 7, "admin", "org:team-a", true), "superuser may cross tenant")
	require.False(t, ReportAccessAllowed(rep, 0, "admin", "default", true), "authenticated user required")

	tampered := *rep
	tampered.FrozenPermissionsJSON = `{"version":1,"data_scope":"active:org:team-a","tenant_id":"default","allowed_roles":["admin","user","viewer"]}`
	require.False(t, ReportAccessAllowed(&tampered, 7, "admin", "default", false), "frozen data scope must match report scope")

	legacy := &model.CaseReport{Scope: "native:org:team-a"}
	require.True(t, ReportAccessAllowed(legacy, 7, "viewer", "org:team-a", false))
	require.False(t, ReportAccessAllowed(legacy, 7, "viewer", "default", false))
	require.False(t, ReportAccessAllowed(legacy, 7, "guest", "org:team-b", true), "superuser still needs a recognized role")
}

func TestReportEvidenceAccessRequiresEvidenceRole(t *testing.T) {
	rep := &model.CaseReport{Scope: "active:default", FrozenPermissionsJSON: `{"version":1,"data_scope":"active:default","tenant_id":"default","allowed_roles":["admin","user","viewer"],"evidence_roles":["admin","user"]}`}
	require.True(t, ReportEvidenceAccessAllowed(rep, 7, "user", "default", false))
	require.True(t, ReportEvidenceAccessAllowed(rep, 7, "admin", "default", false))
	require.False(t, ReportEvidenceAccessAllowed(rep, 7, "viewer", "default", false))
	require.False(t, ReportEvidenceAccessAllowed(rep, 7, "user", "org:team-a", false))
}
