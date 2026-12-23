package ci

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// aclMetrics exports RFC-013 access-control decisions, the active policy
// version and access-audit write failures. Labels are closed sets: mode,
// action and allow/deny only. No user, email, CI id or model id labels.
type aclMetrics struct {
	decisions        *prometheus.CounterVec
	policyVersion    prometheus.Gauge
	auditWriteErrors prometheus.Counter
}

func newACLMetrics(reg prometheus.Registerer) *aclMetrics {
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	m := &aclMetrics{
		decisions: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "nexus_hilbert_cmdb_acl_decisions_total",
				Help: "Total CMDB ACL authorization decisions by mode (off|shadow|enforce), action and result (allow|deny).",
			},
			[]string{"mode", "action", "result"},
		),
		policyVersion: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "nexus_hilbert_cmdb_acl_policy_version",
				Help: "Latest observed CMDB ACL policy version marker.",
			},
		),
		auditWriteErrors: prometheus.NewCounter(
			prometheus.CounterOpts{
				Name: "nexus_hilbert_cmdb_audit_write_errors_total",
				Help: "Total failed CMDB access-audit writes.",
			},
		),
	}
	reg.MustRegister(m.decisions, m.policyVersion, m.auditWriteErrors)
	return m
}

// WithACLMetrics wires access-control metrics onto reg. It is optional; unit
// tests and CLI commands that do not serve /metrics leave it unset.
func (u *Usecase) WithACLMetrics(reg prometheus.Registerer) *Usecase {
	if u == nil {
		return nil
	}
	u.aclMetrics = newACLMetrics(reg)
	return u
}

func (u *Usecase) recordACLDecision(decision *ACLDecision, action string) {
	if u == nil || u.aclMetrics == nil || decision == nil {
		return
	}
	mode := string(NormalizeACLMode(string(decision.Mode)))
	result := "deny"
	if decision.Allowed {
		result = "allow"
	}
	u.aclMetrics.decisions.WithLabelValues(mode, normalizedACLMetricAction(action), result).Inc()
}

func (u *Usecase) recordACLPolicyVersion(version model.ID) {
	if u == nil || u.aclMetrics == nil {
		return
	}
	u.aclMetrics.policyVersion.Set(float64(version))
}

func (u *Usecase) recordAuditWriteError() {
	if u == nil || u.aclMetrics == nil {
		return
	}
	u.aclMetrics.auditWriteErrors.Inc()
}

func normalizedACLMetricAction(action string) string {
	action = strings.ToLower(strings.TrimSpace(action))
	if validACLActions[action] {
		return action
	}
	return "other"
}
