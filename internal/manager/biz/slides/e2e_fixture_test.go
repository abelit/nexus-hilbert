package slides

import (
	"flag"
	"fmt"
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

// denseE2EDeck is a near-limit deck used by the browser spec to prove that
// runtime auto-fit keeps the last bullet and column fully inside the 16:9
// stage in both playback and print.
func denseE2EDeck() Deck {
	bullets := make([]Bullet, maxBullets)
	for i := range bullets {
		bullets[i] = Bullet{
			Text: fmt.Sprintf("DENSE-BULLET-%02d ", i+1) +
				strings.Repeat("稳定运行与容量规划持续提升服务质量。", 15),
			Detail: fmt.Sprintf("DENSE-DETAIL-%02d ", i+1) +
				strings.Repeat("自动聚合与容量分析显著降低告警噪声并提升资源利用率。", 18),
		}
	}
	columns := make([]Column, maxColumns)
	for c := range columns {
		items := make([]string, maxColumnBullets)
		for j := range items {
			items[j] = fmt.Sprintf("DENSE-COL-%d-%d ", c+1, j+1) +
				strings.Repeat("按服务拆分巡检项并跟踪修复进度。", 11)
		}
		columns[c] = Column{Heading: fmt.Sprintf("COLUMN-%d", c+1), Bullets: items}
	}
	return Deck{
		Title: "密集演示",
		Theme: ThemeLight,
		Slides: []Slide{
			{Layout: "bullets", Title: "密集要点", Bullets: bullets},
			{Layout: "columns", Title: "密集分栏", Columns: columns},
		},
	}
}

func TestE2EFixtureDense(t *testing.T) {
	const path = "../../../../web/e2e/fixtures/slides-deck-dense.html"
	html, count, err := Render(denseE2EDeck())
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("dense fixture slide count = %d, want 2", count)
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
		t.Fatalf("missing dense fixture; run go test ./internal/manager/biz/slides -run TestE2EFixture -update: %v", err)
	}
	if string(want) != string(html) {
		t.Fatal("dense fixture drift; run go test ./internal/manager/biz/slides -run TestE2EFixture -update")
	}
	s := string(html)
	for _, marker := range []string{
		"DENSE-BULLET-08",
		"DENSE-DETAIL-08",
		"DENSE-COL-3-6",
		`data-slide="2"`,
	} {
		if !strings.Contains(s, marker) {
			t.Errorf("dense fixture missing marker %q", marker)
		}
	}
	if got := strings.Count(s[strings.Index(s, "</head>"):], `data-density="dense"`); got != 2 {
		t.Fatalf("dense fixture density markers = %d, want 2", got)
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
