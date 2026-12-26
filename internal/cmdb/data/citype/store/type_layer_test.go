package store

import (
	"context"
	"errors"
	"testing"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestTypeLayerCRUDReorderAndDeleteGuard(t *testing.T) {
	repo, db := newWriteRepo(t)
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()

	layers, err := uc.ListTypeLayers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 10 || layers[0].Code != "L1" || layers[0].Color != "#2D6D8C" || layers[0].NameEn == "" {
		t.Fatalf("seeded layers = %+v", layers)
	}

	created, err := uc.CreateTypeLayer(ctx, citypebiz.TypeLayerInput{
		Code: "l8", Name: "扩展层", NameEn: "Extension", Color: "#abc", DarkColor: "#123456",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Code != "L8" || created.Color != "#AABBCC" || created.Order != 110 {
		t.Fatalf("created layer = %+v", created)
	}
	if _, err := uc.CreateTypeLayer(ctx, citypebiz.TypeLayerInput{Code: "L8", Name: "dup", Color: "#ffffff"}); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("duplicate error = %v", err)
	}
	if _, err := uc.CreateTypeLayer(ctx, citypebiz.TypeLayerInput{Code: "bad code", Name: "x", Color: "#ffffff"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("invalid code error = %v", err)
	}
	if _, err := uc.CreateTypeLayer(ctx, citypebiz.TypeLayerInput{Code: "L9", Name: "x", Color: "red"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("invalid color error = %v", err)
	}
	if _, err := uc.CreateTypeLayer(ctx, citypebiz.TypeLayerInput{Code: "U", Name: "x", Color: "#ffffff"}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("reserved U accepted: %v", err)
	}

	updated, err := uc.UpdateTypeLayer(ctx, "L8", citypebiz.TypeLayerUpdateInput{
		Name: "新扩展层", NameEn: "New extension", Color: "#112233", DarkColor: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "新扩展层" || updated.Color != "#112233" || updated.DarkColor != "" {
		t.Fatalf("updated layer = %+v", updated)
	}

	layers, err = uc.ListTypeLayers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	codes := make([]string, 0, len(layers))
	for _, layer := range layers {
		codes = append(codes, layer.Code)
	}
	reversed := make([]string, 0, len(codes))
	for i := len(codes) - 1; i >= 0; i-- {
		reversed = append(reversed, codes[i])
	}
	reordered, err := uc.ReorderTypeLayers(ctx, reversed)
	if err != nil {
		t.Fatal(err)
	}
	for i, layer := range reordered {
		if layer.Code != reversed[i] || int(layer.Order) != (i+1)*10 {
			t.Fatalf("reorder[%d] = %+v, want %s order %d", i, layer, reversed[i], (i+1)*10)
		}
	}
	if _, err := uc.ReorderTypeLayers(ctx, reversed[:len(reversed)-1]); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("partial reorder error = %v", err)
	}

	seedAttr(t, db, "hostname")
	view, err := uc.Create(ctx, citypebiz.CreateInput{Name: "custom_layer_model", UniqueKey: "hostname", Layer: "L8", Actor: 7})
	if err != nil {
		t.Fatal(err)
	}
	if view.Type.Layer == nil || *view.Type.Layer != "L8" {
		t.Fatalf("model layer = %v", view.Type.Layer)
	}
	if err := uc.DeleteTypeLayer(ctx, "L8"); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("delete in-use layer error = %v", err)
	}
	empty := ""
	if _, err := uc.Update(ctx, citypebiz.UpdateInput{ID: view.Type.ID, Layer: &empty, Actor: 7}); err != nil {
		t.Fatal(err)
	}
	if err := uc.DeleteTypeLayer(ctx, "L8"); err != nil {
		t.Fatal(err)
	}
	got, err := uc.ListTypeLayers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 10 {
		t.Fatalf("layers after delete = %d", len(got))
	}
}
