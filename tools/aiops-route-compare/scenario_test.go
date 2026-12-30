package main

import (
	"testing"
)

func TestScenarioSilenceInhibitionAndRecovery(t *testing.T) {
	cfg := mustConfig(t, `
route:
  receiver: root
  group_by: [alertname]
  group_wait: 10s
  group_interval: 1m
  repeat_interval: 12h
  routes:
    - receiver: root
      continue: false
receivers:
  - name: root
    webhook_configs: [{send_resolved: true}]
inhibit_rules:
  - source_matchers: ['level="0"']
    target_matchers: ['level="1"']
    equal: [instance, alertname]
`)
	source := map[string]string{"alertname": "MySQLInstanceDown", "severity": "critical", "level": "0", "instance": "db-1"}
	target := map[string]string{"alertname": "MySQLInstanceDown", "severity": "warning", "level": "1", "instance": "db-1"}
	sc := Scenario{
		Name: "inhibition-and-recovery",
		Steps: []ScenarioStep{
			{
				Name: "source-firing-target-inhibited",
				At:   "2026-12-30T00:00:00Z",
				Alerts: []AlertState{
					{ID: "source", Labels: source, Status: "firing"},
					{ID: "target", Labels: target, Status: "firing"},
				},
			},
			{
				Name: "source-resolved-target-resumes",
				At:   "2026-12-30T00:05:00Z",
				Alerts: []AlertState{
					{ID: "source", Labels: source, Status: "resolved"},
					{ID: "target", Labels: target, Status: "firing"},
				},
			},
			{
				Name: "target-resolved",
				At:   "2026-12-30T00:10:00Z",
				Alerts: []AlertState{
					{ID: "target", Labels: target, Status: "resolved"},
				},
			},
			{
				Name: "silenced-target-firing",
				At:   "2026-12-30T00:20:00Z",
				Alerts: []AlertState{
					{ID: "target", Labels: target, Status: "firing"},
				},
				Silences: []SilenceState{
					{ID: "maint-1", Matchers: []string{`alertname="MySQLInstanceDown"`}, StartsAt: "2026-12-30T00:15:00Z", EndsAt: "2026-12-30T00:30:00Z"},
				},
			},
		},
	}
	report, err := EvaluateScenario(cfg, ShadowOptions{}, sc)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if len(report.Violations) != 0 {
		t.Fatalf("violations = %v", report.Violations)
	}
	for _, v := range report.Invariants {
		if !v {
			t.Fatalf("invariant failed: %+v", report.Invariants)
		}
	}
	alerts := func(step int) map[string]AlertEvaluation {
		out := map[string]AlertEvaluation{}
		for _, a := range report.Steps[step].Alerts {
			out[a.ID] = a
		}
		return out
	}
	s0 := alerts(0)
	if !s0["target"].Suppressed || s0["target"].InhibitedBy == nil || s0["target"].InhibitedBy.SourceID != "source" {
		t.Fatalf("step0 target should be inhibited: %+v", s0["target"])
	}
	if s0["source"].Suppressed || len(s0["source"].Before) != 1 || len(s0["source"].Shadow) != 1 || s0["source"].Shadow[0].Receiver != defaultBusinessReceiver {
		t.Fatalf("step0 source deliveries = %+v", s0["source"])
	}
	s1 := alerts(1)
	if s1["target"].Suppressed || len(s1["target"].Before) != 1 || len(s1["target"].Shadow) != 1 || s1["target"].Shadow[0].Receiver != defaultBusinessReceiver {
		t.Fatalf("step1 target should resume with original+shadow: %+v", s1["target"])
	}
	if s1["source"].Status != "resolved" || len(s1["source"].Shadow) != 1 || !s1["source"].Shadow[0].SendResolved {
		t.Fatalf("step1 resolved source should reach shadow with send_resolved: %+v", s1["source"])
	}
	s2 := alerts(2)
	if s2["target"].Status != "resolved" || len(s2["target"].Before) != 1 || len(s2["target"].Shadow) != 1 {
		t.Fatalf("step2 resolved target deliveries = %+v", s2["target"])
	}
	s3 := alerts(3)
	if !s3["target"].Suppressed || s3["target"].SilencedBy != "maint-1" || len(s3["target"].AfterOriginal) != 0 || len(s3["target"].Shadow) != 0 {
		t.Fatalf("step3 silenced target = %+v", s3["target"])
	}
}
