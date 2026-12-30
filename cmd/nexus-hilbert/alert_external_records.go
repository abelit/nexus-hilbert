package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	federationbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/federation"
	manageralertdata "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	managerserveralert "github.com/abelit/nexus-hilbert/internal/manager/server/alert"
	managersvcalert "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type episodeExternalRecords struct {
	ingest     *manageralertdata.IngestRepo
	federation *federationbiz.Usecase
	log        *slog.Logger
}

var _ managerserveralert.ExternalRecordsReader = (*episodeExternalRecords)(nil)

func newEpisodeExternalRecords(ingest *manageralertdata.IngestRepo, fed *federationbiz.Usecase, log *slog.Logger) *episodeExternalRecords {
	if log == nil {
		log = slog.Default()
	}
	return &episodeExternalRecords{ingest: ingest, federation: fed, log: log}
}

func (r *episodeExternalRecords) ListEpisodeExternalRecords(ctx context.Context, _ managersvcalert.Caller, episodeID uint64) (*managerserveralert.ExternalRecordsResult, error) {
	if episodeID == 0 {
		return nil, fmt.Errorf("%w: episode id required", errs.ErrInvalid)
	}
	if r == nil || r.ingest == nil || r.federation == nil {
		return &managerserveralert.ExternalRecordsResult{
			EpisodeID: episodeID, Status: "not_configured", Reason: "federation_or_ingest_not_wired",
			Records: []managerserveralert.ExternalRecord{},
		}, nil
	}
	ep, err := r.ingest.GetEpisodeByID(ctx, episodeID)
	if err != nil {
		return nil, err
	}
	if ep == nil {
		return nil, errs.ErrNotFound
	}
	// Shadow state is never exposed through the operator external-record view.
	if ep.Scope != "native:default" && !strings.HasPrefix(ep.Scope, "active:") {
		return nil, errs.ErrNotFound
	}
	if ep.InstanceID == nil || *ep.InstanceID == 0 {
		return &managerserveralert.ExternalRecordsResult{
			EpisodeID: ep.ID, Status: "unmatched", Reason: "episode_has_no_instance",
			Records: []managerserveralert.ExternalRecord{},
		}, nil
	}
	inc, err := r.ingest.GetIncidentForIngest(ctx, *ep.InstanceID)
	if err != nil {
		if errors.Is(err, errs.ErrNotFound) {
			return &managerserveralert.ExternalRecordsResult{
				EpisodeID: ep.ID, Status: "unmatched", Reason: "instance_not_found",
				Records: []managerserveralert.ExternalRecord{},
			}, nil
		}
		return nil, err
	}
	labels := decodeRecordLabels(inc.LabelsJSON)
	result, err := r.federation.ListItems(ctx, "external_alert", federationbiz.ListRequest{
		Keyword:  regexp.QuoteMeta(strings.TrimSpace(ep.RuleName)),
		Days:     30,
		Page:     1,
		PageSize: 100,
	})
	if err != nil {
		return nil, err
	}
	if result == nil || !result.Configured {
		reason := "external_source_not_configured"
		if result != nil && result.Reason != "" {
			reason = result.Reason
		}
		return &managerserveralert.ExternalRecordsResult{
			EpisodeID: ep.ID, Status: "not_configured", Reason: reason,
			Records: []managerserveralert.ExternalRecord{},
		}, nil
	}
	out := &managerserveralert.ExternalRecordsResult{
		EpisodeID: ep.ID, Coverage: "full",
		Records: make([]managerserveralert.ExternalRecord, 0, len(result.Items)),
	}
	if result.Pages > 1 || result.Total > len(result.Items) {
		out.Coverage = "partial"
	}
	exact := 0
	for i, raw := range result.Items {
		rec := matchExternalRecord(raw, ep, labels)
		if rec.Match == "exact" {
			exact++
		}
		if rec.ID == "" {
			rec.ID = fmt.Sprintf("item-%d", i+1)
		}
		out.Records = append(out.Records, rec)
		if len(out.Records) >= 100 {
			if i+1 < len(result.Items) {
				out.Coverage = "partial"
			}
			break
		}
	}
	switch {
	case exact == 1:
		out.Status = "exact"
	case exact > 1:
		out.Status = "ambiguous"
	case len(out.Records) > 0:
		out.Status = "external_only"
	default:
		out.Status = "unmatched"
	}
	if out.Coverage == "partial" && exact == 0 {
		out.Status = "partial"
	}
	return out, nil
}

func matchExternalRecord(raw json.RawMessage, ep *model.Episode, expectedLabels map[string]string) managerserveralert.ExternalRecord {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return managerserveralert.ExternalRecord{Match: "candidate", MatchReason: "record_unreadable"}
	}
	alertObj := mapValue(obj, "alert")
	labels := mapValue(alertObj, "labels")
	if len(labels) == 0 {
		labels = mapValue(obj, "labels")
	}
	startRaw, _ := firstMapValue(obj, alertObj, "starts_at", "startsAt", "start_time")
	endRaw, _ := firstMapValue(obj, alertObj, "ends_at", "endsAt", "end_time")
	status := firstMapString(obj, alertObj, "status")
	id := firstMapString(obj, alertObj, "alert_id", "id", "fingerprint")
	if id == "" {
		if m, ok := obj["_id"].(map[string]any); ok {
			id = stringValue(m["$oid"])
		}
	}
	rec := managerserveralert.ExternalRecord{
		ID: id, Status: status,
		AlertName: firstNonEmptyString(stringValue(labels["alertname"]), firstMapString(obj, alertObj, "alertname")),
		StartsAt:  formatRecordTime(startRaw), EndsAt: formatRecordTime(endRaw),
		Fingerprint: firstMapString(obj, alertObj, "fingerprint"),
		LabelDigest: labelDigest(labels),
	}
	start, ok := parseRecordTime(startRaw)
	if !ok {
		rec.Match = "candidate"
		rec.MatchReason = "start_unreadable"
		return rec
	}
	if start.UTC().Unix() != ep.StartSec || int32(start.UTC().Nanosecond()) != ep.StartNsec {
		rec.Match = "candidate"
		rec.MatchReason = "start_mismatch"
		return rec
	}
	if len(labels) == 0 || len(expectedLabels) == 0 {
		rec.Match = "candidate"
		rec.MatchReason = "labels_unavailable"
		return rec
	}
	if !labelsEqual(labels, expectedLabels) {
		rec.Match = "candidate"
		rec.MatchReason = "labels_mismatch"
		return rec
	}
	rec.Match = "exact"
	rec.MatchReason = "source_labels_start_match"
	return rec
}

func mapValue(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func firstMapValue(primary, nested map[string]any, keys ...string) (any, bool) {
	for _, key := range keys {
		if v, ok := primary[key]; ok {
			return v, true
		}
		if nested != nil {
			if v, ok := nested[key]; ok {
				return v, true
			}
		}
	}
	return nil, false
}

func firstMapString(primary, nested map[string]any, keys ...string) string {
	v, _ := firstMapValue(primary, nested, keys...)
	return stringValue(v)
}

func stringValue(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return t.String()
	case float64:
		return strings.TrimSpace(fmt.Sprintf("%v", t))
	default:
		return ""
	}
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func parseRecordTime(v any) (time.Time, bool) {
	if m, ok := v.(map[string]any); ok {
		v = m["$date"]
	}
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if parsed, err := time.Parse(layout, s); err == nil {
				return parsed.UTC(), true
			}
		}
	case float64:
		return time.Unix(int64(t), 0).UTC(), true
	}
	return time.Time{}, false
}

func formatRecordTime(v any) string {
	if t, ok := parseRecordTime(v); ok {
		return t.UTC().Format(time.RFC3339Nano)
	}
	return ""
}

func decodeRecordLabels(raw string) map[string]string {
	out := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func labelsEqual(actual map[string]any, expected map[string]string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for k, v := range expected {
		if stringValue(actual[k]) != v {
			return false
		}
	}
	return true
}

func labelDigest(labels map[string]any) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(stringValue(labels[k]))
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
