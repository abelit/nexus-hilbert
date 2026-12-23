package ci

import (
	"context"
	"log/slog"
	"sort"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	// DefaultExportMaxRows and MaxExportMaxRows bound one server-side export.
	DefaultExportMaxRows = 5000
	MaxExportMaxRows     = 10000
)

// ExportRequest is the server-side export query. Fields are attribute names
// (aliases allowed); built-in metadata columns are always returned alongside
// them. Empty Fields means every readable attribute.
type ExportRequest struct {
	Query    string   `json:"q,omitempty"`
	Sort     string   `json:"sort,omitempty"`
	Fields   []string `json:"fields,omitempty"`
	MaxRows  int      `json:"max_rows,omitempty"`
	FileName string   `json:"file_name,omitempty"`
}

// ExportPage is the data returned by one server-side export. It intentionally
// contains rows only in the same shape as search hits; formatting (CSV/XLSX/
// JSON/YAML/TXT) stays a presentation concern.
type ExportPage struct {
	FileName      string
	Fields        []string
	OmittedFields []string
	Hits          []SearchHit
	Total         int64
	Truncated     bool
}

var exportBuiltinFields = map[string]bool{
	"_id": true, "_type": true, "ci_id": true, "ci_type": true,
	"ci_type_alias": true, "unique": true, "unique_alias": true,
	"_created_at": true, "_created_by": true, "_updated_at": true, "_updated_by": true,
}

func exportFieldList(requested []string) []string {
	out := make([]string, 0, len(requested))
	seen := map[string]bool{}
	for _, raw := range requested {
		name := strings.TrimSpace(raw)
		if name == "" || exportBuiltinFields[name] || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func sanitizeExportFileName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = "cmdb-export"
	}
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
			return '_'
		}
		return r
	}, name)
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}

// ExportAuthorized reads up to MaxRows matching instances for a caller.
//
// In enforce mode it applies both search and export ACL actions to the query
// before counting/paging; secret fields are always omitted, and sensitive
// fields require read_sensitive in enforce mode (shadow logs would-deny and
// keeps the pre-ACL result; off mode remains compatible).
func (u *Usecase) ExportAuthorized(ctx context.Context, subject ACLSubject, req ExportRequest) (*ExportPage, error) {
	if u.repo == nil || u.types == nil {
		return nil, errs.ErrNotWiredYet
	}
	maxRows := req.MaxRows
	if maxRows <= 0 {
		maxRows = DefaultExportMaxRows
	}
	if maxRows > MaxExportMaxRows {
		maxRows = MaxExportMaxRows
	}
	fields := exportFieldList(req.Fields)
	auditFields := fields
	if len(auditFields) == 0 {
		auditFields = []string{"*"}
	}
	mode := u.ACLMode()
	var policies []ACLPolicy
	if mode != ACLModeOff {
		if repo, ok := u.repo.(ACLPolicyRepo); ok {
			loaded, err := u.aclPoliciesForDecision(ctx, repo)
			if err != nil {
				if mode == ACLModeEnforce {
					return nil, err
				}
			} else {
				policies = loaded
			}
		}
	}

	var hits []SearchHit
	var total int64
	for pageNo := 1; len(hits) < maxRows; pageNo++ {
		count := maxRows - len(hits)
		if count > MaxInstancePageSize {
			count = MaxInstancePageSize
		}
		searchReq := SearchRequest{
			Query: req.Query, Sort: req.Sort, Fields: fields,
			RetKey: RetKeyName, Page: pageNo, Count: count,
		}
		var page *SearchPage
		var err error
		if mode == ACLModeEnforce {
			page, err = u.searchWithACLAction(ctx, subject, searchReq, []string{ACLActionSearch, ACLActionExport})
		} else {
			if mode == ACLModeShadow && pageNo == 1 {
				u.observeSearchACL(ctx, subject, []string{ACLActionSearch, ACLActionExport})
			}
			page, err = u.Search(ctx, searchReq)
		}
		if err != nil {
			return nil, err
		}
		if pageNo == 1 {
			total = page.NumFound
		}
		if len(page.Hits) == 0 {
			break
		}
		hits = append(hits, page.Hits...)
		if int64(len(hits)) >= total {
			break
		}
	}
	omitted := map[string]bool{}
	typeSets := map[model.ID]*AttributeSet{}
	for i := range hits {
		hit := &hits[i]
		set := typeSets[hit.TypeID]
		if set == nil {
			loaded, err := u.typeSetFor(ctx, hit.TypeID)
			if err != nil {
				return nil, err
			}
			typeSets[hit.TypeID] = loaded
			set = loaded
		}
		for key := range hit.Values {
			var spec AttributeSpec
			ok := false
			if id, nameOK := set.ByName[key]; nameOK {
				spec, ok = set.Specs[id]
			} else if id, aliasOK := set.ByAlias[key]; aliasOK {
				spec, ok = set.Specs[id]
			}
			if !ok {
				continue
			}
			sensitivity := strings.ToLower(strings.TrimSpace(spec.Sensitivity))
			if sensitivity == "" {
				sensitivity = "public"
			}
			switch sensitivity {
			case "secret":
				delete(hit.Values, key)
				omitted[key] = true
			case "sensitive":
				if mode == ACLModeOff {
					continue
				}
				decision := EvaluateACL(ACLModeEnforce, subject,
					ACLResource{Type: ACLResourceCI, ID: hit.ID, ModelID: hit.TypeID},
					ACLActionReadSensitive, policies)
				u.recordACLDecision(&decision, ACLActionReadSensitive)
				if !decision.Allowed {
					if mode == ACLModeEnforce {
						delete(hit.Values, key)
						omitted[key] = true
						continue
					}
					if u.log != nil {
						u.log.Warn("cmdb: export shadow would deny sensitive field",
							slog.String("field", key), slog.String("reason", decision.Reason))
					}
				}
			}
		}
	}
	omittedList := make([]string, 0, len(omitted))
	for name := range omitted {
		omittedList = append(omittedList, name)
	}
	sort.Strings(omittedList)
	return &ExportPage{
		FileName:      sanitizeExportFileName(req.FileName),
		Fields:        auditFields,
		OmittedFields: omittedList,
		Hits:          hits,
		Total:         total,
		Truncated:     total > int64(len(hits)),
	}, nil
}
