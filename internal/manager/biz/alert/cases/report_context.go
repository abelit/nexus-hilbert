package cases

import (
	"encoding/json"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

const (
	ReportPermissionsPolicyV1 = "m4-report-acl-v1"
	reportPermissionsVersion  = 1
)

var (
	reportAllowedRoles  = []string{"admin", "user", "viewer"}
	reportEvidenceRoles = []string{"admin", "user"}
)

// ReportActor is the caller identity frozen into report permissions.
type ReportActor struct {
	UserID    uint64
	Role      string
	TenantID  string
	Superuser bool
}

// ReportPermissions is the immutable authorization snapshot stored with a
// case report. Current callers are re-checked against their role and tenant.
type ReportPermissions struct {
	Version       int       `json:"version"`
	PolicyVersion string    `json:"policy_version"`
	DataScope     string    `json:"data_scope"`
	TenantID      string    `json:"tenant_id"`
	AllowedRoles  []string  `json:"allowed_roles"`
	EvidenceRoles []string  `json:"evidence_roles"`
	FrozenAt      time.Time `json:"frozen_at,omitempty"`
}

type FrozenCaseMember struct {
	EpisodeID      uint64    `json:"episode_id"`
	SignalKey      string    `json:"signal_key"`
	RuleName       string    `json:"rule_name"`
	Severity       string    `json:"severity"`
	State          string    `json:"state"`
	StartSec       int64     `json:"start_sec"`
	StartNsec      int32     `json:"start_nsec"`
	EndSec         *int64    `json:"end_sec,omitempty"`
	InstanceID     *uint64   `json:"instance_id,omitempty"`
	ObservedCount  uint64    `json:"observed_count"`
	LastObservedAt time.Time `json:"last_observed_at"`
}

type FrozenResourceMatch struct {
	EpisodeID     uint64  `json:"episode_id"`
	Role          string  `json:"role"`
	Revision      string  `json:"revision"`
	Status        string  `json:"status"`
	EntityType    string  `json:"entity_type,omitempty"`
	SourceSystem  string  `json:"source_system,omitempty"`
	CIID          *uint64 `json:"ci_id,omitempty"`
	CanonicalKey  string  `json:"canonical_key,omitempty"`
	PolicyVersion string  `json:"policy_version,omitempty"`
}

type FrozenPropagationEdge struct {
	From           string     `json:"from"`
	To             string     `json:"to"`
	Direction      string     `json:"direction,omitempty"`
	Source         string     `json:"source,omitempty"`
	RelationID     uint64     `json:"relation_id,omitempty"`
	FromNodeID     uint64     `json:"from_node_id,omitempty"`
	ToNodeID       uint64     `json:"to_node_id,omitempty"`
	FromCIID       *uint64    `json:"from_ci_id,omitempty"`
	ToCIID         *uint64    `json:"to_ci_id,omitempty"`
	RelationType   string     `json:"relation_type,omitempty"`
	SemanticsTag   string     `json:"semantics_tag,omitempty"`
	Hop            int        `json:"hop,omitempty"`
	EvidenceStatus string     `json:"evidence_status,omitempty"`
	EvidenceSource string     `json:"evidence_source,omitempty"`
	Confidence     *float64   `json:"confidence,omitempty"`
	ObservedAt     *time.Time `json:"observed_at,omitempty"`
}

// FrozenCaseContext snapshots the case version, anchor, member episodes,
// occurrence window, resource matches and propagation edges at report time.
type FrozenCaseContext struct {
	Version                int                     `json:"version"`
	CaseID                 uint64                  `json:"case_id"`
	CaseVersion            uint64                  `json:"case_version"`
	AnalysisVersion        int                     `json:"analysis_version"`
	Scope                  string                  `json:"scope"`
	PartitionKey           string                  `json:"partition_key"`
	Anchor                 string                  `json:"anchor"`
	FaultFamily            string                  `json:"fault_family"`
	Status                 string                  `json:"status"`
	Priority               string                  `json:"priority"`
	PeakPriority           string                  `json:"peak_priority"`
	MaxActiveSeverity      string                  `json:"max_active_severity"`
	PeakSeverity           string                  `json:"peak_severity"`
	OccurrenceWindowStart  time.Time               `json:"occurrence_window_start"`
	OccurrenceWindowEnd    time.Time               `json:"occurrence_window_end"`
	Members                []FrozenCaseMember      `json:"members"`
	Resources              []FrozenResourceMatch   `json:"resources"`
	PropagationEdges       []FrozenPropagationEdge `json:"propagation_edges"`
	PropagationEdgesStatus string                  `json:"propagation_edges_status"`
	PropagationIssues      []string                `json:"propagation_issues,omitempty"`
	FrozenAt               time.Time               `json:"frozen_at"`
}

func normalizeTenantID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "default"
	}
	return raw
}

func scopeDomain(scope string) string {
	scope = strings.TrimSpace(scope)
	if _, domain, ok := strings.Cut(scope, ":"); ok {
		return domain
	}
	return scope
}

func parseReportPermissions(rep *model.CaseReport) ReportPermissions {
	if rep != nil && strings.TrimSpace(rep.FrozenPermissionsJSON) != "" {
		var p ReportPermissions
		if json.Unmarshal([]byte(rep.FrozenPermissionsJSON), &p) == nil && len(p.AllowedRoles) > 0 {
			if len(p.EvidenceRoles) == 0 && len(p.AllowedRoles) > 0 {
				p.EvidenceRoles = append([]string(nil), reportEvidenceRoles...)
			}
			return p
		}
	}
	// Legacy reports had no snapshot. Treat them as default-tenant reports
	// readable by the read-only role matrix, never as cross-tenant data.
	scope := ""
	if rep != nil {
		scope = rep.Scope
	}
	tenant := "default"
	if scope != "" {
		tenant = scopeDomain(scope)
	}
	return ReportPermissions{
		Version: reportPermissionsVersion, PolicyVersion: "legacy",
		DataScope: scope, TenantID: tenant,
		AllowedRoles: append([]string(nil), reportAllowedRoles...), EvidenceRoles: append([]string(nil), reportEvidenceRoles...),
	}
}

func roleAllowed(role string, allowed []string) bool {
	role = strings.TrimSpace(role)
	if role != "admin" && role != "user" && role != "viewer" {
		return false
	}
	for _, r := range allowed {
		if r == role {
			return true
		}
	}
	return false
}

// ReportAccessAllowed re-checks the current caller against the immutable
// permission snapshot, report scope and tenant boundary.
func ReportAccessAllowed(rep *model.CaseReport, userID uint64, role, tenantID string, superuser bool) bool {
	if rep == nil || userID == 0 {
		return false
	}
	perms := parseReportPermissions(rep)
	if perms.DataScope != rep.Scope {
		return false
	}
	if !roleAllowed(role, perms.AllowedRoles) || !roleAllowed(role, reportAllowedRoles) {
		return false
	}
	if superuser {
		return true
	}
	tenant := normalizeTenantID(tenantID)
	if tenant != normalizeTenantID(perms.TenantID) {
		return false
	}
	if scopeDomain(rep.Scope) != tenant {
		return false
	}
	return true
}

// ReportEvidenceAccessAllowed additionally requires the evidence role matrix.
// Session ownership is still verified by the evidence reader.
func ReportEvidenceAccessAllowed(rep *model.CaseReport, userID uint64, role, tenantID string, superuser bool) bool {
	if !ReportAccessAllowed(rep, userID, role, tenantID, superuser) {
		return false
	}
	if superuser {
		return true
	}
	perms := parseReportPermissions(rep)
	return roleAllowed(role, perms.EvidenceRoles)
}

func buildFrozenPermissions(c *model.Case, actor ReportActor, now time.Time) string {
	tenant := normalizeTenantID(actor.TenantID)
	scope := ""
	if c != nil {
		scope = c.Scope
	}
	p := ReportPermissions{
		Version: reportPermissionsVersion, PolicyVersion: ReportPermissionsPolicyV1,
		DataScope: scope, TenantID: tenant,
		AllowedRoles:  append([]string(nil), reportAllowedRoles...),
		EvidenceRoles: append([]string(nil), reportEvidenceRoles...),
		FrozenAt:      now.UTC(),
	}
	b, _ := json.Marshal(p)
	return string(b)
}

func buildFrozenContext(c *model.Case, members []model.Episode, resources []model.ResourceMatch, propagation PropagationSnapshot, now time.Time) string {
	now = now.UTC()
	edges := propagation.Edges
	if edges == nil {
		edges = make([]FrozenPropagationEdge, 0)
	}
	status := propagation.Status
	if status == "" {
		status = PropagationStatusNotIntegrated
	}
	ctx := FrozenCaseContext{
		Version: 1, CaseID: c.ID, CaseVersion: c.RowVersion, AnalysisVersion: analysisVersionOf(c),
		Scope: c.Scope, PartitionKey: c.PartitionKey, Anchor: c.Anchor, FaultFamily: c.FaultFamily,
		Status: c.Status, Priority: c.Priority, PeakPriority: c.PeakPriority,
		MaxActiveSeverity: c.MaxActiveSeverity, PeakSeverity: c.PeakSeverity,
		OccurrenceWindowStart:  time.Unix(membersStart(members, c), 0).UTC(),
		OccurrenceWindowEnd:    now,
		Members:                make([]FrozenCaseMember, 0, len(members)),
		Resources:              make([]FrozenResourceMatch, 0, len(resources)),
		PropagationEdges:       edges,
		PropagationEdgesStatus: status,
		PropagationIssues:      propagation.Issues,
		FrozenAt:               now,
	}
	if c.ClosedAt != nil {
		ctx.OccurrenceWindowEnd = c.ClosedAt.UTC()
	}
	for _, ep := range members {
		ctx.Members = append(ctx.Members, FrozenCaseMember{
			EpisodeID: ep.ID, SignalKey: ep.SignalKey, RuleName: ep.RuleName, Severity: ep.Severity,
			State: ep.State, StartSec: ep.StartSec, StartNsec: ep.StartNsec, EndSec: ep.EndSec,
			InstanceID: ep.InstanceID, ObservedCount: ep.ObservedCount, LastObservedAt: ep.LastObservedAt,
		})
	}
	for _, r := range resources {
		ctx.Resources = append(ctx.Resources, FrozenResourceMatch{
			EpisodeID: r.EpisodeID, Role: r.Role, Revision: r.Revision, Status: r.Status,
			EntityType: r.EntityType, SourceSystem: r.SourceSystem, CIID: r.CIID,
			CanonicalKey: r.CanonicalKey, PolicyVersion: r.PolicyVersion,
		})
	}
	b, _ := json.Marshal(ctx)
	return string(b)
}

func analysisVersionOf(c *model.Case) int {
	if c == nil || c.AnalysisVersion < 1 {
		return 1
	}
	return c.AnalysisVersion
}

func baselineEvidenceCheck() model.EvidenceCheck {
	return model.EvidenceCheck{
		Version: 1, Status: "incomplete",
		RootCause: model.EvidenceReference{SourceIDs: []string{}, Status: "unverified", Issues: []string{"deterministic_baseline_only"}},
		Sources:   []model.EvidenceSource{},
		Issues:    []string{"deterministic_baseline_only", "no_ai_evidence_collection"},
	}
}

func nextAnalysisVersion(c *model.Case) int {
	return analysisVersionOf(c) + 1
}

func actorCanAccessScope(actor ReportActor, scope string) bool {
	if actor.Superuser {
		return true
	}
	tenant := normalizeTenantID(actor.TenantID)
	return tenant == normalizeTenantID(scopeDomain(scope))
}
