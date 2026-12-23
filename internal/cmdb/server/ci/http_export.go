package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// maxExportBody bounds a server export request control envelope. Rows are
// returned by the server; the request carries only query controls.
const maxExportBody = 64 << 10

type exportRequest struct {
	Query    string   `json:"q"`
	Sort     string   `json:"sort"`
	Fields   []string `json:"fields"`
	MaxRows  int      `json:"max_rows"`
	FileName string   `json:"file_name"`
}

// exportInstances runs a bounded server-side export and writes one access
// audit row before returning the data. Secret fields are omitted and sensitive
// fields obey read_sensitive in enforce mode (see cibiz.ExportAuthorized).
func (h *Handler) exportInstances(w http.ResponseWriter, r *http.Request) {
	var req exportRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxExportBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed export request: %v", errs.ErrInvalid, err))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeGlobalAction(w, r, t, cibiz.ACLActionExport, map[string]any{"endpoint": "export"}) {
		return
	}
	page, err := h.uc.ExportAuthorized(r.Context(), aclSubjectForRequest(r, t), cibiz.ExportRequest{
		Query: req.Query, Sort: req.Sort, Fields: req.Fields,
		MaxRows: req.MaxRows, FileName: req.FileName,
	})
	if err != nil {
		if errors.Is(err, errs.ErrForbidden) {
			if auditErr := h.recordAccessAudit(r, t, cibiz.AccessAuditEvent{
				Action: cibiz.AccessAuditActionExport, ResourceType: cibiz.ACLResourceGlobal,
				Result: cibiz.AccessAuditResultDeny, ReasonCode: "acl_deny",
				Detail: map[string]any{"endpoint": "export"},
			}); auditErr != nil {
				slog.Default().Warn("cmdb: export denial audit failed", slog.Any("err", auditErr))
			}
		}
		writeErr(w, err)
		return
	}
	rows := make([]map[string]any, 0, len(page.Hits))
	for _, hit := range page.Hits {
		rows = append(rows, searchHitRow(hit))
	}
	if err := h.recordAccessAudit(r, t, cibiz.AccessAuditEvent{
		Action: cibiz.AccessAuditActionExport, ResourceType: cibiz.ACLResourceGlobal,
		Result: cibiz.AccessAuditResultAllow, ReasonCode: "export_allowed",
		Detail: map[string]any{
			"filename": page.FileName, "row_count": len(rows), "total": page.Total,
			"truncated": page.Truncated, "fields": cappedStrings(page.Fields, 100),
			"omitted_fields": cappedStrings(page.OmittedFields, 100),
		},
	}); err != nil {
		writeErr(w, fmt.Errorf("cmdb export audit: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"filename": page.FileName, "fields": page.Fields, "omitted_fields": page.OmittedFields,
		"rows": rows, "exported": len(rows), "total": page.Total, "truncated": page.Truncated,
	})
}

func cappedStrings(in []string, max int) []string {
	if max <= 0 || len(in) <= max {
		return in
	}
	return in[:max]
}
