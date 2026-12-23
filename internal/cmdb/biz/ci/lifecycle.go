package ci

import (
	"context"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// DefaultShortLivedTTL is the default age after which a service_instance whose
// observed_at stopped advancing is marked retired.
const DefaultShortLivedTTL = 24 * time.Hour

type ShortLivedSweepInput struct {
	// Cutoff retires instances whose observed_at is older than this instant.
	// Zero means now minus DefaultShortLivedTTL.
	Cutoff time.Time
	DryRun bool
}

type ShortLivedSweepRow struct {
	CIID       model.ID   `json:"ci_id"`
	Name       string     `json:"name,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	Reason     string     `json:"reason,omitempty"`
}

type ShortLivedSweepReport struct {
	DryRun  bool                 `json:"dry_run"`
	Cutoff  time.Time            `json:"cutoff"`
	Scanned int                  `json:"scanned"`
	Retired []ShortLivedSweepRow `json:"retired,omitempty"`
	Skipped []ShortLivedSweepRow `json:"skipped,omitempty"`
}

// SweepStaleServiceInstances retires service_instance CIs whose observed_at is
// older than the cutoff. It never hard-deletes CIs: the lifecycle_status moves
// to retired so dashboards and history keep the instance. Pod/container
// collectors should refresh observed_at via the Projection API.
func (u *Usecase) SweepStaleServiceInstances(ctx context.Context, in ShortLivedSweepInput) (*ShortLivedSweepReport, error) {
	defer u.InvalidateImpactCache()
	if u.repo == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	set, err := u.types.ResolveForCI(ctx, string(ModelServiceInstance))
	if err != nil {
		return nil, err
	}
	if set == nil {
		return nil, fmt.Errorf("%w: service_instance", ErrTypeNotFound)
	}
	observedID, ok := set.ByName["observed_at"]
	if !ok {
		return nil, fmt.Errorf("%w: service_instance must bind observed_at", errs.ErrInvalid)
	}
	lifecycleID, ok := set.ByName["lifecycle_status"]
	if !ok {
		return nil, fmt.Errorf("%w: service_instance must bind lifecycle_status", errs.ErrInvalid)
	}
	nameID, _ := set.ByName["name"]
	if nameID == 0 {
		nameID = set.UniqueAttrID
	}
	cutoff := in.Cutoff
	if cutoff.IsZero() {
		cutoff = u.Now().UTC().Add(-DefaultShortLivedTTL)
	}
	report := &ShortLivedSweepReport{DryRun: in.DryRun, Cutoff: cutoff}
	cis, err := u.listAllCIs(ctx, set.Type.ID)
	if err != nil {
		return nil, err
	}
	if len(cis) == 0 {
		return report, nil
	}
	ids := make([]model.ID, 0, len(cis))
	for _, ci := range cis {
		ids = append(ids, ci.ID)
	}
	values, err := u.repo.ValueRowsForCIs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("cmdb ci: sweep short-lived: load values: %w", err)
	}
	for _, ci := range cis {
		report.Scanned++
		name := valueLabelOf(values[ci.ID], nameID)
		observed, reason := shortLivedObservedAt(values[ci.ID], observedID)
		if reason != "" {
			report.Skipped = append(report.Skipped, ShortLivedSweepRow{CIID: ci.ID, Name: name, Reason: reason})
			continue
		}
		if !observed.Before(cutoff) {
			continue
		}
		status := strings.ToLower(valueLabelOf(values[ci.ID], lifecycleID))
		if status == "retired" || status == "archived" {
			continue
		}
		row := ShortLivedSweepRow{CIID: ci.ID, Name: name, ObservedAt: &observed, Reason: "observed_at older than cutoff"}
		if in.DryRun {
			report.Retired = append(report.Retired, row)
			continue
		}
		if _, err := u.Update(ctx, ci.ID, WriteRequest{
			Values: map[string]any{"lifecycle_status": "retired"},
			Audit:  AuditInfo{Origin: "lifecycle-sweep"},
		}); err != nil {
			return nil, fmt.Errorf("cmdb ci: sweep short-lived: retire %d: %w", ci.ID, err)
		}
		report.Retired = append(report.Retired, row)
	}
	return report, nil
}

func valueLabelOf(rows []ValueRow, attrID model.ID) string {
	for _, row := range rows {
		if row.AttrID == attrID {
			return valueLabel(row)
		}
	}
	return ""
}

func shortLivedObservedAt(rows []ValueRow, attrID model.ID) (time.Time, string) {
	for _, row := range rows {
		if row.AttrID != attrID {
			continue
		}
		switch row.Table {
		case value.TableIndexDateTime:
			if row.Time.IsZero() {
				return time.Time{}, "invalid observed_at"
			}
			return row.Time.UTC(), ""
		default:
			text := strings.TrimSpace(valueLabel(row))
			if text == "" {
				return time.Time{}, "missing observed_at"
			}
			for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
				if t, err := time.Parse(layout, text); err == nil {
					return t.UTC(), ""
				}
			}
			return time.Time{}, "invalid observed_at"
		}
	}
	return time.Time{}, "missing observed_at"
}
