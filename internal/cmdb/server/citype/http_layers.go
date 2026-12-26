package citype

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Architecture layer dictionary. Reads are open to any authenticated caller
// (the console needs layer labels/colours everywhere); changes are admin-gated
// like the rest of model configuration.

type typeLayerDTO struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Color     string `json:"color"`
	DarkColor string `json:"dark_color"`
	Order     int    `json:"order"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type typeLayerListResponse struct {
	Items []typeLayerDTO `json:"items"`
	Total int            `json:"total"`
}

type typeLayerCreateRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Color     string `json:"color"`
	DarkColor string `json:"dark_color"`
}

type typeLayerUpdateRequest struct {
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Color     string `json:"color"`
	DarkColor string `json:"dark_color"`
}

type typeLayerReorderRequest struct {
	Codes []string `json:"codes"`
}

func toTypeLayerDTO(layer citypemodel.CITypeLayer) typeLayerDTO {
	dto := typeLayerDTO{
		Code: layer.Code, Name: layer.Name, NameEn: layer.NameEn,
		Color: layer.Color, DarkColor: layer.DarkColor, Order: int(layer.Order),
	}
	if !layer.CreatedAt.IsZero() {
		dto.CreatedAt = layer.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !layer.UpdatedAt.IsZero() {
		dto.UpdatedAt = layer.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return dto
}

func (h *Handler) registerTypeLayerRoutes(r chi.Router) {
	r.Get("/v1/cmdb/ci-type-layers", h.listTypeLayers)
	r.With(h.requireAdmin).Post("/v1/cmdb/ci-type-layers", h.createTypeLayer)
	r.With(h.requireAdmin).Put("/v1/cmdb/ci-type-layers/order", h.reorderTypeLayers)
	r.With(h.requireAdmin).Put("/v1/cmdb/ci-type-layers/{code}", h.updateTypeLayer)
	r.With(h.requireAdmin).Delete("/v1/cmdb/ci-type-layers/{code}", h.deleteTypeLayer)
}

func (h *Handler) listTypeLayers(w http.ResponseWriter, r *http.Request) {
	layers, err := h.uc.ListTypeLayers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	items := make([]typeLayerDTO, 0, len(layers))
	for _, layer := range layers {
		items = append(items, toTypeLayerDTO(layer))
	}
	writeJSON(w, http.StatusOK, typeLayerListResponse{Items: items, Total: len(items)})
}

func (h *Handler) createTypeLayer(w http.ResponseWriter, r *http.Request) {
	var req typeLayerCreateRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, errs.ErrInvalid)
		return
	}
	layer, err := h.uc.CreateTypeLayer(r.Context(), citypebiz.TypeLayerInput{
		Code: req.Code, Name: req.Name, NameEn: req.NameEn, Color: req.Color, DarkColor: req.DarkColor,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTypeLayerDTO(*layer))
}

func (h *Handler) updateTypeLayer(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	var req typeLayerUpdateRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, errs.ErrInvalid)
		return
	}
	layer, err := h.uc.UpdateTypeLayer(r.Context(), code, citypebiz.TypeLayerUpdateInput{
		Name: req.Name, NameEn: req.NameEn, Color: req.Color, DarkColor: req.DarkColor,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toTypeLayerDTO(*layer))
}

func (h *Handler) deleteTypeLayer(w http.ResponseWriter, r *http.Request) {
	if err := h.uc.DeleteTypeLayer(r.Context(), chi.URLParam(r, "code")); err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) reorderTypeLayers(w http.ResponseWriter, r *http.Request) {
	var req typeLayerReorderRequest
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, errs.ErrInvalid)
		return
	}
	layers, err := h.uc.ReorderTypeLayers(r.Context(), req.Codes)
	if err != nil {
		writeErr(w, err)
		return
	}
	items := make([]typeLayerDTO, 0, len(layers))
	for _, layer := range layers {
		items = append(items, toTypeLayerDTO(layer))
	}
	writeJSON(w, http.StatusOK, typeLayerListResponse{Items: items, Total: len(items)})
}
