package infrasync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	infrasyncbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

const roleAdmin = "admin"

// ConfigService is the narrow config surface the handler depends on.
type ConfigService interface {
	Get(ctx context.Context) (infrasyncbiz.Config, error)
	Update(ctx context.Context, cfg infrasyncbiz.Config) (infrasyncbiz.Config, error)
}

// RequestService is the narrow manual-request surface the handler depends on.
type RequestService interface {
	Create(ctx context.Context, actor infrasyncbiz.RequestActor, targetType string, targetID uint64) (*infrasyncmodel.SyncRequest, error)
	Claim(ctx context.Context, connectorID string) (*infrasyncmodel.SyncRequest, error)
	Complete(ctx context.Context, id uint64, connectorID, status, message, batchID string, ciID *uint64) (*infrasyncmodel.SyncRequest, error)
}

type MappingChecker interface {
	CheckSources(ctx context.Context, sources []infrasyncspec.SourceMapping) (map[string]infrasyncbiz.SourceReadiness, error)
}

type settingsResponse struct {
	infrasyncbiz.Config
	SourceCatalog    []infrasyncspec.SourceSpec              `json:"source_catalog"`
	SourceReadiness  map[string]infrasyncbiz.SourceReadiness `json:"source_readiness,omitempty"`
	ModelsReady      map[string]bool                         `json:"models_ready,omitempty"`
	ModelsReadyError string                                  `json:"models_ready_error,omitempty"`
}

type updateSettingsRequest struct {
	Enabled         bool                          `json:"enabled"`
	IntervalSeconds int                           `json:"interval_seconds"`
	DryRun          bool                          `json:"dry_run"`
	DeviceModel     string                        `json:"device_model"`
	K8sClusterModel string                        `json:"k8s_cluster_model"`
	K8sNodeModel    string                        `json:"k8s_node_model"`
	Sources         []infrasyncspec.SourceMapping `json:"sources"`
}

type createRequest struct {
	TargetType string `json:"target_type"`
	TargetID   uint64 `json:"target_id"`
}

type completeRequest struct {
	ConnectorID string  `json:"connector_id"`
	Status      string  `json:"status"`
	Message     string  `json:"message"`
	BatchID     string  `json:"batch_id"`
	CIID        *uint64 `json:"ci_id"`
}

type requestResponse struct {
	ID               uint64     `json:"id"`
	TargetType       string     `json:"target_type"`
	TargetID         uint64     `json:"target_id"`
	SourceID         string     `json:"source_id"`
	TargetName       string     `json:"target_name"`
	Status           string     `json:"status"`
	RequestedBy      uint64     `json:"requested_by"`
	RequestedByEmail string     `json:"requested_by_email,omitempty"`
	RequestedAt      time.Time  `json:"requested_at"`
	ClaimedAt        *time.Time `json:"claimed_at,omitempty"`
	ClaimedBy        string     `json:"claimed_by,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
	Message          string     `json:"message,omitempty"`
	BatchID          string     `json:"batch_id,omitempty"`
	CIID             *uint64    `json:"ci_id,omitempty"`
}

type claimResponse struct {
	ID         uint64 `json:"id"`
	TargetType string `json:"target_type"`
	TargetID   uint64 `json:"target_id"`
	SourceID   string `json:"source_id"`
	TargetName string `json:"target_name"`
}

func requestDTO(r *infrasyncmodel.SyncRequest) requestResponse {
	if r == nil {
		return requestResponse{}
	}
	return requestResponse{
		ID: r.ID, TargetType: r.TargetType, TargetID: r.TargetID, SourceID: r.SourceID,
		TargetName: r.TargetName, Status: r.Status, RequestedBy: r.RequestedBy,
		RequestedByEmail: r.RequestedByEmail, RequestedAt: r.RequestedAt,
		ClaimedAt: r.ClaimedAt, ClaimedBy: r.ClaimedBy, FinishedAt: r.FinishedAt,
		Message: r.Message, BatchID: r.BatchID, CIID: r.CIID,
	}
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantctx.From(r.Context()); !ok {
		writeErr(w, errs.ErrUnauthorized)
		return
	}
	if h.config == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	cfg, err := h.config.Get(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.settingsDTO(r.Context(), cfg))
}

func (h *Handler) updateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if h.config == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	var in updateSettingsRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, errors.Join(errs.ErrInvalid, err))
		return
	}
	cfg := infrasyncbiz.PrepareConfig(infrasyncbiz.Config{
		Enabled: in.Enabled, IntervalSeconds: in.IntervalSeconds, DryRun: in.DryRun,
		DeviceModel: in.DeviceModel, K8sClusterModel: in.K8sClusterModel, K8sNodeModel: in.K8sNodeModel,
		Sources: in.Sources,
	})
	if err := infrasyncbiz.ValidateConfig(cfg); err != nil {
		writeErr(w, err)
		return
	}
	if err := h.checkMappings(r.Context(), cfg); err != nil {
		writeErr(w, err)
		return
	}
	updated, err := h.config.Update(r.Context(), cfg)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.settingsDTO(r.Context(), updated))
}

func (h *Handler) checkMappings(ctx context.Context, cfg infrasyncbiz.Config) error {
	if h.modelChecker == nil {
		return nil
	}
	readiness, err := h.modelChecker.CheckSources(ctx, cfg.Sources)
	if err != nil {
		return fmt.Errorf("%w: cannot validate mapping against CMDB: %v", errs.ErrInvalid, err)
	}
	var problems []string
	for _, src := range cfg.Sources {
		if !src.Enabled {
			continue
		}
		if res, ok := readiness[src.SourceType]; ok && !res.Ready {
			problems = append(problems, fmt.Sprintf("%s: %s", src.SourceType, strings.Join(res.Errors, "; ")))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", errs.ErrInvalid, strings.Join(problems, " | "))
	}
	return nil
}

func (h *Handler) settingsDTO(ctx context.Context, cfg infrasyncbiz.Config) settingsResponse {
	out := settingsResponse{Config: cfg, SourceCatalog: infrasyncspec.Catalog()}
	if h.modelChecker != nil {
		readiness, err := h.modelChecker.CheckSources(ctx, cfg.Sources)
		if err != nil {
			out.ModelsReadyError = "cmdb_unavailable"
		} else {
			out.SourceReadiness = readiness
			ready := make(map[string]bool, len(readiness))
			for _, src := range cfg.Sources {
				res, ok := readiness[src.SourceType]
				if !ok {
					continue
				}
				if prior, exists := ready[res.TargetModel]; exists {
					ready[res.TargetModel] = prior && res.Ready
				} else {
					ready[res.TargetModel] = res.Ready
				}
			}
			out.ModelsReady = ready
		}
	}
	return out
}

// machineConfig serves the runtime configuration pulled by the connector.
// It is deliberately separate from the human settings endpoint so the machine
// surface stays under /v1/infra-sync/v1/* and only reads.
func (h *Handler) machineConfig(w http.ResponseWriter, r *http.Request) {
	if !requireMachine(w, r) {
		return
	}
	if h.config == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	cfg, err := h.config.Get(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (h *Handler) createRequest(w http.ResponseWriter, r *http.Request) {
	tenant, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	if h.requests == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	var in createRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, errors.Join(errs.ErrInvalid, err))
		return
	}
	req, err := h.requests.Create(r.Context(), infrasyncbiz.RequestActor{
		UserID: tenant.UserID, Email: tenant.Email,
	}, strings.TrimSpace(in.TargetType), in.TargetID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, requestDTO(req))
}

func (h *Handler) claimRequest(w http.ResponseWriter, r *http.Request) {
	if !requireMachine(w, r) {
		return
	}
	if h.requests == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	var in struct {
		ConnectorID string `json:"connector_id"`
	}
	if r.Body != nil {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, errors.Join(errs.ErrInvalid, err))
			return
		}
	}
	req, err := h.requests.Claim(r.Context(), in.ConnectorID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if req == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, claimResponse{
		ID: req.ID, TargetType: req.TargetType, TargetID: req.TargetID,
		SourceID: req.SourceID, TargetName: req.TargetName,
	})
}

func (h *Handler) completeRequest(w http.ResponseWriter, r *http.Request) {
	if !requireMachine(w, r) {
		return
	}
	if h.requests == nil {
		writeErr(w, errs.ErrNotWiredYet)
		return
	}
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id == 0 {
		writeErr(w, errors.Join(errs.ErrInvalid, err))
		return
	}
	var in completeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeErr(w, errors.Join(errs.ErrInvalid, err))
		return
	}
	req, err := h.requests.Complete(r.Context(), id, in.ConnectorID, strings.TrimSpace(in.Status),
		in.Message, in.BatchID, in.CIID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, requestDTO(req))
}

func requireMachine(w http.ResponseWriter, r *http.Request) bool {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || claims == nil || claims.Kind != machineKind {
		writeErr(w, errs.ErrForbidden)
		return false
	}
	return true
}

func requireAdmin(w http.ResponseWriter, r *http.Request) (tenantctx.Tenant, bool) {
	t, ok := tenantctx.From(r.Context())
	if !ok {
		writeErr(w, errs.ErrUnauthorized)
		return tenantctx.Tenant{}, false
	}
	if t.Role != roleAdmin {
		writeErr(w, errs.ErrForbidden)
		return tenantctx.Tenant{}, false
	}
	return t, true
}
