package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func mustConfig(t *testing.T, raw string) Config {
	t.Helper()
	var cfg Config
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}
	return cfg
}

func compiled(t *testing.T, cfg Config) *CompiledConfig {
	t.Helper()
	c, err := NewCompiledConfig(cfg)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return c
}

func TestMatcherSemantics(t *testing.T) {
	cases := []struct {
		expr   string
		labels map[string]string
		want   bool
	}{
		{`severity="critical"`, map[string]string{"severity": "critical"}, true},
		{`severity=="critical"`, map[string]string{"severity": "critical"}, true},
		{`severity="critical"`, map[string]string{"severity": "warning"}, false},
		{`severity="critical"`, map[string]string{}, false},
		{`severity=~"disaster|critical"`, map[string]string{"severity": "critical"}, true},
		{`severity=~"disaster|critical"`, map[string]string{"severity": "critical2"}, false},
		{`severity=~"disaster|critical"`, map[string]string{"severity": "xcriticalx"}, false},
		{`severity!="none"`, map[string]string{}, true},
		{`severity="none"`, map[string]string{}, false},
		{`level!~"4|5"`, map[string]string{"level": "0"}, true},
		{`level!~"4|5"`, map[string]string{"level": "5"}, false},
		{`ci_mon_enabled="1"`, map[string]string{"ci_mon_enabled": "1"}, true},
		{`alertname=~"MySQL.*"`, map[string]string{"alertname": "MySQLInstanceDown"}, true},
	}
	for _, tc := range cases {
		m, err := ParseMatcher(tc.expr)
		if err != nil {
			t.Fatalf("ParseMatcher(%q): %v", tc.expr, err)
		}
		if got := m.Matches(tc.labels); got != tc.want {
			t.Errorf("%s matches %v = %v, want %v", tc.expr, tc.labels, got, tc.want)
		}
	}
	for _, bad := range []string{"", "severity", "severity~~x", `severity="unterminated`, `severity=~"["`} {
		if _, err := ParseMatcher(bad); err == nil {
			t.Errorf("ParseMatcher(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestNestedRoutesParentFallbackContinueAndGrouping(t *testing.T) {
	cfg := mustConfig(t, `
route:
  receiver: root
  group_by: [alertname]
  group_wait: 10s
  group_interval: 1m
  repeat_interval: 12h
  routes:
    - receiver: team-a
      matchers: ['team="a"']
      group_by: [service]
      group_wait: 1m
      routes:
        - receiver: team-a-critical
          matchers: ['severity="critical"']
    - receiver: team-b
      matchers: ['team="b"']
      continue: true
    - receiver: team-all
      matchers: ['environment="prod"']
      continue: false
    - receiver: root
      continue: false
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
  - name: team-a
    webhook_configs: [{send_resolved: true}]
  - name: team-a-critical
    webhook_configs: [{send_resolved: true}]
  - name: team-b
    webhook_configs: [{send_resolved: true}]
  - name: team-all
    webhook_configs: [{send_resolved: true}]
`)
	c := compiled(t, cfg)
	receivers := func(labels map[string]string) []string {
		hits := c.Match(labels)
		out := make([]string, 0, len(hits))
		for _, h := range hits {
			out = append(out, h.Receiver)
		}
		return out
	}
	if got := receivers(map[string]string{"team": "a", "severity": "warning", "service": "pay", "alertname": "X"}); strings.Join(got, ",") != "team-a" {
		t.Fatalf("team-a warning receivers = %v", got)
	}
	hits := c.Match(map[string]string{"team": "a", "severity": "critical", "service": "pay", "alertname": "X"})
	if len(hits) != 1 || hits[0].Receiver != "team-a-critical" {
		t.Fatalf("nested critical hits = %+v", hits)
	}
	if hits[0].GroupBy[0] != "service" || hits[0].GroupWait != "1m" || hits[0].GroupInterval != "1m" || hits[0].RepeatInterval != "12h" {
		t.Fatalf("nested grouping inheritance = %+v", hits[0])
	}
	if hits[0].RoutePath != "routes[0].routes[0]" {
		t.Fatalf("nested route path = %q", hits[0].RoutePath)
	}
	if got := receivers(map[string]string{"team": "unknown"}); strings.Join(got, ",") != "root" {
		t.Fatalf("parent fallback = %v, want root", got)
	}
	if got := receivers(map[string]string{"team": "b", "environment": "prod"}); strings.Join(got, ",") != "team-b,team-all" {
		t.Fatalf("continue siblings = %v, want team-b,team-all", got)
	}
	if got := receivers(map[string]string{"team": "b", "environment": "dev"}); strings.Join(got, ",") != "team-b,root" {
		t.Fatalf("team-b dev receivers = %v, want team-b,root (continue reaches catch-all)", got)
	}
}

func TestShadowOverlayPreservesOriginalAndAddsExpectedReceivers(t *testing.T) {
	cfg := mustConfig(t, `
route:
  receiver: root
  group_by: [alertname]
  group_wait: 10s
  group_interval: 1m
  repeat_interval: 12h
  routes:
    - receiver: team-a
      matchers: ['team="a"']
    - receiver: team-no-resolved
      matchers: ['team="n"']
    - receiver: root
      continue: false
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
  - name: team-a
    webhook_configs: [{send_resolved: true}]
  - name: team-no-resolved
    webhook_configs: [{send_resolved: false}]
`)
	sets := []LabelSet{
		{Name: "business-critical", Labels: map[string]string{"alertname": "X", "team": "a", "severity": "critical"}, Status: "firing"},
		{Name: "business-warning-resolved", Labels: map[string]string{"alertname": "X", "team": "a", "severity": "warning"}, Status: "resolved"},
		{Name: "no-resolved-receiver", Labels: map[string]string{"alertname": "Y", "team": "n", "severity": "warning"}, Status: "resolved"},
		{Name: "control-none", Labels: map[string]string{"alertname": "Watchdog", "team": "a", "severity": "none"}, Status: "firing"},
		{Name: "missing-severity", Labels: map[string]string{"alertname": "Missing", "team": "a"}, Status: "firing"},
		{Name: "unknown-severity", Labels: map[string]string{"alertname": "Unknown", "team": "a", "severity": "emergency"}, Status: "firing"},
		{Name: "parent-fallback", Labels: map[string]string{"alertname": "Fallback", "team": "z", "severity": "critical"}, Status: "firing"},
	}
	report, err := CompareLabelSets(cfg, ShadowOptions{}, sets)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("violations = %v", report.Violations)
	}
	if report.Summary.OriginalReceiverChanges != 0 || report.Summary.OriginalGroupingChanges != 0 || report.Summary.ShadowMissingExpected != 0 || report.Summary.ShadowUnexpectedHits != 0 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	wantBusiness := 4 // critical firing + warning resolved + no-resolved-receiver resolved + parent-fallback firing
	if report.Summary.ShadowBusinessHits != wantBusiness {
		t.Fatalf("shadow business hits = %d, want %d (summary %+v)", report.Summary.ShadowBusinessHits, wantBusiness, report.Summary)
	}
	if report.Summary.ShadowControlHits != 1 {
		t.Fatalf("shadow control hits = %d, want 1", report.Summary.ShadowControlHits)
	}
	if report.Summary.MissingOrUnknownSeverity != 2 {
		t.Fatalf("missing/unknown checks = %d, want 2", report.Summary.MissingOrUnknownSeverity)
	}
	for _, check := range report.Checks {
		switch check.Name {
		case "no-resolved-receiver":
			if len(check.Shadow) != 1 || !check.Shadow[0].SendResolved {
				t.Fatalf("no-resolved shadow check = %+v", check)
			}
			if len(check.AfterOriginal) != 1 || check.AfterOriginal[0].SendResolved {
				t.Fatalf("original send_resolved=false must remain unchanged: %+v", check.AfterOriginal)
			}
			if len(check.Before) != 1 || check.Before[0].SendResolved {
				t.Fatalf("before send_resolved flag = %+v", check.Before)
			}
		case "missing-severity", "unknown-severity":
			if len(check.Shadow) != 0 {
				t.Fatalf("%s got shadow hits: %+v", check.Name, check.Shadow)
			}
		}
	}
}

func TestAddShadowRoutesRejectsDuplicateReceiverOrBadMatcher(t *testing.T) {
	cfg := mustConfig(t, `
route: {receiver: root}
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
  - name: hilbert-shadow-business
    webhook_configs: [{send_resolved: true}]
`)
	if _, err := AddShadowRoutes(cfg, ShadowOptions{}); err == nil {
		t.Fatal("expected duplicate shadow receiver error")
	}
	cfg2 := mustConfig(t, `
route: {receiver: root}
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
`)
	if _, err := AddShadowRoutes(cfg2, ShadowOptions{BusinessMatcher: `severity=~"["`}); err == nil {
		t.Fatal("expected invalid matcher error")
	}
}

func TestLabelsFromReplayMatrixAndJSONL(t *testing.T) {
	dir := t.TempDir()
	replay := filepath.Join(dir, "replay.json")
	if err := os.WriteFile(replay, []byte(`{
  "rules": [
    {"sample_id":"r001","severity":"critical","expected_route_receiver":"team-a","synthetic_labels":{"alertname":"A","severity":"critical","team":"a"}},
    {"sample_id":"r002","severity":"none","expected_route_receiver":"root","synthetic_labels":{"alertname":"Watchdog","severity":"none"}}
  ]
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sets, sha, err := LabelsFromReplayMatrix(replay)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(sha) != 64 || len(sets) != 2*2+2 {
		t.Fatalf("sets=%d sha=%q", len(sets), sha)
	}
	if sets[0].Status != "firing" || sets[1].Status != "resolved" || sets[0].ExpectedOriginalReceiver != "team-a" {
		t.Fatalf("sets = %+v", sets[:2])
	}
	labels := filepath.Join(dir, "labels.jsonl")
	if err := os.WriteFile(labels, []byte("# comment\n{\"name\":\"real-1\",\"labels\":{\"alertname\":\"A\",\"severity\":\"warning\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	labelSets, _, err := LabelsFromJSONL(labels)
	if err != nil {
		t.Fatalf("labels: %v", err)
	}
	if len(labelSets) != 1 || labelSets[0].Name != "real-1" || labelSets[0].Status != "firing" {
		t.Fatalf("label sets = %+v", labelSets)
	}
}

func TestShadowFragmentSanitized(t *testing.T) {
	fragment := ShadowFragment(ShadowOptions{})
	for _, want := range []string{
		"hilbert-shadow-business",
		"hilbert-shadow-control",
		"send_resolved: true",
		"continue: true",
		`severity=~"disaster|critical|important|warning|info"`,
		`severity="none"`,
		"<ALERTMANAGER_SECRET_DIR>/hilbert-shadow-webhook-token",
	} {
		if !strings.Contains(fragment, want) {
			t.Errorf("fragment missing %q", want)
		}
	}
	if strings.Contains(fragment, "secret-token") || strings.Contains(fragment, "Authorization:") {
		t.Error("fragment unexpectedly contains a credential value")
	}
}

func TestShadowOverlayDetectsRootFallbackRisk(t *testing.T) {
	cfg := mustConfig(t, `
route:
  receiver: root
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
`)
	report, err := CompareLabelSets(cfg, ShadowOptions{}, []LabelSet{{
		Name: "root-fallback", Labels: map[string]string{"alertname": "X", "severity": "critical"}, Status: "firing",
	}})
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if report.Invariants["original_delivery_unchanged"] {
		t.Fatal("expected root fallback risk to be reported when no catch-all route exists")
	}
	if len(report.Violations) == 0 {
		t.Fatal("expected violation for root fallback change")
	}
}
