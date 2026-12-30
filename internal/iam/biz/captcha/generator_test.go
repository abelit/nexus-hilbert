package captcha

import (
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
)

func decodeDataURL(t *testing.T, s string) (int, int) {
	t.Helper()
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(s, prefix) {
		t.Fatalf("data url missing png prefix: %.40s", s)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefix))
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	img, err := png.Decode(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func TestGenerateDeterministicAndValid(t *testing.T) {
	a, err := Generate(42, 50)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	b, err := Generate(42, 50)
	if err != nil {
		t.Fatalf("Generate again: %v", err)
	}
	if a.GapX != b.GapX || a.GapY != b.GapY || a.NeedOffset != b.NeedOffset ||
		a.Background != b.Background || a.Piece != b.Piece {
		t.Fatalf("same seed must generate identical output")
	}
	if a.Width != CanvasWidth || a.Height != CanvasHeight || a.PieceSize != 50 || a.PieceX0 != PieceX0 {
		t.Fatalf("unexpected meta: %+v", a)
	}
	if a.NeedOffset != a.GapX-PieceX0 {
		t.Fatalf("NeedOffset = %d, want %d", a.NeedOffset, a.GapX-PieceX0)
	}
	if a.NeedOffset <= 0 {
		t.Fatalf("NeedOffset must be positive, got %d", a.NeedOffset)
	}
	w, h := decodeDataURL(t, a.Background)
	if w != CanvasWidth || h != CanvasHeight {
		t.Fatalf("background size = %dx%d", w, h)
	}
	pw, ph := decodeDataURL(t, a.Piece)
	if pw != 50 || ph != 50 {
		t.Fatalf("piece size = %dx%d", pw, ph)
	}
}

func TestGeneratePieceSizeBounds(t *testing.T) {
	for _, size := range []int{MinPieceSize, 50, MaxPieceSize} {
		if _, err := Generate(7, size); err != nil {
			t.Errorf("piece size %d: %v", size, err)
		}
	}
	for _, size := range []int{MinPieceSize - 1, MaxPieceSize + 1, 0, -5} {
		if _, err := Generate(7, size); err == nil {
			t.Errorf("piece size %d must be rejected", size)
		}
	}
}

func TestGenerateDifferentSeeds(t *testing.T) {
	a, err := Generate(1, 50)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate(2, 50)
	if err != nil {
		t.Fatal(err)
	}
	if a.Background == b.Background && a.NeedOffset == b.NeedOffset {
		t.Fatalf("different seeds produced identical challenge")
	}
}

func TestInTolerance(t *testing.T) {
	cases := []struct {
		offset, need, tol int
		want              bool
	}{
		{100, 100, 6, true},
		{106, 100, 6, true},
		{94, 100, 6, true},
		{107, 100, 6, false},
		{93, 100, 6, false},
		{100, 100, 0, true},
		{101, 100, 0, false},
		{100, 100, -1, true},
	}
	for _, c := range cases {
		if got := InTolerance(c.offset, c.need, c.tol); got != c.want {
			t.Errorf("InTolerance(%d,%d,%d) = %v, want %v", c.offset, c.need, c.tol, got, c.want)
		}
	}
}

func TestNewSeed(t *testing.T) {
	a, err := NewSeed()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSeed()
	if err != nil {
		t.Fatal(err)
	}
	if a <= 0 || b <= 0 {
		t.Fatalf("seeds must be positive: %d %d", a, b)
	}
}
