package ingest

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
)

const (
	maxStartSkew = 2 * time.Minute
	maxStartAge  = 30 * 24 * time.Hour
)

type rawAlert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     string            `json:"startsAt"`
	EndsAt       string            `json:"endsAt"`
	GeneratorURL string            `json:"generatorURL"`
	Fingerprint  string            `json:"fingerprint"`
}

// ParseAlert parses and classifies one webhook alert item. It never trusts
// receiver/groupKey/URL for scope or identity; only the server binding and the
// full raw labels determine keys.
func ParseAlert(raw json.RawMessage, index int, binding SourceBinding, now time.Time) ParsedItem {
	quarantine := func(reason, summary string) ParsedItem {
		return ParsedItem{Index: index, Kind: ItemQuarantine, Quarantine: &QuarantineEntry{Index: index, Reason: reason, Summary: truncateRunes(summary, 120)}}
	}
	var rec rawAlert
	if err := json.Unmarshal(raw, &rec); err != nil {
		return quarantine("invalid_alert_json", "malformed alert object")
	}
	labels := rec.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	annotations := rec.Annotations
	if annotations == nil {
		annotations = map[string]string{}
	}
	alertname := strings.TrimSpace(labels["alertname"])
	if alertname == "" {
		return quarantine("missing_alertname", "")
	}
	if len(alertname) > 512 || totalLabelBytes(labels) > 64*1024 {
		return quarantine("identity_field_too_long", alertname)
	}
	for k, v := range labels {
		if len(k) > 256 || len(v) > 8192 {
			return quarantine("identity_field_too_long", alertname)
		}
	}
	status := strings.ToLower(strings.TrimSpace(rec.Status))
	if status != "firing" && status != "resolved" {
		return quarantine("invalid_status", rec.Status)
	}
	start, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(rec.StartsAt))
	if err != nil || start.IsZero() || start.UTC().Year() <= 1 {
		return quarantine("invalid_starts_at", rec.StartsAt)
	}
	start = start.UTC()
	if start.After(now.Add(maxStartSkew)) {
		return quarantine("start_in_future", "")
	}
	if start.Before(now.Add(-maxStartAge)) {
		return quarantine("start_too_old", "")
	}
	clusterUID, reason := resolveCluster(labels, binding)
	if reason != "" {
		return quarantine(reason, "")
	}
	if len(binding.AllowedEnvironments) > 0 {
		env := strings.ToLower(strings.TrimSpace(labels["environment"]))
		if _, ok := binding.AllowedEnvironments[env]; !ok {
			return quarantine("environment_not_allowed", labels["environment"])
		}
	}

	rawSeverity := labels["severity"]
	norm := strings.ToLower(strings.TrimSpace(rawSeverity))
	isControl := norm == "none"
	canonical := ""
	if !isControl {
		for _, sev := range notify.BusinessSeverities() {
			if norm == string(sev) {
				canonical = norm
				break
			}
		}
		if canonical == "" {
			if strings.TrimSpace(rawSeverity) == "" {
				return quarantine("missing_severity", "")
			}
			return quarantine("unknown_severity", rawSeverity)
		}
	}

	mappingVersion := binding.MappingVersion
	if mappingVersion == "" {
		mappingVersion = MappingVersionAMv1
	}
	policyVersion := binding.PolicyVersion
	if policyVersion == "" {
		policyVersion = "m1-shadow-v1"
	}
	signalKey := SignalKey(binding.DomainID, binding.OriginID, clusterUID, labels)
	episodeKey := EpisodeKey(signalKey, start)

	rawLevel, hasLevel := labels["level"]
	var rawLevelPtr *string
	if hasLevel {
		lv := rawLevel
		rawLevelPtr = &lv
	}

	// End time is relevant only for resolved items; firing endsAt is ignored.
	end := time.Time{}
	endEstimated := false
	if status == "resolved" {
		end, endEstimated, reason = resolveEnd(rec.EndsAt, start, now)
		if reason != "" {
			return quarantine(reason, rec.EndsAt)
		}
	}

	if isControl {
		flags := []string{}
		controlType := "unrecognized"
		switch alertname {
		case "Watchdog":
			controlType = "watchdog"
		case "InfoInhibitor":
			controlType = "info_inhibitor"
		}
		return ParsedItem{
			Index: index, Kind: ItemControl, Fingerprint: rec.Fingerprint,
			Control: &ControlCommand{
				Scope: binding.Scope(), OriginID: binding.OriginID, ClusterUID: clusterUID,
				SignalKey: signalKey, EpisodeKey: episodeKey,
				MappingVersion: mappingVersion, PolicyVersion: policyVersion,
				Status: status, Start: start, End: end, EndEstimated: endEstimated,
				RuleName: alertname, DisplayName: firstNonEmpty(labels["alert_name_cn"], alertname),
				ControlType: controlType, RawSeverity: rawSeverity, RawLevel: rawLevelPtr,
				QualityFlags: flags, Fingerprint: rec.Fingerprint, FullLabels: labels,
			},
		}
	}

	flags := []string{}
	levelConflict := false
	if rawLevelPtr != nil {
		switch *rawLevelPtr {
		case "0", "2", "3", "4":
			want := map[string]string{"0": "disaster", "2": "critical", "3": "important", "4": "warning"}[*rawLevelPtr]
			if want != canonical {
				levelConflict = true
				flags = append(flags, "level_conflict")
			}
		default:
			flags = append(flags, "level_unknown")
		}
	}
	actionable := "unknown"
	contextOnly := canonical == "info"
	if rawAct, ok := labels["actionable"]; ok {
		switch strings.ToLower(strings.TrimSpace(rawAct)) {
		case "true":
			actionable = "true"
		case "false":
			actionable = "false"
			contextOnly = true
			if canonical == "critical" || canonical == "disaster" {
				flags = append(flags, "high_severity_actionable_conflict")
			}
		default:
			flags = append(flags, "actionable_invalid")
		}
	}
	title := firstNonEmpty(annotations["title"], annotations["summary"], alertname)
	summary := firstNonEmpty(annotations["summary"], annotations["description"], alertname)
	description := annotations["description"]
	runbook := strings.TrimSpace(annotations["runbook_url"])
	if runbook != "" && !validRunbookURL(runbook) {
		runbook = ""
		flags = append(flags, "runbook_url_invalid")
	}
	return ParsedItem{
		Index: index, Kind: ItemBusiness, Fingerprint: rec.Fingerprint,
		Business: &BusinessCommand{
			Scope: binding.Scope(), OriginID: binding.OriginID, ClusterUID: clusterUID,
			SignalKey: signalKey, EpisodeKey: episodeKey,
			MappingVersion: mappingVersion, PolicyVersion: policyVersion,
			Status: status, Start: start, End: end, EndEstimated: endEstimated,
			RuleName: alertname, DisplayName: firstNonEmpty(labels["alert_name_cn"], alertname),
			RawSeverity: rawSeverity, Severity: canonical, RawLevel: rawLevelPtr,
			LevelConflict: levelConflict, Actionable: actionable, ContextOnly: contextOnly,
			QualityFlags: flags, Category: labels["category"], SignalDim: labels["signal"],
			Title: truncateRunes(title, 256), Summary: truncateRunes(summary, 8192),
			Description: truncateRunes(description, 32768), RunbookURL: runbook,
			Fingerprint: rec.Fingerprint, FullLabels: labels, FullAnnotations: annotations,
		},
	}
}

func resolveCluster(labels map[string]string, b SourceBinding) (string, string) {
	if len(b.ClusterMap) > 0 {
		key := b.ClusterLabel
		if key == "" {
			key = "cluster"
		}
		val := strings.TrimSpace(labels[key])
		if val == "" {
			return "", "cluster_unmappable"
		}
		uid, ok := b.ClusterMap[val]
		if !ok || uid == "" {
			return "", "cluster_unmappable"
		}
		return uid, ""
	}
	if strings.TrimSpace(b.ClusterUID) == "" {
		return "", "missing_cluster"
	}
	return b.ClusterUID, ""
}

func resolveEnd(raw string, start, now time.Time) (time.Time, bool, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return now.UTC(), true, ""
	}
	end, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || end.IsZero() || end.UTC().Year() <= 1 {
		return now.UTC(), true, ""
	}
	end = end.UTC()
	if end.Before(start) {
		return time.Time{}, false, "end_before_start"
	}
	if end.After(now.Add(maxStartSkew)) {
		return time.Time{}, false, "end_in_future"
	}
	return end, false, ""
}

func validRunbookURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func totalLabelBytes(labels map[string]string) int {
	n := 0
	for k, v := range labels {
		n += len(k) + len(v)
	}
	return n
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}
