package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Control-signal health values. These are bounded labels safe to expose and
// filter on.
const (
	ControlHealthHealthy      = "healthy"
	ControlHealthStale        = "stale"
	ControlHealthResolved     = "resolved"
	ControlHealthNeverSeen    = "never_seen"
	ControlHealthUnrecognized = "unrecognized"
	ControlHealthDisabled     = "disabled"

	IngestHealthDisabled = "disabled"
)

// ControlSignalFilter narrows the read-only control-signal list. Health is
// derived from the signal's state/last observation plus the binding's repeat
// and grace thresholds.
type ControlSignalFilter struct {
	OriginID   string
	ClusterUID string
	RuleName   string
	Health     string
	Page       int
	PageSize   int
}

// ControlSignalView is one sanitized control-signal row. It never contains
// raw labels, annotations, or payloads.
type ControlSignalView struct {
	ID                uint64     `json:"id"`
	OriginID          string     `json:"origin_id"`
	ClusterUID        string     `json:"cluster_uid"`
	RuleName          string     `json:"rule_name"`
	ControlType       string     `json:"control_type"`
	State             string     `json:"state"`
	Health            string     `json:"health"`
	CurrentEpisodeKey string     `json:"current_episode_key"`
	FirstObservedAt   *time.Time `json:"first_observed_at,omitempty"`
	LastObservedAt    *time.Time `json:"last_observed_at,omitempty"`
	LastLateAt        *time.Time `json:"last_late_at,omitempty"`
	ObservedCount     uint64     `json:"observed_count"`
	DuplicateCount    uint64     `json:"duplicate_count"`
	LateCount         uint64     `json:"late_count"`
	RawLevel          *string    `json:"level,omitempty"`
	QualityFlags      []string   `json:"quality_flags"`
	MappingVersion    string     `json:"mapping_version"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// ExpectedControlHealth reports whether an expected control signal was seen
// recently enough to trust the link.
type ExpectedControlHealth struct {
	Name           string     `json:"name"`
	ClusterUID     string     `json:"cluster_uid"`
	Matched        bool       `json:"matched"`
	ControlType    string     `json:"control_type,omitempty"`
	State          string     `json:"state,omitempty"`
	Health         string     `json:"health"`
	LastObservedAt *time.Time `json:"last_observed_at,omitempty"`
	GraceUntil     *time.Time `json:"grace_until,omitempty"`
	Reason         string     `json:"reason,omitempty"`
}

// ControlHealth summarizes link health for the configured expected controls.
type ControlHealth struct {
	Status   string                  `json:"status"`
	Reasons  []string                `json:"reasons"`
	Expected []ExpectedControlHealth `json:"expected"`
}

// IngestGapView summarizes truncated Alertmanager batches for one partition.
type IngestGapView struct {
	PartitionKey         string     `json:"partition_key"`
	TruncatedBatches     uint64     `json:"truncated_batches"`
	TruncatedAlertsTotal uint64     `json:"truncated_alerts_total"`
	LastTruncatedAt      *time.Time `json:"last_truncated_at,omitempty"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

// QuarantineSummary reports bounded quarantine counters (no raw payloads).
type QuarantineSummary struct {
	PartitionKey string            `json:"partition_key"`
	Total        uint64            `json:"total"`
	Omitted      uint64            `json:"omitted"`
	Counts       map[string]uint64 `json:"counts"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// IngestHealth summarizes link gaps and quarantined items.
type IngestHealth struct {
	Gaps                  []IngestGapView     `json:"gaps"`
	Quarantine            []QuarantineSummary `json:"quarantine"`
	TruncatedBatchesTotal uint64              `json:"truncated_batches_total"`
	QuarantinedTotal      uint64              `json:"quarantined_total"`
}

// ControlSignalsPage is the read-only response for GET /alerts/control-signals.
type ControlSignalsPage struct {
	Enabled     bool                `json:"enabled"`
	Scope       string              `json:"scope"`
	OriginID    string              `json:"origin_id"`
	GeneratedAt time.Time           `json:"generated_at"`
	Health      ControlHealth       `json:"health"`
	Ingest      IngestHealth        `json:"ingest"`
	Items       []ControlSignalView `json:"items"`
	Total       int64               `json:"total"`
	Page        int                 `json:"page"`
	PageSize    int                 `json:"page_size"`
}

// ListControlSignals returns control-link health plus a filtered, paginated
// list of isolated control signals. It is read-only and never creates business
// records or exposes raw payloads.
func (u *Usecase) ListControlSignals(ctx context.Context, filter ControlSignalFilter) (*ControlSignalsPage, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	page, pageSize, err := normalizePage(filter.Page, filter.PageSize)
	if err != nil {
		return nil, err
	}
	healthFilter := strings.ToLower(strings.TrimSpace(filter.Health))
	switch healthFilter {
	case "", ControlHealthHealthy, ControlHealthStale, ControlHealthResolved, ControlHealthNeverSeen, ControlHealthUnrecognized:
	default:
		return nil, fmt.Errorf("%w: unknown control health filter", errs.ErrInvalid)
	}
	now := u.now().UTC()
	scope := u.binding.Scope()
	originID := strings.TrimSpace(filter.OriginID)
	if originID == "" {
		originID = u.binding.OriginID
	}
	all, err := u.repo.ListControlSignals(ctx, scope, "", "", "")
	if err != nil {
		return nil, err
	}
	health := u.buildControlHealth(all, now)
	rows := filterControlRows(all, filter, originID, healthFilter, now, u.binding)
	views := make([]ControlSignalView, 0, len(rows))
	for _, row := range rows {
		views = append(views, controlView(row, controlHealth(row, now, u.binding)))
	}
	total := int64(len(views))
	start := (page - 1) * pageSize
	if start > len(views) {
		start = len(views)
	}
	end := start + pageSize
	if end > len(views) {
		end = len(views)
	}
	states, err := u.repo.ListProcessingStates(ctx, scope, []string{model.ProcessingKindGap, model.ProcessingKindQuarantine})
	if err != nil {
		return nil, err
	}
	ingestHealth := buildIngestHealth(states)
	return &ControlSignalsPage{
		Enabled:     u.Enabled(),
		Scope:       scope,
		OriginID:    u.binding.OriginID,
		GeneratedAt: now,
		Health:      health,
		Ingest:      ingestHealth,
		Items:       views[start:end],
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
	}, nil
}

func normalizePage(page, pageSize int) (int, int, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		return 0, 0, fmt.Errorf("%w: page_size must be <= 100", errs.ErrInvalid)
	}
	return page, pageSize, nil
}

func filterControlRows(rows []model.ControlSignal, filter ControlSignalFilter, originID, healthFilter string, now time.Time, binding SourceBinding) []model.ControlSignal {
	out := make([]model.ControlSignal, 0, len(rows))
	for _, row := range rows {
		if originID != "" && row.OriginID != originID {
			continue
		}
		if f := strings.TrimSpace(filter.ClusterUID); f != "" && row.ClusterUID != f {
			continue
		}
		if f := strings.TrimSpace(filter.RuleName); f != "" && row.RuleName != f {
			continue
		}
		if healthFilter != "" && controlHealth(row, now, binding) != healthFilter {
			continue
		}
		out = append(out, row)
	}
	return out
}

func controlView(row model.ControlSignal, health string) ControlSignalView {
	flags := []string{}
	if row.QualityFlagsJSON != "" {
		_ = json.Unmarshal([]byte(row.QualityFlagsJSON), &flags)
	}
	v := ControlSignalView{
		ID:                row.ID,
		OriginID:          row.OriginID,
		ClusterUID:        row.ClusterUID,
		RuleName:          row.RuleName,
		ControlType:       row.ControlType,
		State:             row.State,
		Health:            health,
		CurrentEpisodeKey: row.CurrentEpisodeKey,
		LastLateAt:        row.LastLateAt,
		ObservedCount:     row.ObservedCount,
		DuplicateCount:    row.DuplicateCount,
		LateCount:         row.LateCount,
		RawLevel:          row.RawLevel,
		QualityFlags:      flags,
		MappingVersion:    row.MappingVersion,
		UpdatedAt:         row.UpdatedAt,
	}
	if !row.FirstObservedAt.IsZero() {
		t := row.FirstObservedAt
		v.FirstObservedAt = &t
	}
	if !row.LastObservedAt.IsZero() {
		t := row.LastObservedAt
		v.LastObservedAt = &t
	}
	return v
}

func controlHealth(row model.ControlSignal, now time.Time, binding SourceBinding) string {
	if row.ControlType == model.ControlTypeUnrecognized {
		return ControlHealthUnrecognized
	}
	if row.State != model.ControlStateFiring {
		return ControlHealthResolved
	}
	if row.LastObservedAt.IsZero() {
		return ControlHealthNeverSeen
	}
	repeat, grace := binding.WatchdogRepeat, binding.WatchdogGrace
	if repeat <= 0 {
		repeat = 12 * time.Hour
	}
	if grace <= 0 {
		grace = 15 * time.Minute
	}
	if now.After(row.LastObservedAt.Add(repeat + grace)) {
		return ControlHealthStale
	}
	return ControlHealthHealthy
}

func (u *Usecase) buildControlHealth(rows []model.ControlSignal, now time.Time) ControlHealth {
	expectedNames := make([]string, 0, len(u.binding.ExpectedControls))
	for _, name := range u.binding.ExpectedControls {
		if name = strings.TrimSpace(name); name != "" {
			expectedNames = append(expectedNames, name)
		}
	}
	if len(expectedNames) == 0 {
		expectedNames = []string{"Watchdog"}
	}
	// Health is scoped to the configured binding origin; other origins in the
	// same scope are left for future multi-source support.
	scoped := make([]model.ControlSignal, 0, len(rows))
	for _, row := range rows {
		if row.OriginID == u.binding.OriginID {
			scoped = append(scoped, row)
		}
	}
	clusters := healthClusters(scoped, u.binding)
	expected := make([]ExpectedControlHealth, 0, len(expectedNames)*len(clusters))
	reasons := make([]string, 0, len(expectedNames)*len(clusters))
	anyHealthy := false
	unrecognized := 0
	for _, row := range scoped {
		if row.ControlType == model.ControlTypeUnrecognized {
			unrecognized++
		}
	}
	for _, cluster := range clusters {
		for _, name := range expectedNames {
			entry := expectedControlEntry(name, cluster, scoped, now, u.binding)
			expected = append(expected, entry)
			if entry.Health == ControlHealthHealthy {
				anyHealthy = true
			} else {
				reasons = append(reasons, entry.Health+":"+entry.Name)
			}
		}
	}
	if unrecognized > 0 {
		reasons = append(reasons, fmt.Sprintf("unrecognized_control_present:%d", unrecognized))
	}
	sort.Strings(reasons)
	status := ControlHealthHealthy
	if !u.Enabled() {
		status = ControlHealthDisabled
		reasons = append([]string{"webhook_disabled"}, reasons...)
	} else if len(expected) == 0 {
		status = ControlHealthNeverSeen
		reasons = append([]string{"no_expected_controls"}, reasons...)
	} else if !anyHealthy && len(reasons) > 0 {
		allNever := true
		for _, e := range expected {
			if e.Health != ControlHealthNeverSeen {
				allNever = false
				break
			}
		}
		if allNever && unrecognized == 0 {
			status = ControlHealthNeverSeen
		} else {
			status = "degraded"
		}
	} else if len(reasons) > 0 {
		status = "degraded"
	}
	if reasons == nil {
		reasons = []string{}
	}
	return ControlHealth{Status: status, Reasons: reasons, Expected: expected}
}

func healthClusters(rows []model.ControlSignal, binding SourceBinding) []string {
	if len(binding.ClusterMap) == 0 {
		return []string{binding.ClusterUID}
	}
	seen := map[string]struct{}{}
	for _, row := range rows {
		if row.ClusterUID != "" {
			seen[row.ClusterUID] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return []string{""}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func expectedControlEntry(name, cluster string, rows []model.ControlSignal, now time.Time, binding SourceBinding) ExpectedControlHealth {
	entry := ExpectedControlHealth{Name: name, ClusterUID: cluster, Health: ControlHealthNeverSeen, Reason: "never_seen"}
	var best *model.ControlSignal
	for i := range rows {
		row := &rows[i]
		if row.OriginID != binding.OriginID || row.ClusterUID != cluster || row.ControlType == model.ControlTypeUnrecognized {
			continue
		}
		if !matchesExpectedControl(name, row) {
			continue
		}
		if best == nil || row.LastObservedAt.After(best.LastObservedAt) {
			best = row
		}
	}
	if best == nil {
		return entry
	}
	entry.Matched = true
	entry.ControlType = best.ControlType
	entry.State = best.State
	entry.Health = controlHealth(*best, now, binding)
	entry.Reason = ""
	if !best.LastObservedAt.IsZero() {
		t := best.LastObservedAt
		entry.LastObservedAt = &t
		repeat, grace := binding.WatchdogRepeat, binding.WatchdogGrace
		if repeat <= 0 {
			repeat = 12 * time.Hour
		}
		if grace <= 0 {
			grace = 15 * time.Minute
		}
		until := t.Add(repeat + grace)
		entry.GraceUntil = &until
	}
	switch entry.Health {
	case ControlHealthStale:
		entry.Reason = "repeat_interval_exceeded"
	case ControlHealthResolved:
		entry.Reason = "resolved"
	}
	return entry
}

func matchesExpectedControl(name string, row *model.ControlSignal) bool {
	if name == "" {
		return false
	}
	norm := strings.ToLower(strings.ReplaceAll(name, "_", ""))
	switch norm {
	case "watchdog":
		return row.ControlType == model.ControlTypeWatchdog
	case "infoinhibitor":
		return row.ControlType == model.ControlTypeInfoInhibitor
	}
	return strings.EqualFold(row.RuleName, name) || strings.EqualFold(row.ControlType, strings.ToLower(name))
}

type gapPayload struct {
	TruncatedBatches     uint64     `json:"truncated_batches"`
	TruncatedAlertsTotal uint64     `json:"truncated_alerts_total"`
	LastTruncatedAt      *time.Time `json:"last_truncated_at"`
}

type quarantineStatePayload struct {
	Total   uint64            `json:"total"`
	Omitted uint64            `json:"omitted"`
	Counts  map[string]uint64 `json:"counts"`
}

func buildIngestHealth(states []model.ProcessingState) IngestHealth {
	out := IngestHealth{Gaps: []IngestGapView{}, Quarantine: []QuarantineSummary{}}
	for _, state := range states {
		switch state.Kind {
		case model.ProcessingKindGap:
			var p gapPayload
			_ = json.Unmarshal([]byte(state.PayloadJSON), &p)
			out.Gaps = append(out.Gaps, IngestGapView{
				PartitionKey:         state.PartitionKey,
				TruncatedBatches:     p.TruncatedBatches,
				TruncatedAlertsTotal: p.TruncatedAlertsTotal,
				LastTruncatedAt:      p.LastTruncatedAt,
				UpdatedAt:            state.UpdatedAt,
			})
			out.TruncatedBatchesTotal += p.TruncatedBatches
		case model.ProcessingKindQuarantine:
			var p quarantineStatePayload
			_ = json.Unmarshal([]byte(state.PayloadJSON), &p)
			counts := p.Counts
			if counts == nil {
				counts = map[string]uint64{}
			}
			out.Quarantine = append(out.Quarantine, QuarantineSummary{
				PartitionKey: state.PartitionKey,
				Total:        p.Total,
				Omitted:      p.Omitted,
				Counts:       counts,
				UpdatedAt:    state.UpdatedAt,
			})
			out.QuarantinedTotal += p.Total
		}
	}
	return out
}
