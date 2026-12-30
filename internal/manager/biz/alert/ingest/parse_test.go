package ingest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testBinding() SourceBinding {
	return SourceBinding{
		DomainID:       "default",
		OriginID:       "origin-a",
		Mode:           "shadow",
		ClusterUID:     "cluster-a",
		PolicyVersion:  "m1-shadow-v1",
		MappingVersion: MappingVersionAMv1,
	}
}

func parseJSON(t *testing.T, raw string, b SourceBinding, now time.Time) ParsedItem {
	t.Helper()
	return ParseAlert(json.RawMessage(raw), 0, b, now)
}

func TestParseBusinessAlert(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	item := parseJSON(t, `{
		"status":"firing",
		"labels":{"alertname":"MySQLInstanceDown","severity":" Critical ","level":"2","actionable":"true","category":"availability","signal":"errors","alert_name_cn":"数据库实例不可用(灾难)","instance":"db-01","environment":"prod"},
		"annotations":{"title":"DB down","summary":"db is down","description":"long desc","runbook_url":"https://runbooks.example.invalid/mysql"},
		"startsAt":"2026-12-29T08:00:00Z","endsAt":"0001-01-01T00:00:00Z","fingerprint":"0123456789abcdef"
	}`, testBinding(), now)
	if item.Kind != ItemBusiness || item.Business == nil {
		t.Fatalf("Kind=%v quarantine=%+v, want business", item.Kind, item.Quarantine)
	}
	b := item.Business
	if b.Scope != "shadow:default" || b.OriginID != "origin-a" || b.ClusterUID != "cluster-a" {
		t.Fatalf("binding fields = %+v", b)
	}
	if b.Severity != "critical" || b.RawSeverity != " Critical " {
		t.Fatalf("severity = %q raw=%q", b.Severity, b.RawSeverity)
	}
	if b.RawLevel == nil || *b.RawLevel != "2" || b.LevelConflict {
		t.Fatalf("level = %v conflict=%v", b.RawLevel, b.LevelConflict)
	}
	if b.Title != "DB down" || b.Summary != "db is down" || b.Description != "long desc" || b.RunbookURL == "" {
		t.Fatalf("mapped text = %+v", b)
	}
	if b.RuleName != "MySQLInstanceDown" || b.DisplayName != "数据库实例不可用(灾难)" {
		t.Fatalf("rule/display = %q/%q", b.RuleName, b.DisplayName)
	}
	if len(b.SignalKey) != 64 || len(b.EpisodeKey) != 64 || b.DedupeKey() != "prometheus:v1:"+b.SignalKey {
		t.Fatalf("keys wrong: %q/%q/%q", b.SignalKey, b.EpisodeKey, b.DedupeKey())
	}
	if b.FullLabels["instance"] != "db-01" {
		t.Fatal("full labels must be available for identity")
	}
	if b.ContextOnly {
		t.Fatal("critical actionable=true should not be context-only")
	}
}

func TestParseSeverityRoutingAndQuarantine(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	base := func(sev string) string {
		return `{"status":"firing","labels":{"alertname":"X","severity":"` + sev + `"},"startsAt":"2026-12-29T08:00:00Z"}`
	}
	if item := parseJSON(t, base("disaster"), testBinding(), now); item.Kind != ItemBusiness || item.Business.Severity != "disaster" {
		t.Fatalf("disaster item = %+v", item)
	}
	for _, bad := range []string{"error", "high", "bogus"} {
		item := parseJSON(t, base(bad), testBinding(), now)
		if item.Kind != ItemQuarantine || item.Quarantine.Reason != "unknown_severity" {
			t.Errorf("severity %q => kind=%v quarantine=%+v, want unknown_severity", bad, item.Kind, item.Quarantine)
		}
	}
	item := parseJSON(t, base(""), testBinding(), now)
	if item.Kind != ItemQuarantine || item.Quarantine.Reason != "missing_severity" {
		t.Errorf("empty severity => %+v, want missing_severity", item.Quarantine)
	}
	watchdog := parseJSON(t, `{"status":"firing","labels":{"alertname":"Watchdog","severity":"none"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if watchdog.Kind != ItemControl || watchdog.Control.ControlType != "watchdog" {
		t.Fatalf("watchdog = %+v", watchdog)
	}
	infoInhibitor := parseJSON(t, `{"status":"firing","labels":{"alertname":"InfoInhibitor","severity":"none"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if infoInhibitor.Kind != ItemControl || infoInhibitor.Control.ControlType != "info_inhibitor" {
		t.Fatalf("InfoInhibitor = %+v", infoInhibitor)
	}
	otherNone := parseJSON(t, `{"status":"firing","labels":{"alertname":"OtherControl","severity":"none"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if otherNone.Kind != ItemControl || otherNone.Control.ControlType != "unrecognized" {
		t.Fatalf("other none = %+v", otherNone)
	}
}

func TestParseLevelConflictAndActionable(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	conflict := parseJSON(t, `{"status":"firing","labels":{"alertname":"DiskCapacityWarning","severity":"warning","level":"0"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if conflict.Kind != ItemBusiness || !conflict.Business.LevelConflict || conflict.Business.Severity != "warning" {
		t.Fatalf("conflict item = %+v", conflict)
	}
	if !hasFlag(conflict.Business.QualityFlags, "level_conflict") {
		t.Fatalf("flags = %v, want level_conflict", conflict.Business.QualityFlags)
	}
	unknownLevel := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","level":"9"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if !hasFlag(unknownLevel.Business.QualityFlags, "level_unknown") || unknownLevel.Business.LevelConflict {
		t.Fatalf("unknown level flags = %v conflict=%v", unknownLevel.Business.QualityFlags, unknownLevel.Business.LevelConflict)
	}
	ctxOnly := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"critical","actionable":"false"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if !ctxOnly.Business.ContextOnly || !hasFlag(ctxOnly.Business.QualityFlags, "high_severity_actionable_conflict") {
		t.Fatalf("actionable=false flags=%v contextOnly=%v", ctxOnly.Business.QualityFlags, ctxOnly.Business.ContextOnly)
	}
	info := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"info"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if !info.Business.ContextOnly {
		t.Fatal("info must be context-only")
	}
	invalid := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","actionable":"maybe"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if !hasFlag(invalid.Business.QualityFlags, "actionable_invalid") {
		t.Fatalf("invalid actionable flags=%v", invalid.Business.QualityFlags)
	}
}

func TestParseTimingAndIdentity(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	a := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","instance":"n1"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	b := parseJSON(t, `{"status":"resolved","labels":{"instance":"n1","severity":"warning","alertname":"X"},"startsAt":"2026-12-29T10:00:00+02:00","endsAt":"2026-12-29T08:04:00Z"}`, testBinding(), now)
	if a.Business.EpisodeKey != b.Business.EpisodeKey || a.Business.SignalKey != b.Business.SignalKey {
		t.Fatal("same instant/timezone and label order must share keys")
	}
	if b.Business.EndEstimated || !b.Business.End.Equal(time.Date(2026, 12, 29, 8, 4, 0, 0, time.UTC)) {
		t.Fatalf("resolved end = %v estimated=%v", b.Business.End, b.Business.EndEstimated)
	}
	estimated := parseJSON(t, `{"status":"resolved","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if estimated.Kind != ItemBusiness || !estimated.Business.EndEstimated || !estimated.Business.End.Equal(now) {
		t.Fatalf("estimated end = %+v", estimated.Business)
	}
	early := parseJSON(t, `{"status":"resolved","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:00:00Z","endsAt":"2026-12-29T07:59:00Z"}`, testBinding(), now)
	if early.Kind != ItemQuarantine || early.Quarantine.Reason != "end_before_start" {
		t.Fatalf("early end = %+v", early.Quarantine)
	}
	future := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:10:00Z"}`, testBinding(), now)
	if future.Kind != ItemQuarantine || future.Quarantine.Reason != "start_in_future" {
		t.Fatalf("future start = %+v", future.Quarantine)
	}
	sentinel := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"0001-01-01T00:00:00Z"}`, testBinding(), now)
	if sentinel.Kind != ItemQuarantine || sentinel.Quarantine.Reason != "invalid_starts_at" {
		t.Fatalf("sentinel start = %+v", sentinel.Quarantine)
	}
}

func TestParseBindingClusterAndEnvironment(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	b := testBinding()
	b.ClusterUID = ""
	b.ClusterMap = map[string]string{"prod-a": "cluster-uid-a"}
	b.AllowedEnvironments = map[string]struct{}{"prod": {}}
	okItem := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","cluster":"prod-a","environment":"prod"},"startsAt":"2026-12-29T08:00:00Z"}`, b, now)
	if okItem.Kind != ItemBusiness || okItem.Business.ClusterUID != "cluster-uid-a" {
		t.Fatalf("cluster map item = %+v", okItem)
	}
	unknownCluster := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","cluster":"prod-b","environment":"prod"},"startsAt":"2026-12-29T08:00:00Z"}`, b, now)
	if unknownCluster.Kind != ItemQuarantine || unknownCluster.Quarantine.Reason != "cluster_unmappable" {
		t.Fatalf("unknown cluster = %+v", unknownCluster.Quarantine)
	}
	badEnv := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning","cluster":"prod-a","environment":"test"},"startsAt":"2026-12-29T08:00:00Z"}`, b, now)
	if badEnv.Kind != ItemQuarantine || badEnv.Quarantine.Reason != "environment_not_allowed" {
		t.Fatalf("bad env = %+v", badEnv.Quarantine)
	}
}

func TestParseRunbookValidation(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	item := parseJSON(t, `{"status":"firing","labels":{"alertname":"X","severity":"warning"},"annotations":{"runbook_url":"javascript:alert(1)"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now)
	if item.Kind != ItemBusiness || item.Business.RunbookURL != "" || !hasFlag(item.Business.QualityFlags, "runbook_url_invalid") {
		t.Fatalf("runbook item = %+v flags=%v", item.Business, item.Business.QualityFlags)
	}
}

func hasFlag(flags []string, want string) bool {
	for _, f := range flags {
		if f == want {
			return true
		}
	}
	return false
}

func TestMissingAlertnameAndStatus(t *testing.T) {
	now := time.Date(2026, 12, 29, 8, 5, 0, 0, time.UTC)
	if item := parseJSON(t, `{"status":"firing","labels":{"severity":"warning"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now); item.Quarantine == nil || item.Quarantine.Reason != "missing_alertname" {
		t.Errorf("missing alertname = %+v", item)
	}
	if item := parseJSON(t, `{"status":"weird","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-29T08:00:00Z"}`, testBinding(), now); item.Quarantine == nil || item.Quarantine.Reason != "invalid_status" {
		t.Errorf("bad status = %+v", item)
	}
	if item := parseJSON(t, `not-json`, testBinding(), now); item.Quarantine == nil || !strings.Contains(item.Quarantine.Reason, "invalid") {
		t.Errorf("bad json = %+v", item)
	}
}
