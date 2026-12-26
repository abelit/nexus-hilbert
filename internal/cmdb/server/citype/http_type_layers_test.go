package citype

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type layerStubRepo struct {
	*stubRepo
	layers []citypemodel.CITypeLayer
	used   map[string]int64
}

func (s *layerStubRepo) ListTypeLayers(context.Context) ([]citypemodel.CITypeLayer, error) {
	return append([]citypemodel.CITypeLayer(nil), s.layers...), nil
}
func (s *layerStubRepo) GetTypeLayer(_ context.Context, code string) (*citypemodel.CITypeLayer, error) {
	for i := range s.layers {
		if s.layers[i].Code == code {
			row := s.layers[i]
			return &row, nil
		}
	}
	return nil, nil
}
func (s *layerStubRepo) CreateTypeLayer(_ context.Context, layer citypemodel.CITypeLayer) (*citypemodel.CITypeLayer, error) {
	s.layers = append(s.layers, layer)
	return &layer, nil
}
func (s *layerStubRepo) UpdateTypeLayer(_ context.Context, layer citypemodel.CITypeLayer) error {
	for i := range s.layers {
		if s.layers[i].Code == layer.Code {
			s.layers[i] = layer
			return nil
		}
	}
	return errs.ErrNotFound
}
func (s *layerStubRepo) DeleteTypeLayer(_ context.Context, code string) error {
	for i := range s.layers {
		if s.layers[i].Code == code {
			s.layers = append(s.layers[:i], s.layers[i+1:]...)
			return nil
		}
	}
	return errs.ErrNotFound
}
func (s *layerStubRepo) ReorderTypeLayers(_ context.Context, codes []string) error {
	byCode := map[string]citypemodel.CITypeLayer{}
	for _, layer := range s.layers {
		byCode[layer.Code] = layer
	}
	out := make([]citypemodel.CITypeLayer, 0, len(codes))
	for i, code := range codes {
		layer, ok := byCode[code]
		if !ok {
			return errs.ErrNotFound
		}
		layer.Order = model.SmallInt((i + 1) * 10)
		out = append(out, layer)
	}
	s.layers = out
	return nil
}
func (s *layerStubRepo) CountModelsByLayer(_ context.Context, code string) (int64, error) {
	return s.used[code], nil
}

func TestTypeLayerRoutesCRUDAndAdminGate(t *testing.T) {
	repo := &layerStubRepo{
		stubRepo: adminRepo(),
		layers: []citypemodel.CITypeLayer{
			{Code: "L1", Name: "业务与产品", NameEn: "Business & products", Color: "#2D6D8C", DarkColor: "#73BCDC", Order: 10},
			{Code: "L2", Name: "应用与逻辑服务", NameEn: "Applications & logical services", Color: "#37795A", DarkColor: "#77C7A1", Order: 20},
		},
		used: map[string]int64{"L2": 1},
	}
	admin := writeRouter(t, repo, "admin", false, 7)
	user := writeRouter(t, repo, "user", false, 8)

	if rec := send(t, user, http.MethodGet, "/v1/cmdb/ci-type-layers", ""); rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, user, http.MethodPost, "/v1/cmdb/ci-type-layers",
		`{"code":"L8","name":"扩展","name_en":"Extension","color":"#abc","dark_color":"#123456"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin create status = %d", rec.Code)
	}
	rec := send(t, admin, http.MethodPost, "/v1/cmdb/ci-type-layers",
		`{"code":"l8","name":"扩展","name_en":"Extension","color":"#abc","dark_color":"#123456"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body %s", rec.Code, rec.Body.String())
	}
	var dto typeLayerDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto.Code != "L8" || dto.Color != "#AABBCC" || dto.Order != 30 {
		t.Fatalf("created dto = %+v", dto)
	}
	rec = send(t, admin, http.MethodPut, "/v1/cmdb/ci-type-layers/L8",
		`{"name":"扩展2","name_en":"Extension 2","color":"#112233","dark_color":""}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"扩展2"`) {
		t.Fatalf("update status = %d, body %s", rec.Code, rec.Body.String())
	}
	rec = send(t, admin, http.MethodPut, "/v1/cmdb/ci-type-layers/order", `{"codes":["L8","L2","L1"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"order":10`) {
		t.Fatalf("reorder status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, admin, http.MethodDelete, "/v1/cmdb/ci-type-layers/L2", ""); rec.Code != http.StatusConflict {
		t.Fatalf("delete used status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, admin, http.MethodDelete, "/v1/cmdb/ci-type-layers/L8", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, admin, http.MethodPost, "/v1/cmdb/ci-type-layers",
		`{"code":"L9","name":"x","color":"red"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid color status = %d, body %s", rec.Code, rec.Body.String())
	}
}
