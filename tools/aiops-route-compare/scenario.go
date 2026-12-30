package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

// AlertState is one active alert in an offline routing scenario.
type AlertState struct {
	ID     string            `json:"id"`
	Labels map[string]string `json:"labels"`
	Status string            `json:"status"` // firing | resolved
}

// SilenceState models an Alertmanager silence snapshot at a point in time.
type SilenceState struct {
	ID       string   `json:"id"`
	Matchers []string `json:"matchers"`
	StartsAt string   `json:"starts_at,omitempty"`
	EndsAt   string   `json:"ends_at,omitempty"`
	Status   string   `json:"status,omitempty"` // active | expired | pending; empty means active
}

// ScenarioStep is one point-in-time snapshot of alerts and silences.
type ScenarioStep struct {
	Name     string         `json:"name"`
	At       string         `json:"at,omitempty"`
	Alerts   []AlertState   `json:"alerts"`
	Silences []SilenceState `json:"silences,omitempty"`
}

// Scenario is a sequence of snapshots used to verify parent fallback, nested
// routes, silences, inhibition and firing/resolved recovery behavior.
type Scenario struct {
	Name  string         `json:"name"`
	Steps []ScenarioStep `json:"steps"`
}

type Delivery struct {
	Receiver       string   `json:"receiver"`
	RoutePath      string   `json:"route_path"`
	GroupKey       string   `json:"group_key"`
	GroupBy        []string `json:"group_by"`
	GroupWait      string   `json:"group_wait"`
	GroupInterval  string   `json:"group_interval"`
	RepeatInterval string   `json:"repeat_interval"`
	SendResolved   bool     `json:"send_resolved"`
	Status         string   `json:"status"`
	Shadow         bool     `json:"shadow"`
}

type AlertEvaluation struct {
	ID                string           `json:"id"`
	Status            string           `json:"status"`
	SilencedBy        string           `json:"silenced_by,omitempty"`
	InhibitedBy       *InhibitionState `json:"inhibited_by,omitempty"`
	Suppressed        bool             `json:"suppressed"`
	Before            []Delivery       `json:"before"`
	AfterOriginal     []Delivery       `json:"after_original"`
	Shadow            []Delivery       `json:"shadow"`
	ExpectedShadow    []string         `json:"expected_shadow_receivers"`
	OriginalUnchanged bool             `json:"original_unchanged"`
	GroupingUnchanged bool             `json:"grouping_unchanged"`
	ShadowMatch       bool             `json:"shadow_match"`
}

type StepEvaluation struct {
	Name       string            `json:"name"`
	At         string            `json:"at,omitempty"`
	Alerts     []AlertEvaluation `json:"alerts"`
	Invariants map[string]bool   `json:"invariants"`
	Violations []string          `json:"violations"`
}

type ScenarioReport struct {
	Schema     string           `json:"schema"`
	Scenario   string           `json:"scenario"`
	Shadow     ShadowOptions    `json:"shadow"`
	Steps      []StepEvaluation `json:"steps"`
	Invariants map[string]bool  `json:"invariants"`
	Violations []string         `json:"violations"`
}

// LoadScenario reads a scenario JSON file.
func LoadScenario(path string) (*Scenario, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var sc Scenario
	if err := json.Unmarshal(data, &sc); err != nil {
		return nil, "", fmt.Errorf("parse %s: %w", path, err)
	}
	return &sc, sha256Hex(data), nil
}

func compileSilenceMatchers(silences []SilenceState, at time.Time) ([]compiledSilence, error) {
	out := make([]compiledSilence, 0, len(silences))
	for _, silence := range silences {
		status := silence.Status
		if status == "" {
			status = "active"
		}
		if status != "active" {
			continue
		}
		ms := make([]Matcher, 0, len(silence.Matchers))
		for _, expr := range silence.Matchers {
			m, err := ParseMatcher(expr)
			if err != nil {
				return nil, fmt.Errorf("silence %s: %w", silence.ID, err)
			}
			ms = append(ms, m)
		}
		if silence.StartsAt != "" {
			start, err := time.Parse(time.RFC3339, silence.StartsAt)
			if err != nil {
				return nil, fmt.Errorf("silence %s starts_at: %w", silence.ID, err)
			}
			if at.Before(start) {
				continue
			}
		}
		if silence.EndsAt != "" {
			end, err := time.Parse(time.RFC3339, silence.EndsAt)
			if err != nil {
				return nil, fmt.Errorf("silence %s ends_at: %w", silence.ID, err)
			}
			if !at.Before(end) {
				continue
			}
		}
		out = append(out, compiledSilence{id: silence.ID, matchers: ms})
	}
	return out, nil
}

type compiledSilence struct {
	id       string
	matchers []Matcher
}

func (s compiledSilence) matches(labels map[string]string) bool {
	return allMatch(s.matchers, labels)
}

// EvaluateScenario evaluates every scenario step against the original and
// shadow-enabled configs, applying silence and inhibition suppression before
// routing.
func EvaluateScenario(original Config, opts ShadowOptions, sc Scenario) (*ScenarioReport, error) {
	opts = opts.normalized()
	beforeCfg, err := NewCompiledConfig(original)
	if err != nil {
		return nil, fmt.Errorf("original config: %w", err)
	}
	shadowCfg, err := AddShadowRoutes(original, opts)
	if err != nil {
		return nil, err
	}
	afterCfg, err := NewCompiledConfig(shadowCfg)
	if err != nil {
		return nil, fmt.Errorf("shadow config: %w", err)
	}
	report := &ScenarioReport{
		Schema:   "aiops-m15-route-scenario/v1",
		Scenario: sc.Name,
		Shadow:   opts,
		Invariants: map[string]bool{
			"original_delivery_unchanged": true,
			"original_grouping_unchanged": true,
			"shadow_only_added":           true,
			"suppression_unchanged":       true,
		},
		Violations: []string{},
	}
	for stepIdx, step := range sc.Steps {
		var at time.Time
		if step.At != "" {
			parsed, err := time.Parse(time.RFC3339, step.At)
			if err != nil {
				return nil, fmt.Errorf("step %d at: %w", stepIdx, err)
			}
			at = parsed
		} else {
			at = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		silences, err := compileSilenceMatchers(step.Silences, at)
		if err != nil {
			return nil, err
		}
		sources := append([]AlertState(nil), step.Alerts...)
		stepEval := StepEvaluation{
			Name: step.Name,
			At:   step.At,
			Invariants: map[string]bool{
				"original_delivery_unchanged": true,
				"original_grouping_unchanged": true,
				"shadow_only_added":           true,
				"suppression_unchanged":       true,
			},
			Violations: []string{},
		}
		for _, alert := range step.Alerts {
			status := alert.Status
			if status == "" {
				status = "firing"
			}
			eval := AlertEvaluation{ID: alert.ID, Status: status}
			for _, silence := range silences {
				if silence.matches(alert.Labels) {
					eval.SilencedBy = silence.id
					break
				}
			}
			if eval.SilencedBy == "" {
				eval.InhibitedBy = beforeCfg.Inhibited(alert.Labels, alert.ID, sources)
			}
			eval.Suppressed = eval.SilencedBy != "" || eval.InhibitedBy != nil
			expected := ExpectedShadowReceivers(alert.Labels, opts)
			if eval.Suppressed {
				eval.ExpectedShadow = nil
				eval.OriginalUnchanged = true
				eval.GroupingUnchanged = true
				eval.ShadowMatch = true
				stepEval.Alerts = append(stepEval.Alerts, eval)
				continue
			}
			beforeHits := beforeCfg.Match(alert.Labels)
			afterHits := afterCfg.Match(alert.Labels)
			beforeDeliveries := deliveriesForStatus(beforeHits, status, opts, false)
			afterDeliveries := deliveriesForStatus(afterHits, status, opts, true)
			eval.AfterOriginal = filterNonShadow(afterDeliveries, opts)
			eval.Shadow = filterShadow(afterDeliveries, opts)
			eval.Before = beforeDeliveries
			eval.ExpectedShadow = expected
			eval.OriginalUnchanged = deliverySignaturesEqual(eval.Before, eval.AfterOriginal)
			eval.GroupingUnchanged = groupingSignaturesEqual(eval.Before, eval.AfterOriginal)
			actualShadow := shadowReceiverList(eval.Shadow)
			eval.ShadowMatch = stringSlicesEqual(actualShadow, sortedCopy(expected))
			if !eval.OriginalUnchanged {
				stepEval.Invariants["original_delivery_unchanged"] = false
				stepEval.Violations = append(stepEval.Violations, fmt.Sprintf("%s/%s: original deliveries changed", step.Name, alert.ID))
			}
			if !eval.GroupingUnchanged {
				stepEval.Invariants["original_grouping_unchanged"] = false
				stepEval.Violations = append(stepEval.Violations, fmt.Sprintf("%s/%s: original grouping changed", step.Name, alert.ID))
			}
			if !eval.ShadowMatch {
				stepEval.Invariants["shadow_only_added"] = false
				stepEval.Violations = append(stepEval.Violations, fmt.Sprintf("%s/%s: shadow receivers got=%v want=%v", step.Name, alert.ID, actualShadow, expected))
			}
			stepEval.Alerts = append(stepEval.Alerts, eval)
		}
		for k, v := range stepEval.Invariants {
			if !v {
				report.Invariants[k] = false
				report.Violations = append(report.Violations, stepEval.Violations...)
			}
		}
		sort.Strings(stepEval.Violations)
		report.Steps = append(report.Steps, stepEval)
	}
	sort.Strings(report.Violations)
	return report, nil
}

func deliveriesForStatus(hits []MatchResult, status string, opts ShadowOptions, after bool) []Delivery {
	out := make([]Delivery, 0, len(hits))
	for _, hit := range hits {
		if status == "resolved" && !hit.SendResolved {
			continue
		}
		if !after && isShadowReceiver(hit.Receiver, opts) {
			continue
		}
		if after && !isShadowReceiver(hit.Receiver, opts) {
			// Keep non-shadow receiver; Shadow flag set below.
		}
		out = append(out, Delivery{
			Receiver:       hit.Receiver,
			RoutePath:      hit.RoutePath,
			GroupKey:       hit.GroupKey,
			GroupBy:        append([]string(nil), hit.GroupBy...),
			GroupWait:      hit.GroupWait,
			GroupInterval:  hit.GroupInterval,
			RepeatInterval: hit.RepeatInterval,
			SendResolved:   hit.SendResolved,
			Status:         status,
			Shadow:         isShadowReceiver(hit.Receiver, opts) && after,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Receiver != out[j].Receiver {
			return out[i].Receiver < out[j].Receiver
		}
		return out[i].RoutePath < out[j].RoutePath
	})
	return out
}

func filterNonShadow(in []Delivery, opts ShadowOptions) []Delivery {
	out := make([]Delivery, 0, len(in))
	for _, d := range in {
		if !isShadowReceiver(d.Receiver, opts) {
			out = append(out, d)
		}
	}
	return out
}

func filterShadow(in []Delivery, opts ShadowOptions) []Delivery {
	out := make([]Delivery, 0, 2)
	for _, d := range in {
		if isShadowReceiver(d.Receiver, opts) {
			out = append(out, d)
		}
	}
	return out
}

func shadowReceiverList(in []Delivery) []string {
	out := make([]string, 0, len(in))
	for _, d := range in {
		out = append(out, d.Receiver)
	}
	sort.Strings(out)
	return out
}

func sortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func deliverySignature(d Delivery) string {
	return fmt.Sprintf("%s|%s|%v|%s|%s|%s", d.Receiver, d.GroupKey, d.GroupBy, d.GroupWait, d.GroupInterval, d.RepeatInterval)
}

func deliverySignaturesEqual(a, b []Delivery) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if deliverySignature(a[i]) != deliverySignature(b[i]) {
			return false
		}
	}
	return true
}

func groupingSignaturesEqual(a, b []Delivery) bool {
	return deliverySignaturesEqual(a, b)
}
