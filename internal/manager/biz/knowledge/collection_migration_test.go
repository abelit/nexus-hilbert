package knowledge

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/qdrantx"
)

type migrationVec struct {
	fakeVec
	exists map[string]bool
	points []qdrantx.Point
}

func (m *migrationVec) CollectionExists(_ context.Context, name string) (bool, error) {
	return m.exists[name], nil
}

func (m *migrationVec) EnsureCollection(_ context.Context, name string, _ int) error {
	m.exists[name] = true
	return nil
}

func (m *migrationVec) Scroll(_ context.Context, name string, _ qdrantx.ScrollOpts) (*qdrantx.ScrollResult, error) {
	if name != LegacyCollectionName {
		return &qdrantx.ScrollResult{}, nil
	}
	return &qdrantx.ScrollResult{Points: []qdrantx.SearchHit{{
		ID:      7,
		Vector:  []float32{0.1, 0.2},
		Payload: map[string]any{"title": "legacy"},
	}}}, nil
}

func (m *migrationVec) Upsert(_ context.Context, name string, pts []qdrantx.Point) error {
	if name == CollectionName {
		m.points = append(m.points, pts...)
	}
	return nil
}

func TestMigrateLegacyCollectionCopiesPointsOnce(t *testing.T) {
	vec := &migrationVec{exists: map[string]bool{LegacyCollectionName: true}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	if err := migrateLegacyCollection(context.Background(), vec, 2, log); err != nil {
		t.Fatal(err)
	}
	if !vec.exists[CollectionName] {
		t.Fatal("new collection was not created")
	}
	if len(vec.points) != 1 || vec.points[0].ID != 7 || len(vec.points[0].Vector) != 2 {
		t.Fatalf("copied points = %#v", vec.points)
	}

	vec.points = nil
	if err := migrateLegacyCollection(context.Background(), vec, 2, log); err != nil {
		t.Fatal(err)
	}
	if len(vec.points) != 0 {
		t.Fatalf("existing new collection was recopied: %#v", vec.points)
	}
}
