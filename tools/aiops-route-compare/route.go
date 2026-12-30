// Package main implements an offline Alertmanager route comparison tool for
// the AIOps M1.5 shadow-rollout preparation. It parses Alertmanager route
// trees (including nested routes, matchers, continue, grouping and inhibit
// rules) and compares the original routing result with the result after
// inserting sibling shadow routes at the top of the route tree.
package main

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the subset of Alertmanager configuration needed for offline
// routing and inhibition evaluation. Secrets and endpoints are intentionally
// not represented.
type Config struct {
	Route        Route         `yaml:"route"`
	Receivers    []Receiver    `yaml:"receivers"`
	InhibitRules []InhibitRule `yaml:"inhibit_rules"`
}

// Route mirrors Alertmanager's route node. GroupBy is a pointer so an
// explicit empty list (or ["..."]) can be distinguished from "not set, inherit
// from parent".
type Route struct {
	Receiver       string            `yaml:"receiver,omitempty"`
	GroupBy        *[]string         `yaml:"group_by,omitempty"`
	GroupWait      string            `yaml:"group_wait,omitempty"`
	GroupInterval  string            `yaml:"group_interval,omitempty"`
	RepeatInterval string            `yaml:"repeat_interval,omitempty"`
	Continue       bool              `yaml:"continue,omitempty"`
	Matchers       []string          `yaml:"matchers,omitempty"`
	Match          map[string]string `yaml:"match,omitempty"`
	MatchRE        map[string]string `yaml:"match_re,omitempty"`
	Routes         []Route           `yaml:"routes,omitempty"`
}

// Receiver records the receiver name and whether any notification integration
// inside it has send_resolved enabled.
type Receiver struct {
	Name         string `yaml:"name"`
	SendResolved bool   `yaml:"-"`
}

func (r *Receiver) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("receiver must be a mapping")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		if key == "name" {
			if err := val.Decode(&r.Name); err != nil {
				return err
			}
			continue
		}
		if !strings.HasSuffix(key, "_configs") || val.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range val.Content {
			var cfg struct {
				SendResolved bool `yaml:"send_resolved"`
			}
			if item.Kind == yaml.MappingNode {
				if err := item.Decode(&cfg); err != nil {
					return err
				}
				if cfg.SendResolved {
					r.SendResolved = true
				}
			}
		}
	}
	return nil
}

// InhibitRule mirrors Alertmanager's inhibition rule matchers.
type InhibitRule struct {
	SourceMatchers []string `yaml:"source_matchers,omitempty"`
	TargetMatchers []string `yaml:"target_matchers,omitempty"`
	Equal          []string `yaml:"equal,omitempty"`
}

type matcherOp string

const (
	matcherEq  matcherOp = "="
	matcherNeq matcherOp = "!="
	matcherRe  matcherOp = "=~"
	matcherNre matcherOp = "!~"
)

type Matcher struct {
	Name  string
	Op    matcherOp
	Value string
	re    *regexp.Regexp
	Raw   string
}

func (m Matcher) Matches(labels map[string]string) bool {
	got := labels[m.Name]
	switch m.Op {
	case matcherEq:
		return got == m.Value
	case matcherNeq:
		return got != m.Value
	case matcherRe:
		return m.re.MatchString(got)
	case matcherNre:
		return !m.re.MatchString(got)
	default:
		return false
	}
}

var matcherPattern = regexp.MustCompile(`^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*(=~|!~|!=|==|=)\s*(.+?)\s*$`)

// ParseMatcher parses one Alertmanager matcher expression. Values may be
// quoted with Go-style escapes or bare (legacy). Regex matchers are fully
// anchored, matching Alertmanager's `=~` / `!~` semantics.
func ParseMatcher(expr string) (Matcher, error) {
	m := matcherPattern.FindStringSubmatch(expr)
	if m == nil {
		return Matcher{}, fmt.Errorf("invalid matcher %q", expr)
	}
	raw := m[3]
	value := raw
	if strings.HasPrefix(raw, `"`) {
		if len(raw) < 2 || !strings.HasSuffix(raw, `"`) {
			return Matcher{}, fmt.Errorf("unterminated quoted matcher value in %q", expr)
		}
		v, err := strconv.Unquote(raw)
		if err != nil {
			return Matcher{}, fmt.Errorf("invalid quoted matcher value in %q: %w", expr, err)
		}
		value = v
	}
	op := matcherOp(m[2])
	if op == "==" {
		op = matcherEq
	}
	out := Matcher{Name: m[1], Op: op, Value: value, Raw: strings.TrimSpace(expr)}
	if out.Op == matcherRe || out.Op == matcherNre {
		re, err := regexp.Compile("^(?:" + value + ")$")
		if err != nil {
			return Matcher{}, fmt.Errorf("invalid regex matcher %q: %w", expr, err)
		}
		out.re = re
	}
	return out, nil
}

func compileMatchers(exprs []string, match, matchRE map[string]string) ([]Matcher, error) {
	out := make([]Matcher, 0, len(exprs)+len(match)+len(matchRE))
	for _, expr := range exprs {
		m, err := ParseMatcher(expr)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for _, name := range sortedKeys(match) {
		m, err := ParseMatcher(fmt.Sprintf("%s=%q", name, match[name]))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	for _, name := range sortedKeys(matchRE) {
		m, err := ParseMatcher(fmt.Sprintf("%s=~%q", name, matchRE[name]))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func allMatch(ms []Matcher, labels map[string]string) bool {
	for _, m := range ms {
		if !m.Matches(labels) {
			return false
		}
	}
	return true
}

type routeDefaults struct {
	receiver       string
	groupBy        *[]string
	groupWait      string
	groupInterval  string
	repeatInterval string
}

type compiledRoute struct {
	path           string
	matchers       []Matcher
	receiver       string
	groupBy        []string
	groupWait      string
	groupInterval  string
	repeatInterval string
	continueFlag   bool
	sendResolved   bool
	children       []*compiledRoute
}

// CompiledConfig is an evaluable Alertmanager configuration.
type CompiledConfig struct {
	root         *compiledRoute
	inhibitRules []compiledInhibitRule
	receivers    map[string]Receiver
}

type compiledInhibitRule struct {
	source []Matcher
	target []Matcher
	equal  []string
}

// NewCompiledConfig validates and compiles a Config.
func NewCompiledConfig(cfg Config) (*CompiledConfig, error) {
	receivers := make(map[string]Receiver, len(cfg.Receivers))
	for _, r := range cfg.Receivers {
		if r.Name == "" {
			return nil, fmt.Errorf("receiver with empty name")
		}
		receivers[r.Name] = r
	}
	root, err := compileRoute(&cfg.Route, "root", routeDefaults{}, receivers, 0)
	if err != nil {
		return nil, err
	}
	rules := make([]compiledInhibitRule, 0, len(cfg.InhibitRules))
	for i, rule := range cfg.InhibitRules {
		src, err := compileMatchers(rule.SourceMatchers, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("inhibit_rules[%d].source_matchers: %w", i, err)
		}
		dst, err := compileMatchers(rule.TargetMatchers, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("inhibit_rules[%d].target_matchers: %w", i, err)
		}
		if len(src) == 0 || len(dst) == 0 {
			return nil, fmt.Errorf("inhibit_rules[%d] requires source_matchers and target_matchers", i)
		}
		rules = append(rules, compiledInhibitRule{source: src, target: dst, equal: append([]string(nil), rule.Equal...)})
	}
	return &CompiledConfig{root: root, inhibitRules: rules, receivers: receivers}, nil
}

func compileRoute(r *Route, path string, inherited routeDefaults, receivers map[string]Receiver, depth int) (*compiledRoute, error) {
	if depth > 64 {
		return nil, fmt.Errorf("%s: route nesting exceeds 64 levels", path)
	}
	matchers, err := compileMatchers(r.Matchers, r.Match, r.MatchRE)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	eff := inherited
	if r.Receiver != "" {
		eff.receiver = r.Receiver
	}
	if eff.receiver == "" {
		return nil, fmt.Errorf("%s: no effective receiver", path)
	}
	if _, ok := receivers[eff.receiver]; !ok {
		return nil, fmt.Errorf("%s: receiver %q is not defined", path, eff.receiver)
	}
	if r.GroupBy != nil {
		eff.groupBy = r.GroupBy
	}
	if r.GroupWait != "" {
		eff.groupWait = r.GroupWait
	}
	if r.GroupInterval != "" {
		eff.groupInterval = r.GroupInterval
	}
	if r.RepeatInterval != "" {
		eff.repeatInterval = r.RepeatInterval
	}
	groupBy := resolveGroupBy(eff.groupBy)
	cr := &compiledRoute{
		path:           path,
		matchers:       matchers,
		receiver:       eff.receiver,
		groupBy:        groupBy,
		groupWait:      eff.groupWait,
		groupInterval:  eff.groupInterval,
		repeatInterval: eff.repeatInterval,
		continueFlag:   r.Continue,
		sendResolved:   receivers[eff.receiver].SendResolved,
		children:       make([]*compiledRoute, 0, len(r.Routes)),
	}
	for i := range r.Routes {
		childPath := fmt.Sprintf("routes[%d]", i)
		if path != "root" {
			childPath = path + "." + childPath
		}
		child, err := compileRoute(&r.Routes[i], childPath, eff, receivers, depth+1)
		if err != nil {
			return nil, err
		}
		cr.children = append(cr.children, child)
	}
	return cr, nil
}

func resolveGroupBy(groupBy *[]string) []string {
	if groupBy == nil {
		return []string{"..."}
	}
	if len(*groupBy) == 1 && (*groupBy)[0] == "..." {
		return []string{"..."}
	}
	out := append([]string(nil), (*groupBy)...)
	sort.Strings(out)
	return out
}

// MatchResult is one receiver delivery selected by Alertmanager routing.
type MatchResult struct {
	RoutePath      string   `json:"route_path"`
	Receiver       string   `json:"receiver"`
	GroupBy        []string `json:"group_by"`
	GroupKey       string   `json:"group_key"`
	GroupWait      string   `json:"group_wait"`
	GroupInterval  string   `json:"group_interval"`
	RepeatInterval string   `json:"repeat_interval"`
	SendResolved   bool     `json:"send_resolved"`
}

func (r *compiledRoute) match(labels map[string]string) []MatchResult {
	if !allMatch(r.matchers, labels) {
		return nil
	}
	var out []MatchResult
	for _, child := range r.children {
		if matched := child.match(labels); len(matched) > 0 {
			out = append(out, matched...)
			if !child.continueFlag {
				break
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	return []MatchResult{r.result(labels)}
}

func (r *compiledRoute) result(labels map[string]string) MatchResult {
	return MatchResult{
		RoutePath:      r.path,
		Receiver:       r.receiver,
		GroupBy:        append([]string(nil), r.groupBy...),
		GroupKey:       computeGroupKey(r.receiver, r.groupBy, labels),
		GroupWait:      r.groupWait,
		GroupInterval:  r.groupInterval,
		RepeatInterval: r.repeatInterval,
		SendResolved:   r.sendResolved,
	}
}

func computeGroupKey(receiver string, groupBy []string, labels map[string]string) string {
	names := groupBy
	if len(groupBy) == 1 && groupBy[0] == "..." {
		names = make([]string, 0, len(labels))
		for k := range labels {
			names = append(names, k)
		}
		sort.Strings(names)
	}
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, name+"="+labels[name])
	}
	return receiver + "|" + strings.Join(parts, ",")
}

// Match routes labels through the compiled config.
func (c *CompiledConfig) Match(labels map[string]string) []MatchResult {
	return c.root.match(labels)
}

// InhibitionState identifies the alert instance that inhibited a target.
type InhibitionState struct {
	RuleIndex int    `json:"rule_index"`
	SourceID  string `json:"source_id"`
}

// Inhibited returns the first active inhibition rule/source suppressing the
// target alert. sources are the currently firing alerts.
func (c *CompiledConfig) Inhibited(labels map[string]string, selfID string, sources []AlertState) *InhibitionState {
	for idx, rule := range c.inhibitRules {
		if !allMatch(rule.target, labels) {
			continue
		}
		for _, src := range sources {
			if src.Status != "firing" || src.ID == selfID {
				continue
			}
			if !allMatch(rule.source, src.Labels) {
				continue
			}
			equal := true
			for _, name := range rule.equal {
				if labels[name] != src.Labels[name] {
					equal = false
					break
				}
			}
			if equal {
				return &InhibitionState{RuleIndex: idx, SourceID: src.ID}
			}
		}
	}
	return nil
}
