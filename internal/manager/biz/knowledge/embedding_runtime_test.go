package knowledge

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/embedding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type switchingEmbedder struct {
	current embedding.Embedder
	err     error
}

func (s *switchingEmbedder) Dim() int { return 4 }
func (s *switchingEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	rest, err := s.Current(ctx)
	if err != nil {
		return nil, err
	}
	return rest.Embed(ctx, texts)
}
func (s *switchingEmbedder) Current(context.Context) (embedding.Embedder, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.current == nil {
		return nil, embedding.ErrNotConfigured
	}
	return s.current, nil
}

func TestUsecaseDynamicEmbedderRecoversAfterConfiguration(t *testing.T) {
	provider := &switchingEmbedder{}
	u, err := New(context.Background(), nil, &fakeVec{}, provider, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := u.currentEmbedder(context.Background()); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("unconfigured err=%v, want ErrNotWiredYet", err)
	}
	if _, err := u.Search(context.Background(), "test", SearchOptions{}); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("search err=%v, want ErrNotWiredYet", err)
	}

	provider.current = fakeEmbed{}
	emb, err := u.currentEmbedder(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if emb.Dim() != 4 {
		t.Fatalf("dim=%d", emb.Dim())
	}
	if _, err := u.Search(context.Background(), "test", SearchOptions{}); err != nil {
		t.Fatalf("search after configure: %v", err)
	}
}

type dimRecordingVec struct {
	fakeVec
	gotDim int
}

func (d *dimRecordingVec) EnsureCollection(_ context.Context, name string, dim int) error {
	if name != CollectionName {
		return errors.New("wrong collection")
	}
	d.gotDim = dim
	return nil
}

func TestEnsureEmbeddingDimensionValidatesAndApplies(t *testing.T) {
	vec := &dimRecordingVec{}
	u := &Usecase{vec: vec}
	if err := u.EnsureEmbeddingDimension(context.Background(), 1024); err != nil {
		t.Fatal(err)
	}
	if vec.gotDim != 1024 {
		t.Fatalf("dim=%d, want 1024", vec.gotDim)
	}
	if err := u.EnsureEmbeddingDimension(context.Background(), 0); err == nil {
		t.Fatal("accepted zero dimension")
	}
}
