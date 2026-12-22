package ci

import (
	"context"
	"fmt"
	"sort"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ChoiceRepairRow is one live stored value of a choice attribute, read from the
// value tables by the maintenance store.
type ChoiceRepairRow struct {
	CIID   model.ID
	TypeID model.ID
	AttrID model.ID
	Raw    string
}

// ChoiceRepairRepo is the maintenance read/write port for the one-off choice
// label normalization. It is optional because normal request paths never need
// it.
type ChoiceRepairRepo interface {
	ListChoiceRepairRows(ctx context.Context) ([]ChoiceRepairRow, error)
}

// ChoiceRepairInput controls the one-off repair command.
type ChoiceRepairInput struct {
	DryRun bool
}

// ChoiceRepairChange describes one value rewritten from a label to its code.
type ChoiceRepairChange struct {
	CIID      model.ID `json:"ci_id"`
	TypeID    model.ID `json:"type_id"`
	AttrID    model.ID `json:"attr_id"`
	Attribute string   `json:"attribute"`
	OldValue  string   `json:"old_value"`
	NewValue  string   `json:"new_value"`
	Label     string   `json:"label"`
}

// ChoiceRepairProblem describes a value that could not be uniquely repaired,
// or a CI whose write failed.
type ChoiceRepairProblem struct {
	CIID      model.ID `json:"ci_id"`
	TypeID    model.ID `json:"type_id"`
	AttrID    model.ID `json:"attr_id,omitempty"`
	Attribute string   `json:"attribute,omitempty"`
	Value     string   `json:"value,omitempty"`
	Reason    string   `json:"reason"`
}

// ChoiceRepairReport is the JSON report printed by the CLI.
type ChoiceRepairReport struct {
	DryRun        bool                  `json:"dry_run"`
	RowsScanned   int                   `json:"rows_scanned"`
	CIsChanged    int                   `json:"cis_changed"`
	ValuesChanged int                   `json:"values_changed"`
	Changes       []ChoiceRepairChange  `json:"changes"`
	Unmatched     []ChoiceRepairProblem `json:"unmatched"`
	Ambiguous     []ChoiceRepairProblem `json:"ambiguous"`
	Failed        []ChoiceRepairProblem `json:"failed,omitempty"`
}

// PlanChoiceRepairs turns scanned rows into per-CI normalized value maps. It is
// pure so the classification rules can be tested without a database. Only
// unambiguous label matches are rewritten; unmatched or ambiguous values are
// reported and leave the whole attribute untouched.
func PlanChoiceRepairs(
	specs map[model.ID]AttributeSpec,
	rows []ChoiceRepairRow,
) (
	values map[model.ID]map[model.ID]any,
	changes []ChoiceRepairChange,
	unmatched []ChoiceRepairProblem,
	ambiguous []ChoiceRepairProblem,
) {
	values = map[model.ID]map[model.ID]any{}

	// Group rows by CI and, inside each CI, by attribute in first-seen order.
	ciOrder := []model.ID{}
	ciRows := map[model.ID][]ChoiceRepairRow{}
	for _, row := range rows {
		if _, seen := ciRows[row.CIID]; !seen {
			ciOrder = append(ciOrder, row.CIID)
		}
		ciRows[row.CIID] = append(ciRows[row.CIID], row)
	}

	for _, ciID := range ciOrder {
		group := ciRows[ciID]
		attrOrder := []model.ID{}
		byAttr := map[model.ID][]ChoiceRepairRow{}
		for _, row := range group {
			if _, seen := byAttr[row.AttrID]; !seen {
				attrOrder = append(attrOrder, row.AttrID)
			}
			byAttr[row.AttrID] = append(byAttr[row.AttrID], row)
		}

		for _, attrID := range attrOrder {
			attrRows := byAttr[attrID]
			spec, ok := specs[attrID]
			if !ok {
				continue
			}
			if !spec.hasStaticChoices() {
				continue
			}

			var matched []Choice
			var localChanges []ChoiceRepairChange
			var localProblems []ChoiceRepairProblem
			skip := false
			replaced := false

			for _, row := range attrRows {
				choice, status := spec.RepairChoiceValue(row.Raw)
				switch status {
				case ChoiceRepairValid:
					matched = append(matched, choice)
				case ChoiceRepairReplace:
					matched = append(matched, choice)
					replaced = true
					localChanges = append(localChanges, ChoiceRepairChange{
						CIID: ciID, TypeID: row.TypeID, AttrID: attrID,
						Attribute: spec.Name, OldValue: row.Raw,
						NewValue: fmt.Sprint(choice.Value), Label: choice.Label,
					})
				case ChoiceRepairAmbiguous:
					skip = true
					localProblems = append(localProblems, ChoiceRepairProblem{
						CIID: ciID, TypeID: row.TypeID, AttrID: attrID,
						Attribute: spec.Name, Value: row.Raw,
						Reason: "label matches more than one configured choice",
					})
				case ChoiceRepairUnmatched:
					skip = true
					localProblems = append(localProblems, ChoiceRepairProblem{
						CIID: ciID, TypeID: row.TypeID, AttrID: attrID,
						Attribute: spec.Name, Value: row.Raw,
						Reason: "value matches no configured choice value or label",
					})
				}
			}

			for _, p := range localProblems {
				if p.Reason == "label matches more than one configured choice" {
					ambiguous = append(ambiguous, p)
				} else {
					unmatched = append(unmatched, p)
				}
			}
			if skip || !replaced || len(matched) == 0 {
				continue
			}
			if values[ciID] == nil {
				values[ciID] = map[model.ID]any{}
			}
			if spec.Multivalued() {
				list := make([]any, 0, len(matched))
				for _, choice := range matched {
					list = append(list, choice.Value)
				}
				values[ciID][attrID] = list
			} else {
				values[ciID][attrID] = matched[0].Value
			}
			changes = append(changes, localChanges...)
		}
	}
	return values, changes, unmatched, ambiguous
}

// WithChoiceRepair injects the maintenance store used only by the one-off
// choice label repair command.
func (u *Usecase) WithChoiceRepair(store ChoiceRepairRepo) *Usecase {
	u.choiceRepair = store
	return u
}

// RepairChoiceValues normalizes stored choice labels back to configured choice
// values. It writes through the ordinary UpsertCIValues path so value rows,
// props_json and audit records stay consistent, and it is idempotent: a second
// run finds no label matches.
func (u *Usecase) RepairChoiceValues(ctx context.Context, in ChoiceRepairInput) (*ChoiceRepairReport, error) {
	if u.choiceRepair == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	rows, err := u.choiceRepair.ListChoiceRepairRows(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].CIID != rows[j].CIID {
			return rows[i].CIID < rows[j].CIID
		}
		if rows[i].AttrID != rows[j].AttrID {
			return rows[i].AttrID < rows[j].AttrID
		}
		return false
	})

	report := &ChoiceRepairReport{
		DryRun:      in.DryRun,
		RowsScanned: len(rows),
		Changes:     []ChoiceRepairChange{},
		Unmatched:   []ChoiceRepairProblem{},
		Ambiguous:   []ChoiceRepairProblem{},
	}

	// Resolve each model once; a batch touches a handful of models.
	sets := map[model.ID]*AttributeSet{}
	for _, row := range rows {
		if _, ok := sets[row.TypeID]; ok {
			continue
		}
		set, err := u.types.ResolveForCI(ctx, fmt.Sprint(row.TypeID))
		if err != nil {
			return nil, err
		}
		if set == nil {
			report.Failed = append(report.Failed, ChoiceRepairProblem{
				CIID: row.CIID, TypeID: row.TypeID, Reason: "model could not be resolved",
			})
			continue
		}
		sets[row.TypeID] = set
	}

	// Group rows by CI, then plan with its model's specs.
	ciOrder := []model.ID{}
	ciType := map[model.ID]model.ID{}
	ciRows := map[model.ID][]ChoiceRepairRow{}
	for _, row := range rows {
		if _, seen := ciRows[row.CIID]; !seen {
			ciOrder = append(ciOrder, row.CIID)
			ciType[row.CIID] = row.TypeID
		}
		ciRows[row.CIID] = append(ciRows[row.CIID], row)
	}

	for _, ciID := range ciOrder {
		typeID := ciType[ciID]
		set := sets[typeID]
		if set == nil {
			continue
		}
		values, changes, unmatched, ambiguous := PlanChoiceRepairs(set.Specs, ciRows[ciID])
		report.Unmatched = append(report.Unmatched, unmatched...)
		report.Ambiguous = append(report.Ambiguous, ambiguous...)
		ciValues := values[ciID]
		if len(ciValues) == 0 {
			continue
		}
		// Choice repair is an ordinary maintenance write, not a projection:
		// route it through the same ownership guard so it cannot rewrite a
		// source-owned/observed/system attribute. The refusal is reported even
		// in dry-run so the preview matches what commit would do.
		if err := rejectNonCuratedWrites(set, ciValues); err != nil {
			report.Failed = append(report.Failed, ChoiceRepairProblem{
				CIID: ciID, TypeID: typeID, Reason: err.Error(),
			})
			continue
		}
		if !in.DryRun {
			_, err := u.repo.UpsertCIValues(ctx, UpdateInput{
				CIID: ciID, TypeID: typeID, Specs: set.Specs, Values: ciValues,
				Audit: AuditInfo{Origin: "repair", Reason: "normalize choice labels to configured choice values"},
			})
			if err != nil {
				report.Failed = append(report.Failed, ChoiceRepairProblem{
					CIID: ciID, TypeID: typeID, Reason: err.Error(),
				})
				continue
			}
		}
		report.CIsChanged++
		report.ValuesChanged += len(changes)
		report.Changes = append(report.Changes, changes...)
	}
	return report, nil
}
