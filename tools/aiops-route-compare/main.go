// Command aiops-route-compare performs the M1.5 offline Alertmanager route
// comparison without contacting a live cluster or modifying any configuration.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

type PrepReport struct {
	Schema         string          `json:"schema"`
	ConfigPath     string          `json:"config_path"`
	ConfigSHA256   string          `json:"config_sha256"`
	ReplayPath     string          `json:"replay_path,omitempty"`
	ReplaySHA256   string          `json:"replay_sha256,omitempty"`
	LabelsPath     string          `json:"labels_path,omitempty"`
	LabelsSHA256   string          `json:"labels_sha256,omitempty"`
	HitSetPath     string          `json:"route_hit_set_path,omitempty"`
	HitSetSHA256   string          `json:"route_hit_set_sha256,omitempty"`
	ScenarioPath   string          `json:"scenario_path,omitempty"`
	ScenarioSHA256 string          `json:"scenario_sha256,omitempty"`
	Shadow         ShadowOptions   `json:"shadow"`
	RouteCompare   *CompareReport  `json:"route_compare,omitempty"`
	Scenario       *ScenarioReport `json:"scenario,omitempty"`
	Invariants     map[string]bool `json:"invariants"`
	Violations     []string        `json:"violations"`
}

func main() {
	var (
		configPath       = flag.String("config", "", "path to sanitized Alertmanager config YAML (required)")
		replayPath       = flag.String("replay", "", "path to M0 replay-rule-matrix.json")
		labelsPath       = flag.String("labels", "", "path to sanitized label sets JSONL")
		hitSetPath       = flag.String("route-hit-set", "", "path to M0 route-hit-set.csv grid")
		scenarioPath     = flag.String("scenario", "", "path to offline scenario JSON")
		outPath          = flag.String("out", "", "write JSON report to path instead of stdout")
		fragmentPath     = flag.String("write-fragment", "", "write a sanitized candidate Alertmanager route/receiver fragment to path")
		details          = flag.Bool("details", false, "include per-check details in JSON output")
		businessReceiver = flag.String("business-receiver", defaultBusinessReceiver, "shadow business receiver name")
		controlReceiver  = flag.String("control-receiver", defaultControlReceiver, "shadow control receiver name")
		businessMatcher  = flag.String("business-matcher", defaultBusinessMatcher, "shadow business route matcher")
		controlMatcher   = flag.String("control-matcher", defaultControlMatcher, "shadow control route matcher")
	)
	flag.Parse()
	if strings.TrimSpace(*configPath) == "" {
		fail("--config is required")
	}
	if *replayPath == "" && *labelsPath == "" && *hitSetPath == "" {
		fail("at least one of --replay, --labels or --route-hit-set is required")
	}
	opts := ShadowOptions{
		BusinessReceiver: *businessReceiver,
		ControlReceiver:  *controlReceiver,
		BusinessMatcher:  *businessMatcher,
		ControlMatcher:   *controlMatcher,
	}.normalized()
	cfg, cfgSHA, err := LoadConfig(*configPath)
	if err != nil {
		fail("load config: %v", err)
	}
	report := &PrepReport{
		Schema:       "aiops-m15-offline-prep/v1",
		ConfigPath:   *configPath,
		ConfigSHA256: cfgSHA,
		Shadow:       opts,
		Invariants:   map[string]bool{},
		Violations:   []string{},
	}
	labels := []LabelSet{}
	if *replayPath != "" {
		sets, sha, err := LabelsFromReplayMatrix(*replayPath)
		if err != nil {
			fail("load replay matrix: %v", err)
		}
		report.ReplayPath = *replayPath
		report.ReplaySHA256 = sha
		labels = append(labels, sets...)
	}
	if *labelsPath != "" {
		sets, sha, err := LabelsFromJSONL(*labelsPath)
		if err != nil {
			fail("load labels: %v", err)
		}
		report.LabelsPath = *labelsPath
		report.LabelsSHA256 = sha
		labels = append(labels, sets...)
	}
	if *hitSetPath != "" {
		raw, err := os.ReadFile(*hitSetPath)
		if err != nil {
			fail("load route hit set: %v", err)
		}
		sets, err := ParseRouteHitSetCSV(*hitSetPath)
		if err != nil {
			fail("parse route hit set: %v", err)
		}
		report.HitSetPath = *hitSetPath
		report.HitSetSHA256 = sha256Hex(raw)
		labels = append(labels, sets...)
	}
	routeReport, err := CompareLabelSets(cfg, opts, labels)
	if err != nil {
		fail("compare routes: %v", err)
	}
	routeReport.ConfigPath = *configPath
	routeReport.ConfigSHA256 = cfgSHA
	routeReport.ReplayPath = report.ReplayPath
	routeReport.ReplaySHA256 = report.ReplaySHA256
	report.RouteCompare = routeReport
	for k, v := range routeReport.Invariants {
		report.Invariants[k] = v
	}
	report.Violations = append(report.Violations, routeReport.Violations...)
	if *scenarioPath != "" {
		sc, sha, err := LoadScenario(*scenarioPath)
		if err != nil {
			fail("load scenario: %v", err)
		}
		scReport, err := EvaluateScenario(cfg, opts, *sc)
		if err != nil {
			fail("evaluate scenario: %v", err)
		}
		report.ScenarioPath = *scenarioPath
		report.ScenarioSHA256 = sha
		report.Scenario = scReport
		for k, v := range scReport.Invariants {
			if existing, ok := report.Invariants[k]; !ok || existing {
				report.Invariants[k] = v
			}
		}
		report.Violations = append(report.Violations, scReport.Violations...)
	}
	if !*details {
		report.RouteCompare.Checks = nil
	}
	sort.Strings(report.Violations)
	if len(report.Violations) == 0 {
		report.Violations = []string{}
	}
	blob, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fail("marshal report: %v", err)
	}
	blob = append(blob, '\n')
	if *outPath != "" {
		if err := os.WriteFile(*outPath, blob, 0o600); err != nil {
			fail("write report: %v", err)
		}
	} else {
		if _, err := os.Stdout.Write(blob); err != nil {
			fail("write stdout: %v", err)
		}
	}
	if *fragmentPath != "" {
		fragment := ShadowFragment(opts)
		if err := os.WriteFile(*fragmentPath, []byte(fragment), 0o600); err != nil {
			fail("write fragment: %v", err)
		}
	}
	if len(report.Violations) > 0 {
		os.Exit(1)
	}
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "aiops-route-compare: "+format+"\n", args...)
	os.Exit(2)
}

// ShadowFragment returns a sanitized Alertmanager receiver/route snippet.
// Credentials and mounted secret paths are placeholders and must be supplied
// from the deployment's secret mechanism; never commit a real bearer token.
func ShadowFragment(opts ShadowOptions) string {
	opts = opts.normalized()
	return fmt.Sprintf(`# Candidate Alertmanager fragment for M1.5 shadow reception (do not apply until gates pass).
# Insert the two routes at the TOP of route.routes so continue:true preserves
# the entire original route tree and its receivers. Replace the placeholder
# credentials file path with the mounted Alertmanager secret file that holds
# the Hilbert webhook bearer token; never place a token in this file.
receivers:
  - name: %s
    webhook_configs:
      - url: "https://nxhilbert.aiops.cgzair.com/api/v1/alerts/webhook/alertmanager"
        send_resolved: true
        http_config:
          authorization:
            type: Bearer
            credentials_file: "<ALERTMANAGER_SECRET_DIR>/hilbert-shadow-webhook-token"
  - name: %s
    webhook_configs:
      - url: "https://nxhilbert.aiops.cgzair.com/api/v1/alerts/webhook/alertmanager"
        send_resolved: true
        http_config:
          authorization:
            type: Bearer
            credentials_file: "<ALERTMANAGER_SECRET_DIR>/hilbert-shadow-webhook-token"

route:
  routes:
    - receiver: %s
      matchers:
        - '%s'
      continue: true
    - receiver: %s
      matchers:
        - '%s'
      continue: true
`, opts.BusinessReceiver, opts.ControlReceiver, opts.BusinessReceiver, opts.BusinessMatcher, opts.ControlReceiver, opts.ControlMatcher)
}
