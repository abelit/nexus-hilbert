// Package captcha implements the login slider-puzzle captcha: pure image
// generation, single-use challenge/ticket lifecycle backed by authstore, and
// the failed-attempt guard.
//
// Security positioning: the puzzle is a UX threshold, not a bot defence — the
// answer is recoverable from the two images (the piece is cut straight from
// the gap pixels). The real defence is the failed-attempt lockout and rate
// limiting in guard.go.
package captcha

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	mrand "math/rand"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const (
	CanvasWidth  = 320
	CanvasHeight = 160
	// PieceX0 is where the piece rests before the user drags it.
	PieceX0      = 8
	Margin       = 8
	MinPieceSize = 16
	MaxPieceSize = 144
)

// Generated is one rendered puzzle plus the geometry needed to store it.
// NeedOffset (GapX - PieceX0) is the answer and must never be returned to a
// client.
type Generated struct {
	Background string
	Piece      string
	GapX       int
	GapY       int
	PieceX0    int
	PieceSize  int
	Width      int
	Height     int
	NeedOffset int
}

// NewSeed returns a cryptographically random seed for Generate.
func NewSeed() (int64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("captcha seed: %w", err)
	}
	v := int64(binary.BigEndian.Uint64(b[:]) & 0x7fffffffffffffff)
	if v == 0 {
		v = 1
	}
	return v, nil
}

// InTolerance reports whether a submitted horizontal drag offset matches the
// answer within tolerance pixels.
func InTolerance(offset, needOffset, tolerance int) bool {
	if tolerance < 0 {
		tolerance = 0
	}
	d := offset - needOffset
	if d < 0 {
		d = -d
	}
	return d <= tolerance
}

// Generate renders a deterministic procedural background with a dark gap and a
// matching puzzle piece for the given seed and piece size.
func Generate(seed int64, pieceSize int) (Generated, error) {
	if pieceSize < MinPieceSize || pieceSize > MaxPieceSize {
		return Generated{}, fmt.Errorf("%w: piece size %d out of range [%d, %d]", errs.ErrInvalid, pieceSize, MinPieceSize, MaxPieceSize)
	}
	rng := mrand.New(mrand.NewSource(seed))
	base := proceduralBackground(rng)

	gapMinX := pieceSize + Margin
	gapMaxX := CanvasWidth - pieceSize - Margin
	if gapMaxX < gapMinX {
		return Generated{}, fmt.Errorf("%w: piece size %d leaves no gap range", errs.ErrInvalid, pieceSize)
	}
	gapX := gapMinX + rng.Intn(gapMaxX-gapMinX+1)
	gapY := Margin + rng.Intn(CanvasHeight-pieceSize-Margin-Margin+1)

	// Piece: original pixels from the gap box, with a light rim so the shape
	// stays visible on same-coloured backgrounds.
	piece := image.NewRGBA(image.Rect(0, 0, pieceSize, pieceSize))
	for dy := 0; dy < pieceSize; dy++ {
		for dx := 0; dx < pieceSize; dx++ {
			if !inPieceMask(dx, dy, pieceSize) {
				continue
			}
			src := base.RGBAAt(gapX+dx, gapY+dy)
			if rimPixel(dx, dy, pieceSize) {
				src = lighten(src, 0.45)
			}
			src.A = 255
			piece.SetRGBA(dx, dy, src)
		}
	}

	// Background: darken the gap region to 55%.
	for dy := 0; dy < pieceSize; dy++ {
		for dx := 0; dx < pieceSize; dx++ {
			if !inPieceMask(dx, dy, pieceSize) {
				continue
			}
			orig := base.RGBAAt(gapX+dx, gapY+dy)
			base.SetRGBA(gapX+dx, gapY+dy, darken(orig, 0.55))
			if rimPixel(dx, dy, pieceSize) {
				base.SetRGBA(gapX+dx, gapY+dy, darken(orig, 0.72))
			}
		}
	}

	bgData, err := encodePNG(base)
	if err != nil {
		return Generated{}, err
	}
	pieceData, err := encodePNG(piece)
	if err != nil {
		return Generated{}, err
	}
	return Generated{
		Background: bgData,
		Piece:      pieceData,
		GapX:       gapX,
		GapY:       gapY,
		PieceX0:    PieceX0,
		PieceSize:  pieceSize,
		Width:      CanvasWidth,
		Height:     CanvasHeight,
		NeedOffset: gapX - PieceX0,
	}, nil
}

func encodePNG(img image.Image) (string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", fmt.Errorf("encode captcha png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func proceduralBackground(rng *mrand.Rand) *image.RGBA {
	top := [3]int{rng.Intn(176) + 40, rng.Intn(176) + 40, rng.Intn(176) + 40}
	bottom := [3]int{rng.Intn(176) + 40, rng.Intn(176) + 40, rng.Intn(176) + 40}
	img := image.NewRGBA(image.Rect(0, 0, CanvasWidth, CanvasHeight))
	for y := 0; y < CanvasHeight; y++ {
		ratio := float64(y) / float64(CanvasHeight-1)
		c := color.RGBA{
			R: uint8(float64(top[0]) + (float64(bottom[0])-float64(top[0]))*ratio),
			G: uint8(float64(top[1]) + (float64(bottom[1])-float64(top[1]))*ratio),
			B: uint8(float64(top[2]) + (float64(bottom[2])-float64(top[2]))*ratio),
			A: 255,
		}
		for x := 0; x < CanvasWidth; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	// Soft translucent circles for visual texture.
	for i := 0; i < 6; i++ {
		cx := rng.Intn(CanvasWidth+80) - 40
		cy := rng.Intn(CanvasHeight+80) - 40
		r := rng.Intn(55) + 25
		c := color.RGBA{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256)), 255}
		drawCircle(img, cx, cy, r, c, 0.28)
	}
	// Per-pixel noise so the result is not a flat/striped field.
	for y := 0; y < CanvasHeight; y++ {
		for x := 0; x < CanvasWidth; x++ {
			px := img.RGBAAt(x, y)
			delta := rng.Intn(21) - 10
			px.R = clamp8(int(px.R) + delta)
			px.G = clamp8(int(px.G) + delta)
			px.B = clamp8(int(px.B) + delta)
			px.A = 255
			img.SetRGBA(x, y, px)
		}
	}
	return img
}

func drawCircle(img *image.RGBA, cx, cy, r int, c color.RGBA, alpha float64) {
	for y := cy - r; y <= cy+r; y++ {
		if y < 0 || y >= CanvasHeight {
			continue
		}
		for x := cx - r; x <= cx+r; x++ {
			if x < 0 || x >= CanvasWidth {
				continue
			}
			dx := float64(x - cx)
			dy := float64(y - cy)
			if dx*dx+dy*dy > float64(r*r) {
				continue
			}
			orig := img.RGBAAt(x, y)
			img.SetRGBA(x, y, color.RGBA{
				R: blend8(orig.R, c.R, alpha),
				G: blend8(orig.G, c.G, alpha),
				B: blend8(orig.B, c.B, alpha),
				A: 255,
			})
		}
	}
}

func blend8(a, b uint8, t float64) uint8 {
	return clamp8(int(math.Round(float64(a)*(1-t) + float64(b)*t)))
}

func clamp8(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

func darken(c color.RGBA, factor float64) color.RGBA {
	return color.RGBA{clamp8(int(float64(c.R) * factor)), clamp8(int(float64(c.G) * factor)), clamp8(int(float64(c.B) * factor)), 255}
}

func lighten(c color.RGBA, t float64) color.RGBA {
	return color.RGBA{blend8(c.R, 255, t), blend8(c.G, 255, t), blend8(c.B, 255, t), 255}
}

// inPieceMask is a rounded square body with a round knob on its right edge.
func inPieceMask(dx, dy, size int) bool {
	body := int(float64(size) * 0.72)
	if body < 4 {
		body = 4
	}
	radius := body / 6
	if radius < 2 {
		radius = 2
	}
	if inRoundedRect(dx, dy, body, radius) {
		return true
	}
	knobR := int(float64(size) * 0.16)
	if knobR < 3 {
		knobR = 3
	}
	kcx := body - radius/2
	kcy := body / 2
	if dx < body+knobR && dy < size {
		ddx := float64(dx - kcx)
		ddy := float64(dy - kcy)
		return ddx*ddx+ddy*ddy <= float64(knobR*knobR)
	}
	return false
}

func inRoundedRect(dx, dy, body, radius int) bool {
	if dx < 0 || dy < 0 || dx >= body || dy >= body {
		return false
	}
	inXCorner := dx < radius || dx > body-1-radius
	inYCorner := dy < radius || dy > body-1-radius
	if !inXCorner || !inYCorner {
		return true
	}
	cx := dx
	if dx < radius {
		cx = radius
	} else {
		cx = body - 1 - radius
	}
	cy := dy
	if dy < radius {
		cy = radius
	} else {
		cy = body - 1 - radius
	}
	ddx := float64(dx - cx)
	ddy := float64(dy - cy)
	return ddx*ddx+ddy*ddy <= float64(radius*radius)
}

// rimPixel is true when the pixel is inside the mask but has an outside
// 4-neighbour (or sits on the piece's own border).
func rimPixel(dx, dy, size int) bool {
	if !inPieceMask(dx, dy, size) {
		return false
	}
	for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		nx, ny := dx+d[0], dy+d[1]
		if nx < 0 || ny < 0 || nx >= size || ny >= size || !inPieceMask(nx, ny, size) {
			return true
		}
	}
	return false
}
