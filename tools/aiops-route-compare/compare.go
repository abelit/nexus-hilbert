package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultBusinessReceiver = "hilbert-shadow-business"
	defaultControlReceiver  = "hilbert-shadow-control"
	defaultBusinessMatcher  = `severity=~"disaster|critical|important|warning|info"`
	defaultControlMatcher   = `severity="none"`
)

// ShadowOptions controls the candidate sibling routes inserted before the
// original route tree. Both use continue:true so the original route tree still
// evaluates normally and keeps selecting its original receivers.
type ShadowOptions struct {
	BusinessReceiver string `json:"business_receiver"`
	ControlReceiver  string `json:"control_receiver"`
	BusinessMatcher  string `json:"business_matcher"`
	ControlMatcher   string `json:"control_matcher"`
}

func (o ShadowOptions) normalized() ShadowOptions {
	if o.BusinessReceiver == "" {
		o.BusinessReceiver = defaultBusinessReceiver
	}
	if o.ControlReceiver == "" {
		o.ControlReceiver = defaultControlReceiver
	}
	if o.BusinessMatcher == "" {
		o.BusinessMatcher = defaultBusinessMatcher
	}
	if o.ControlMatcher == "" {
		o.ControlMatcher = defaultControlMatcher
	}
	return o
}

// AddShadowRoutes returns a deep-enough copy of cfg with the two shadow sibling
// routes inserted at the top of the route tree and placeholder receivers with
// send_resolved enabled. The original route tree and receivers remain intact.
func AddShadowRoutes(cfg Config, opts ShadowOptions) (Config, error) {
	opts = opts.normalized()
	if opts.BusinessReceiver == opts.ControlReceiver {
		return Config{}, fmt.Errorf("shadow business and control receivers must differ")
	}
	if _, err := ParseMatcher(opts.BusinessMatcher); err != nil {
		return Config{}, fmt.Errorf("business matcher: %w", err)
	}
	if _, err := ParseMatcher(opts.ControlMatcher); err != nil {
		return Config{}, fmt.Errorf("control matcher: %w", err)
	}
	existing := make(map[string]bool, len(cfg.Receivers))
	for _, r := range cfg.Receivers {
		existing[r.Name] = true
	}
	for _, name := range []string{opts.BusinessReceiver, opts.ControlReceiver} {
		if existing[name] {
			return Config{}, fmt.Errorf("shadow receiver %q already exists in config", name)
		}
	}
	out := cfg
	out.Receivers = append([]Receiver(nil), cfg.Receivers...)
	out.Receivers = append(out.Receivers,
		Receiver{Name: opts.BusinessReceiver, SendResolved: true},
		Receiver{Name: opts.ControlReceiver, SendResolved: true},
	)
	originalChildren := append([]Route(nil), cfg.Route.Routes...)
	shadowChildren := []Route{
		{Receiver: opts.BusinessReceiver, Matchers: []string{opts.BusinessMatcher}, Continue: true},
		{Receiver: opts.ControlReceiver, Matchers: []string{opts.ControlMatcher}, Continue: true},
	}
	out.Route.Routes = make([]Route, 0, len(originalChildren)+len(shadowChildren))
	out.Route.Routes = append(out.Route.Routes, shadowChildren...)
	out.Route.Routes = append(out.Route.Routes, originalChildren...)
	return out, nil
}

// LabelSet is one alert label instance for offline route comparison.
type LabelSet struct {
	Name                     string            `json:"name"`
	Labels                   map[string]string `json:"labels"`
	Status                   string            `json:"status,omitempty"`
	ExpectedOriginalReceiver string            `json:"expected_original_receiver,omitempty"`
	ExpectedRouteIndex       int               `json:"expected_route_index,omitempty"`
	ExpectedShadowReceivers  []string          `json:"expected_shadow_receivers,omitempty"`
	Source                   string            `json:"source,omitempty"`
}

// ReplayMatrix is the subset of M0 replay-rule-matrix.json needed by this tool.
type ReplayMatrix struct {
	Rules []struct {
		SampleID              string            `json:"sample_id"`
		Alertname             string            `json:"alertname"`
		Severity              string            `json:"severity"`
		ContractClass         string            `json:"contract_class"`
		ExpectedRouteReceiver string            `json:"expected_route_receiver"`
		SyntheticLabels       map[string]string `json:"synthetic_labels"`
	} `json:"rules"`
}

// RouteHit is a comparable canonical view of one matched route.
type RouteHit struct {
	RoutePath      string   `json:"route_path"`
	Receiver       string   `json:"receiver"`
	GroupKey       string   `json:"group_key"`
	GroupBy        []string `json:"group_by"`
	GroupWait      string   `json:"group_wait"`
	GroupInterval  string   `json:"group_interval"`
	RepeatInterval string   `json:"repeat_interval"`
	SendResolved   bool     `json:"send_resolved"`
}

func canonicalHit(m MatchResult) RouteHit {
	return RouteHit{
		RoutePath:      m.RoutePath,
		Receiver:       m.Receiver,
		GroupKey:       m.GroupKey,
		GroupBy:        append([]string(nil), m.GroupBy...),
		GroupWait:      m.GroupWait,
		GroupInterval:  m.GroupInterval,
		RepeatInterval: m.RepeatInterval,
		SendResolved:   m.SendResolved,
	}
}

func hitSignature(h RouteHit) string {
	return strings.Join([]string{
		h.Receiver, h.GroupKey, strings.Join(h.GroupBy, ","), h.GroupWait, h.GroupInterval, h.RepeatInterval, fmt.Sprint(h.SendResolved),
	}, "|")
}

func sortedHits(ms []MatchResult) []RouteHit {
	out := make([]RouteHit, 0, len(ms))
	for _, m := range ms {
		out = append(out, canonicalHit(m))
	}
	sort.SliceStable(out, func(i, j int) bool { return hitSignature(out[i]) < hitSignature(out[j]) })
	return out
}

// CheckResult compares one label set before and after adding shadow routes.
type CheckResult struct {
	Name                    string            `json:"name"`
	Labels                  map[string]string `json:"labels,omitempty"`
	Status                  string            `json:"status,omitempty"`
	Before                  []RouteHit        `json:"before"`
	AfterOriginal           []RouteHit        `json:"after_original"`
	Shadow                  []RouteHit        `json:"shadow"`
	ExpectedShadowReceivers []string          `json:"expected_shadow_receivers"`
	OriginalUnchanged       bool              `json:"original_unchanged"`
	GroupingUnchanged       bool              `json:"grouping_unchanged"`
	ShadowMatch             bool              `json:"shadow_match"`
	BaselineMismatch        bool              `json:"baseline_mismatch,omitempty"`
}

// CompareSummary aggregates invariant results over all checks.
type CompareSummary struct {
	TotalChecks                  int            `json:"total_checks"`
	OriginalReceiverChanges      int            `json:"original_receiver_changes"`
	OriginalGroupingChanges      int            `json:"original_grouping_changes"`
	ShadowBusinessHits           int            `json:"shadow_business_hits"`
	ShadowControlHits            int            `json:"shadow_control_hits"`
	ShadowMissingExpected        int            `json:"shadow_missing_expected"`
	ShadowUnexpectedHits         int            `json:"shadow_unexpected_hits"`
	BaselineReceiverMismatches   int            `json:"baseline_receiver_mismatches"`
	BaselineRouteIndexMismatches int            `json:"baseline_route_index_mismatches"`
	MissingOrUnknownSeverity     int            `json:"missing_or_unknown_severity"`
	ShadowHitBySeverity          map[string]int `json:"shadow_hit_by_severity"`
	BaselineReceiverCounts       map[string]int `json:"baseline_receiver_counts"`
}

// CompareReport is the machine-readable offline comparison result.
type CompareReport struct {
	Schema       string          `json:"schema"`
	ConfigPath   string          `json:"config_path,omitempty"`
	ConfigSHA256 string          `json:"config_sha256,omitempty"`
	ReplayPath   string          `json:"replay_path,omitempty"`
	ReplaySHA256 string          `json:"replay_sha256,omitempty"`
	Shadow       ShadowOptions   `json:"shadow"`
	Summary      CompareSummary  `json:"summary"`
	Invariants   map[string]bool `json:"invariants"`
	Checks       []CheckResult   `json:"checks,omitempty"`
	Violations   []string        `json:"violations"`
}

// ExpectedShadowReceivers classifies a label set for the default candidate
// shadow routes: exact five-level business severities map to business, exact
// "none" maps to control, and missing/unknown severity must map to neither.
// This intentionally mirrors Alertmanager's case-sensitive label matching.
func ExpectedShadowReceivers(labels map[string]string, opts ShadowOptions) []string {
	opts = opts.normalized()
	sev := labels["severity"]
	switch sev {
	case "disaster", "critical", "important", "warning", "info":
		return []string{opts.BusinessReceiver}
	case "none":
		return []string{opts.ControlReceiver}
	default:
		return nil
	}
}

func isShadowReceiver(name string, opts ShadowOptions) bool {
	return name == opts.BusinessReceiver || name == opts.ControlReceiver
}

// CompareLabelSets evaluates every label set against the original and
// shadow-enabled configs, returning per-check outcomes and aggregate summary.
func CompareLabelSets(original Config, opts ShadowOptions, sets []LabelSet) (*CompareReport, error) {
	opts = opts.normalized()
	beforeCfg, err := NewCompiledConfig(original)
	if err != nil {
		return nil, fmt.Errorf("original config: %w", err)
	}
	shadowConfig, err := AddShadowRoutes(original, opts)
	if err != nil {
		return nil, err
	}
	afterCfg, err := NewCompiledConfig(shadowConfig)
	if err != nil {
		return nil, fmt.Errorf("shadow config: %w", err)
	}
	report := &CompareReport{
		Schema: "aiops-m15-route-compare/v1",
		Shadow: opts,
		Invariants: map[string]bool{
			"original_delivery_unchanged":   true,
			"original_grouping_unchanged":   true,
			"shadow_only_added":             true,
			"baseline_expected_receiver":    true,
			"baseline_expected_route_index": true,
		},
		Violations: []string{},
	}
	report.Summary.ShadowHitBySeverity = map[string]int{}
	report.Summary.BaselineReceiverCounts = map[string]int{}
	for _, set := range sets {
		before := sortedHits(beforeCfg.Match(set.Labels))
		afterAll := sortedHits(afterCfg.Match(set.Labels))
		afterOriginal := make([]RouteHit, 0, len(afterAll))
		shadow := make([]RouteHit, 0, 2)
		for _, hit := range afterAll {
			if isShadowReceiver(hit.Receiver, opts) {
				shadow = append(shadow, hit)
			} else {
				afterOriginal = append(afterOriginal, hit)
			}
		}
		expected := ExpectedShadowReceivers(set.Labels, opts)
		actualShadow := make([]string, 0, len(shadow))
		for _, hit := range shadow {
			actualShadow = append(actualShadow, hit.Receiver)
		}
		sort.Strings(actualShadow)
		expected = append([]string(nil), expected...)
		sort.Strings(expected)
		origUnchanged := signaturesEqual(before, afterOriginal)
		groupingUnchanged := groupingEqualWithOriginalPaths(before, afterOriginal)
		shadowMatch := stringSlicesEqual(actualShadow, expected)
		check := CheckResult{
			Name:                    set.Name,
			Labels:                  copyLabels(set.Labels),
			Status:                  set.Status,
			Before:                  before,
			AfterOriginal:           afterOriginal,
			Shadow:                  shadow,
			ExpectedShadowReceivers: expected,
			OriginalUnchanged:       origUnchanged,
			GroupingUnchanged:       groupingUnchanged,
			ShadowMatch:             shadowMatch,
		}
		report.Summary.TotalChecks++
		report.Checks = append(report.Checks, check)
		if !origUnchanged {
			report.Summary.OriginalReceiverChanges++
			report.Invariants["original_delivery_unchanged"] = false
			report.Violations = append(report.Violations, fmt.Sprintf("%s: original receivers changed: before=%s after=%s", set.Name, sigs(before), sigs(afterOriginal)))
		}
		if !groupingUnchanged {
			report.Summary.OriginalGroupingChanges++
			report.Invariants["original_grouping_unchanged"] = false
			report.Violations = append(report.Violations, fmt.Sprintf("%s: original grouping changed", set.Name))
		}
		if !shadowMatch {
			if len(actualShadow) < len(expected) {
				report.Summary.ShadowMissingExpected += len(expected) - len(actualShadow)
			}
			if len(actualShadow) > len(expected) {
				report.Summary.ShadowUnexpectedHits += len(actualShadow) - len(expected)
			}
			if len(actualShadow) == len(expected) {
				report.Summary.ShadowMissingExpected++
				report.Summary.ShadowUnexpectedHits++
			}
			report.Invariants["shadow_only_added"] = false
			report.Violations = append(report.Violations, fmt.Sprintf("%s: shadow receivers got=%v want=%v", set.Name, actualShadow, expected))
		}
		for _, hit := range shadow {
			switch hit.Receiver {
			case opts.BusinessReceiver:
				report.Summary.ShadowBusinessHits++
			case opts.ControlReceiver:
				report.Summary.ShadowControlHits++
			}
			report.Summary.ShadowHitBySeverity[set.Labels["severity"]]++
		}
		sev := set.Labels["severity"]
		if sev != "disaster" && sev != "critical" && sev != "important" && sev != "warning" && sev != "info" && sev != "none" {
			report.Summary.MissingOrUnknownSeverity++
		}
		for _, hit := range before {
			report.Summary.BaselineReceiverCounts[hit.Receiver]++
		}
		if set.ExpectedOriginalReceiver != "" {
			found := false
			for _, hit := range before {
				if hit.Receiver == set.ExpectedOriginalReceiver {
					found = true
					break
				}
			}
			if !found {
				check.BaselineMismatch = true
				report.Summary.BaselineReceiverMismatches++
				report.Invariants["baseline_expected_receiver"] = false
				report.Violations = append(report.Violations, fmt.Sprintf("%s: baseline expected receiver %q not matched (got %s)", set.Name, set.ExpectedOriginalReceiver, sigs(before)))
			}
		}
		if set.ExpectedRouteIndex > 0 {
			wantPath := fmt.Sprintf("routes[%d]", set.ExpectedRouteIndex-1)
			found := false
			for _, hit := range before {
				if hit.RoutePath == wantPath {
					found = true
					break
				}
			}
			if !found {
				check.BaselineMismatch = true
				report.Summary.BaselineRouteIndexMismatches++
				report.Invariants["baseline_expected_route_index"] = false
				report.Violations = append(report.Violations, fmt.Sprintf("%s: baseline expected route index %d (%s) not matched (got %s)", set.Name, set.ExpectedRouteIndex, wantPath, sigs(before)))
			}
		}
		report.Checks[len(report.Checks)-1] = check
	}
	if len(report.Violations) == 0 {
		report.Violations = []string{}
	}
	return report, nil
}

// normalizeAfterPath maps a route path in the shadow-enabled config back to
// the corresponding path in the original config by subtracting the two
// prepended root sibling routes. Nested child indices are unchanged.
func normalizeAfterPath(path string) string {
	parts := strings.SplitN(path, ".", 2)
	if len(parts) == 0 || !strings.HasPrefix(parts[0], "routes[") || !strings.HasSuffix(parts[0], "]") {
		return path
	}
	n, err := strconv.Atoi(parts[0][len("routes[") : len(parts[0])-1])
	if err != nil || n < 2 {
		return path
	}
	first := fmt.Sprintf("routes[%d]", n-2)
	if len(parts) == 1 {
		return first
	}
	return first + "." + parts[1]
}

func originalHitSignature(h RouteHit, normalize bool) string {
	path := h.RoutePath
	if normalize {
		path = normalizeAfterPath(path)
	}
	return strings.Join([]string{
		path, h.Receiver, h.GroupKey, strings.Join(h.GroupBy, ","), h.GroupWait, h.GroupInterval, h.RepeatInterval, fmt.Sprint(h.SendResolved),
	}, "|")
}

func signaturesEqual(a, b []RouteHit) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if originalHitSignature(a[i], false) != originalHitSignature(b[i], true) {
			return false
		}
	}
	return true
}

func groupingEqualWithOriginalPaths(a, b []RouteHit) bool {
	return signaturesEqual(a, b)
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sigs(hits []RouteHit) string {
	if len(hits) == 0 {
		return "[]"
	}
	parts := make([]string, 0, len(hits))
	for _, h := range hits {
		parts = append(parts, h.Receiver+"@"+h.RoutePath)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func copyLabels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// LoadConfig reads an Alertmanager YAML config.
func LoadConfig(path string) (Config, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, "", err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, "", fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, sha256Hex(data), nil
}

// LabelsFromReplayMatrix turns M0 replay rules into firing/resolved label
// checks (one check per status per rule) plus two explicit missing/unknown
// severity probes. It validates the expected original receiver from M0 when
// present.
func LabelsFromReplayMatrix(path string) ([]LabelSet, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var matrix ReplayMatrix
	if err := json.Unmarshal(data, &matrix); err != nil {
		return nil, "", fmt.Errorf("parse %s: %w", path, err)
	}
	sets := make([]LabelSet, 0, len(matrix.Rules)*2+2)
	for _, rule := range matrix.Rules {
		for _, status := range []string{"firing", "resolved"} {
			sets = append(sets, LabelSet{
				Name:                     rule.SampleID + "/" + status,
				Labels:                   copyLabels(rule.SyntheticLabels),
				Status:                   status,
				ExpectedOriginalReceiver: rule.ExpectedRouteReceiver,
				Source:                   "replay-matrix",
			})
		}
	}
	sets = append(sets,
		LabelSet{Name: "edge-probe/missing-severity", Labels: map[string]string{"alertname": "MissingSeverityProbe", "environment": "prod", "ci_mon_alert_enabled": "1", "ci_mon_enabled": "1"}, Status: "firing", Source: "edge-probe"},
		LabelSet{Name: "edge-probe/unknown-severity", Labels: map[string]string{"alertname": "UnknownSeverityProbe", "severity": "unknown", "environment": "prod"}, Status: "firing", Source: "edge-probe"},
	)
	return sets, sha256Hex(data), nil
}

// LabelsFromJSONL loads explicit sanitized label sets from JSONL. Each line is
// a LabelSet JSON object. Real final labels can be fed here after an authorized
// read-only export strips PII.
func LabelsFromJSONL(path string) ([]LabelSet, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	var sets []LabelSet
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var set LabelSet
		if err := json.Unmarshal([]byte(line), &set); err != nil {
			return nil, "", fmt.Errorf("%s:%d: %w", path, i+1, err)
		}
		if set.Name == "" {
			return nil, "", fmt.Errorf("%s:%d: name is required", path, i+1)
		}
		if set.Labels == nil {
			set.Labels = map[string]string{}
		}
		if set.Status == "" {
			set.Status = "firing"
		}
		set.Source = "labels-jsonl"
		sets = append(sets, set)
	}
	return sets, sha256Hex(data), nil
}

// ParseRouteHitSetCSV reads M0 route-hit-set.csv rows as label sets with
// expected route index encoded as the expected receiver only when reachable.
// This helper is used by tests and offline validation of the baseline route
// tree rather than by the main shadow comparison.
func ParseRouteHitSetCSV(path string) ([]LabelSet, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("empty route hit set")
	}
	header := rows[0]
	idx := map[string]int{}
	for i, h := range header {
		idx[h] = i
	}
	out := make([]LabelSet, 0, len(rows)-1)
	for _, row := range rows[1:] {
		labels := map[string]string{}
		setField := func(col, label string) {
			val := row[idx[col]]
			if val != "" && val != "missing" && val != "none" {
				labels[label] = val
			}
		}
		setField("level", "level")
		setField("ci_mon_alert_enabled", "ci_mon_alert_enabled")
		setField("ci_mon_enabled", "ci_mon_enabled")
		switch row[idx["environment_class"]] {
		case "prod":
			labels["environment"] = "prod"
		case "dev_test_pre_uat":
			labels["environment"] = "dev"
		}
		out = append(out, LabelSet{
			Name:                     fmt.Sprintf("grid-%d", len(out)+1),
			Labels:                   labels,
			Status:                   "firing",
			ExpectedOriginalReceiver: row[idx["receiver"]],
			Source:                   "route-hit-set",
		})
	}
	return out, nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
