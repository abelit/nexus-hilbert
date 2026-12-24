package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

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

type exportAuthorizationRequest struct {
	Source   string   `json:"source"`
	FileName string   `json:"file_name"`
	RowCount int      `json:"row_count"`
	Fields   []string `json:"fields"`
}

// authorizeExport authorizes and audits a client-generated export (for example
// a view assembled from derived UI fields or operation history) that cannot be
// produced by the row-oriented server export endpoint. It checks the same
// export action and writes the same access-audit event shape without accepting
// or returning any row content.
func (h *Handler) authorizeExport(w http.ResponseWriter, r *http.Request) {
	var req exportAuthorizationRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxExportBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, fmt.Errorf("%w: malformed export authorization request: %v", errs.ErrInvalid, err))
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, fmt.Errorf("%w: body must contain a single JSON object", errs.ErrInvalid))
		return
	}
	req.Source = strings.TrimSpace(req.Source)
	req.FileName = strings.TrimSpace(req.FileName)
	if req.Source == "" || len(req.Source) > 64 {
		writeErr(w, fmt.Errorf("%w: source must be 1-64 characters", errs.ErrInvalid))
		return
	}
	if req.FileName == "" || len(req.FileName) > 200 {
		writeErr(w, fmt.Errorf("%w: file_name must be 1-200 characters", errs.ErrInvalid))
		return
	}
	if req.RowCount < 0 || req.RowCount > 1000000 {
		writeErr(w, fmt.Errorf("%w: row_count is out of range", errs.ErrInvalid))
		return
	}
	fields := make([]string, 0, len(req.Fields))
	seen := map[string]bool{}
	for _, raw := range req.Fields {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		if len(name) > 128 {
			writeErr(w, fmt.Errorf("%w: field name is too long", errs.ErrInvalid))
			return
		}
		seen[name] = true
		fields = append(fields, name)
	}
	if len(fields) > 200 {
		writeErr(w, fmt.Errorf("%w: too many fields", errs.ErrInvalid))
		return
	}
	t, _ := tenantctx.From(r.Context())
	if !h.authorizeGlobalAction(w, r, t, cibiz.ACLActionExport, map[string]any{"endpoint": "export_authorize"}) {
		return
	}
	if err := h.recordAccessAudit(r, t, cibiz.AccessAuditEvent{
		Action: cibiz.AccessAuditActionExport, ResourceType: cibiz.ACLResourceGlobal,
		Result: cibiz.AccessAuditResultAllow, ReasonCode: "export_authorized_local",
		Detail: map[string]any{
			"source": req.Source, "filename": req.FileName, "row_count": req.RowCount,
			"fields": cappedStrings(fields, 100), "local": true,
		},
	}); err != nil {
		writeErr(w, fmt.Errorf("cmdb export audit: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authorized": true})
}
