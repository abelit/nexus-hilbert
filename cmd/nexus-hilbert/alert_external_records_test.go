package main

import (
	"encoding/json"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestMatchExternalRecordRequiresExactStartAndFullLabels(t *testing.T) {
	start := time.Date(2026, 12, 30, 8, 0, 0, 123000000, time.UTC)
	ep := &model.Episode{StartSec: start.Unix(), StartNsec: int32(start.Nanosecond())}
	labels := map[string]string{"alertname": "MySQLInstanceDown", "severity": "disaster", "instance": "db-01"}
	record := map[string]any{
		"alert_id": "a-1", "status": "firing", "starts_at": start.Format(time.RFC3339Nano),
		"alert": map[string]any{"labels": map[string]any{
			"alertname": "MySQLInstanceDown", "severity": "disaster", "instance": "db-01",
		}},
	}
	raw, _ := json.Marshal(record)
	got := matchExternalRecord(raw, ep, labels)
	if got.Match != "exact" || got.MatchReason != "source_labels_start_match" {
		t.Fatalf("exact match = %+v", got)
	}
	if got.LabelDigest == "" || got.AlertName != "MySQLInstanceDown" {
		t.Fatalf("record metadata = %+v", got)
	}

	record["starts_at"] = start.Add(time.Second).Format(time.RFC3339Nano)
	raw, _ = json.Marshal(record)
	got = matchExternalRecord(raw, ep, labels)
	if got.Match != "candidate" || got.MatchReason != "start_mismatch" {
		t.Fatalf("start mismatch = %+v", got)
	}

	record["starts_at"] = start.Format(time.RFC3339Nano)
	record["alert"] = map[string]any{"labels": map[string]any{"alertname": "MySQLInstanceDown", "severity": "disaster"}}
	raw, _ = json.Marshal(record)
	got = matchExternalRecord(raw, ep, labels)
	if got.Match != "candidate" || got.MatchReason != "labels_mismatch" {
		t.Fatalf("label mismatch = %+v", got)
	}

	record["alert"] = map[string]any{"labels": map[string]any{}}
	raw, _ = json.Marshal(record)
	got = matchExternalRecord(raw, ep, labels)
	if got.Match != "candidate" || got.MatchReason != "labels_unavailable" {
		t.Fatalf("missing labels = %+v", got)
	}
}
