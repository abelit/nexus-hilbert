package slides

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateFixture = flag.Bool("update", false, "rewrite web/e2e/fixtures/slides-deck.html")

// sampleE2EDeck is the deck rendered into the checked-in browser fixture.
// The Playwright spec asserts its visible text and ASCII markers, so keep
// the content stable when the fixture is regenerated.
func sampleE2EDeck() Deck {
	return Deck{
		Title:    "季度运维回顾",
		Subtitle: "Q4 OPS REVIEW",
		Theme:    ThemeLight,
		Slides: []Slide{
			{Layout: "title"},
			{
				Layout: "bullets",
				Title:  "关键进展",
				Notes:  "SLIDE-TWO-NOTES",
				Bullets: []Bullet{
					{Text: "SLIDE-TWO-BULLET", Detail: "核心服务可用性 99.98%"},
					{Text: "告警噪声下降", Detail: "自动聚合后告警量减少 42%"},
				},
			},
			{
				Layout: "chart",
				Title:  "可用性趋势",
				Notes:  "SLIDE-THREE-NOTES",
				Chart: &Chart{
					Labels: []string{"Q1", "Q2", "Q3", "Q4"},
					Series: []Series{
						{Name: "可用性", Values: []float64{94, 96.5, 98, 99.5}},
						{Name: "自动化率", Values: []float64{62, 70, 78, 86}},
					},
					Unit:    "%",
					Caption: "SLIDE-THREE-CAPTION",
				},
			},
		},
	}
}

func TestE2EFixture(t *testing.T) {
	const path = "../../../../web/e2e/fixtures/slides-deck.html"
	html, count, err := Render(sampleE2EDeck())
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("fixture slide count = %d, want 3", count)
	}
	if *updateFixture {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, html, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing fixture; run go test ./internal/manager/biz/slides -run TestE2EFixture -update: %v", err)
	}
	if string(want) != string(html) {
		t.Fatal("fixture drift; run go test ./internal/manager/biz/slides -run TestE2EFixture -update")
	}
	// Guard the browser hooks and markers the Playwright spec relies on.
	s := string(html)
	for _, marker := range []string{
		"季度运维回顾",
		"Q4 OPS REVIEW",
		"SLIDE-TWO-BULLET",
		"SLIDE-TWO-NOTES",
		"SLIDE-THREE-CAPTION",
		`data-deck-action="print"`,
		`data-deck-goto="2"`,
	} {
		if !strings.Contains(s, marker) {
			t.Errorf("fixture missing marker %q", marker)
		}
	}
}
