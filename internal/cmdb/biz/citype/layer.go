package citype

import (
	"context"
	"fmt"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// TypeLayerStore is the persistence port for configurable architectural layers.
type TypeLayerStore interface {
	ListTypeLayers(ctx context.Context) ([]citypemodel.CITypeLayer, error)
	GetTypeLayer(ctx context.Context, code string) (*citypemodel.CITypeLayer, error)
	CreateTypeLayer(ctx context.Context, layer citypemodel.CITypeLayer) (*citypemodel.CITypeLayer, error)
	UpdateTypeLayer(ctx context.Context, layer citypemodel.CITypeLayer) error
	DeleteTypeLayer(ctx context.Context, code string) error
	ReorderTypeLayers(ctx context.Context, codes []string) error
	CountModelsByLayer(ctx context.Context, code string) (int64, error)
}

type TypeLayerInput struct {
	Code      string
	Name      string
	NameEn    string
	Color     string
	DarkColor string
}

type TypeLayerUpdateInput struct {
	Name      string
	NameEn    string
	Color     string
	DarkColor string
}

func (u *Usecase) typeLayerStore() (TypeLayerStore, bool) {
	store, ok := u.repo.(TypeLayerStore)
	return store, ok
}

// ListTypeLayers returns the configured layers ordered for display.
func (u *Usecase) ListTypeLayers(ctx context.Context) ([]citypemodel.CITypeLayer, error) {
	store, ok := u.typeLayerStore()
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	return store.ListTypeLayers(ctx)
}

func (u *Usecase) CreateTypeLayer(ctx context.Context, in TypeLayerInput) (*citypemodel.CITypeLayer, error) {
	store, ok := u.typeLayerStore()
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	code, err := NormalizeTypeLayerCode(in.Code)
	if err != nil {
		return nil, err
	}
	name, err := NormalizeTypeLayerName(in.Name, true)
	if err != nil {
		return nil, err
	}
	nameEn, err := NormalizeTypeLayerName(in.NameEn, false)
	if err != nil {
		return nil, err
	}
	color, err := NormalizeLayerColor(in.Color, true)
	if err != nil {
		return nil, err
	}
	darkColor, err := NormalizeLayerColor(in.DarkColor, false)
	if err != nil {
		return nil, err
	}
	existing, err := store.GetTypeLayer(ctx, code)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("%w: layer %s already exists", errs.ErrConflict, code)
	}
	layers, err := store.ListTypeLayers(ctx)
	if err != nil {
		return nil, err
	}
	nextOrder := 10
	for _, layer := range layers {
		if int(layer.Order)+10 > nextOrder {
			nextOrder = int(layer.Order) + 10
		}
	}
	if nextOrder > 32767 {
		return nil, fmt.Errorf("%w: layer order overflow", errs.ErrConflict)
	}
	return store.CreateTypeLayer(ctx, citypemodel.CITypeLayer{
		Code: code, Name: name, NameEn: nameEn, Color: color, DarkColor: darkColor, Order: model.SmallInt(nextOrder),
	})
}

func (u *Usecase) UpdateTypeLayer(ctx context.Context, codeRef string, in TypeLayerUpdateInput) (*citypemodel.CITypeLayer, error) {
	store, ok := u.typeLayerStore()
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	code, err := NormalizeTypeLayerCode(codeRef)
	if err != nil {
		return nil, err
	}
	existing, err := store.GetTypeLayer(ctx, code)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, fmt.Errorf("%w: layer %s", errs.ErrNotFound, code)
	}
	name, err := NormalizeTypeLayerName(in.Name, true)
	if err != nil {
		return nil, err
	}
	nameEn, err := NormalizeTypeLayerName(in.NameEn, false)
	if err != nil {
		return nil, err
	}
	color, err := NormalizeLayerColor(in.Color, true)
	if err != nil {
		return nil, err
	}
	darkColor, err := NormalizeLayerColor(in.DarkColor, false)
	if err != nil {
		return nil, err
	}
	existing.Name = name
	existing.NameEn = nameEn
	existing.Color = color
	existing.DarkColor = darkColor
	if err := store.UpdateTypeLayer(ctx, *existing); err != nil {
		return nil, err
	}
	return store.GetTypeLayer(ctx, code)
}

func (u *Usecase) DeleteTypeLayer(ctx context.Context, codeRef string) error {
	store, ok := u.typeLayerStore()
	if !ok {
		return errs.ErrNotWiredYet
	}
	code, err := NormalizeTypeLayerCode(codeRef)
	if err != nil {
		return err
	}
	existing, err := store.GetTypeLayer(ctx, code)
	if err != nil {
		return err
	}
	if existing == nil {
		return fmt.Errorf("%w: layer %s", errs.ErrNotFound, code)
	}
	used, err := store.CountModelsByLayer(ctx, code)
	if err != nil {
		return err
	}
	if used > 0 {
		return fmt.Errorf("%w: layer %s is used by %d model(s)", errs.ErrConflict, code, used)
	}
	return store.DeleteTypeLayer(ctx, code)
}

func (u *Usecase) ReorderTypeLayers(ctx context.Context, codes []string) ([]citypemodel.CITypeLayer, error) {
	store, ok := u.typeLayerStore()
	if !ok {
		return nil, errs.ErrNotWiredYet
	}
	layers, err := store.ListTypeLayers(ctx)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]bool, len(layers))
	for _, layer := range layers {
		existing[layer.Code] = true
	}
	seen := make(map[string]bool, len(codes))
	normalized := make([]string, 0, len(codes))
	for _, raw := range codes {
		code, err := NormalizeTypeLayerCode(raw)
		if err != nil {
			return nil, err
		}
		if seen[code] {
			return nil, fmt.Errorf("%w: duplicate layer %s", errs.ErrInvalid, code)
		}
		if !existing[code] {
			return nil, fmt.Errorf("%w: layer %s", errs.ErrNotFound, code)
		}
		seen[code] = true
		normalized = append(normalized, code)
	}
	if len(normalized) != len(existing) {
		return nil, fmt.Errorf("%w: reorder must include every configured layer", errs.ErrInvalid)
	}
	if err := store.ReorderTypeLayers(ctx, normalized); err != nil {
		return nil, err
	}
	return store.ListTypeLayers(ctx)
}

// validateModelLayer rejects a model layer that is not configured. Environments
// whose repository does not expose TypeLayerStore (focused test doubles) keep
// accepting the built-in codes.
func (u *Usecase) validateModelLayer(ctx context.Context, code string) error {
	if strings.TrimSpace(code) == "" {
		return nil
	}
	if store, ok := u.typeLayerStore(); ok {
		layer, err := store.GetTypeLayer(ctx, code)
		if err != nil {
			return err
		}
		if layer == nil {
			return fmt.Errorf("%w: layer %q is not configured", errs.ErrInvalid, code)
		}
		return nil
	}
	if !IsDefaultTypeLayerCode(code) {
		return fmt.Errorf("%w: layer %q is not configured", errs.ErrInvalid, code)
	}
	return nil
}
