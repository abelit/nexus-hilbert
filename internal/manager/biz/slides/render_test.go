package slides

import (
	"math"
	"regexp"
	"strings"
	"testing"
)

func TestRenderStructureAndDefaults(t *testing.T) {
	html, count, err := Render(validDeck())
	if err != nil || count != 1 {
		t.Fatalf("render = %d, %v", count, err)
	}
	s := string(html)
	for _, want := range []string{
		"<!doctype html>",
		`data-theme="light"`,
		`default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'`,
		`class="deck-stage"`,
		`<main class="deck-stage">`,
		`class="slide"`,
		`data-slide="1"`,
		`data-active`,
		`<title>Weekly Ops</title>`,
		`Weekly Ops`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(s, `data-slide="`) != 1 {
		t.Fatalf("slide count mismatch")
	}
}

func TestRenderEscapesAllContent(t *testing.T) {
	d := Deck{Title: `</title><script>alert(1)</script>`, Slides: []Slide{
		{Layout: "title", Subtitle: `<img src=x onerror=alert(1)>`},
		{Layout: "bullets", Title: `T<svg onload=alert(1)>`, Bullets: []Bullet{{Text: `<script>alert(2)</script>`}}},
		{Layout: "table", Title: "T", Table: &Table{Headers: []string{`<b>H</b>`}, Rows: [][]string{{`<iframe>`}}}},
		{Layout: "chart", Title: "C", Chart: &Chart{Labels: []string{`<script>alert(3)</script>`}, Series: []Series{{Name: "s", Values: []float64{1}}}}},
	}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, bad := range []string{`alert(1)</script>`, `<img src=x onerror`, `<svg onload`, `<script>alert(2)</script>`, `<iframe>`, `<b>H</b>`} {
		if strings.Contains(s, bad) {
			t.Fatalf("unescaped %q", bad)
		}
	}
	for _, escaped := range []string{`&lt;script&gt;alert(2)&lt;/script&gt;`, `&lt;img src=x onerror=alert(1)&gt;`} {
		if !strings.Contains(s, escaped) {
			t.Errorf("missing escaped %q", escaped)
		}
	}
}

func TestRenderAllLayoutsAndChart(t *testing.T) {
	d := Deck{Title: "Ops", Subtitle: "Weekly report", Slides: []Slide{
		{Layout: "title"},
		{Layout: "section", Title: "Agenda"},
		{Layout: "bullets", Title: "Findings", Bullets: []Bullet{{Text: "CPU ok", Detail: "p95 41%"}}},
		{Layout: "kpi", Title: "KPIs", Stats: []Stat{{Label: "Hosts", Value: "32", Hint: "online"}}},
		{Layout: "columns", Title: "Compare", Columns: []Column{{Heading: "A", Bullets: []string{"one"}}}},
		{Layout: "table", Title: "List", Table: &Table{Headers: []string{"Name", "State"}, Rows: [][]string{{"db-1", "ok"}}}},
		{Layout: "chart", Title: "Trend", Chart: &Chart{Labels: []string{"Mon", "Tue"}, Series: []Series{{Name: "CPU", Values: []float64{1.5, 2.0}}}}},
	}}
	html, count, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if count != len(d.Slides) {
		t.Fatalf("count = %d, want %d", count, len(d.Slides))
	}
	s := string(html)
	if got := strings.Count(s, `data-slide="`); got != len(d.Slides) {
		t.Fatalf("slide sections = %d, want %d", got, len(d.Slides))
	}
	if got := strings.Count(s, " data-active"); got != 1 {
		t.Fatalf("data-active occurrences = %d, want 1", got)
	}
	for _, want := range []string{
		"Ops",
		"Weekly report",
		"CPU ok",
		"p95 41%",
		"Hosts",
		"32",
		"Compare",
		"db-1",
		"Mon",
		`<svg`,
		`role="img"`,
		`<rect`,
		`<table`,
		`<thead`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRenderTitleSlideFallbackAndOverride(t *testing.T) {
	d := Deck{Title: "Deck Title", Subtitle: "Deck Subtitle", Slides: []Slide{
		{Layout: "title"},
		{Layout: "title", Title: "Custom Title", Subtitle: "Custom Subtitle"},
	}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if !strings.Contains(s, `<h1 class="slide-title">Deck Title</h1>`) {
		t.Error("title slide did not fall back to deck title")
	}
	if !strings.Contains(s, `<p class="slide-subtitle">Deck Subtitle</p>`) {
		t.Error("title slide did not fall back to deck subtitle")
	}
	if !strings.Contains(s, `<h1 class="slide-title">Custom Title</h1>`) {
		t.Error("title slide override title missing")
	}
	if !strings.Contains(s, `<p class="slide-subtitle">Custom Subtitle</p>`) {
		t.Error("title slide override subtitle missing")
	}
}

func TestRenderChartIncludesAxesLegendUnitAndDataTable(t *testing.T) {
	d := Deck{Title: "Ops", Slides: []Slide{{
		Layout: "chart",
		Title:  "Latency",
		Chart: &Chart{
			Labels:  []string{"Mon", "Tue"},
			Series:  []Series{{Name: "p50", Values: []float64{10, 20}}, {Name: "p95 <ms>", Values: []float64{30, 40}}},
			Unit:    "ms",
			Caption: "Weekly latency",
		},
	}}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{
		`aria-labelledby="chart-title-1"`,
		`<title id="chart-title-1">Latency</title>`,
		`class="chart-legend"`,
		`chart-series-1`,
		`chart-series-2`,
		`chart-grid-line`,
		`chart-axis-line`,
		`chart-x-label`,
		`>ms</text>`,
		`p95 &lt;ms&gt;`,
		`class="chart-table visually-hidden"`,
		`Weekly latency`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(s, "p95 <ms>") {
		t.Fatal("series name was not escaped in SVG")
	}
}

func TestRenderChartHandlesZeroAndExtremeValues(t *testing.T) {
	cases := []Chart{
		{Labels: []string{"A"}, Series: []Series{{Name: "zero", Values: []float64{0}}}},
		{Labels: []string{"A", "B"}, Series: []Series{{Name: "huge", Values: []float64{math.MaxFloat64, -math.MaxFloat64}}}},
		{Labels: []string{"A"}, Series: []Series{{Name: "tiny", Values: []float64{1e-12}}}},
		{Labels: []string{strings.Repeat("界", 80)}, Series: []Series{{Name: strings.Repeat("s", 60), Values: []float64{1}}}},
	}
	for i, ch := range cases {
		d := Deck{Title: "Ops", Slides: []Slide{{Layout: "chart", Title: "C", Chart: &ch}}}
		html, _, err := Render(d)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		s := string(html)
		for _, bad := range []string{"NaN", "Inf", `="-"`, `="+"`} {
			if strings.Contains(s, bad) {
				t.Fatalf("case %d: output contains %q", i, bad)
			}
		}
	}
}

func TestRenderNotesCarriedForRuntime(t *testing.T) {
	d := Deck{Title: "Ops", Slides: []Slide{{Layout: "title", Notes: "Speaker notes & <reminders>"}}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if !strings.Contains(s, `data-notes=`) {
		t.Fatal("notes attribute missing")
	}
	if strings.Contains(s, "<reminders>") {
		t.Fatal("notes were not escaped")
	}
}

func TestRenderEmbedsStylesAndScript(t *testing.T) {
	html, _, err := Render(validDeck())
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{
		"<style>",
		"aspect-ratio: 16 / 9",
		`[data-theme="dark"]`,
		"system-ui",
		"<script>",
		"</script>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if regexp.MustCompile(`(?:src|href)="https?://`).MatchString(s) {
		t.Fatal("rendered deck loads external resources")
	}
	if strings.Contains(s, "@import") {
		t.Fatal("embedded CSS imports external resources")
	}
}

func TestRenderRejectsInvalidDeck(t *testing.T) {
	d := validDeck()
	d.Slides = nil
	html, _, err := Render(d)
	if err == nil || len(html) != 0 {
		t.Fatalf("invalid deck rendered: %q, %v", html, err)
	}
}

func TestRenderThemeDark(t *testing.T) {
	d := validDeck()
	d.Theme = ThemeDark
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(html), `data-theme="dark"`) {
		t.Fatal("theme missing")
	}
}

func TestRenderIncludesPlaybackChromeAndRuntime(t *testing.T) {
	html, _, err := Render(validDeck())
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, action := range []string{"prev", "next", "overview", "notes", "fullscreen", "print"} {
		if !strings.Contains(s, `data-deck-action="`+action+`"`) {
			t.Errorf("missing control %s", action)
		}
	}
	for _, want := range []string{
		`class="deck-controls"`,
		`role="toolbar"`,
		"deck-overview",
		"deck-notes",
		"deck-counter",
		`data-deck-goto="1"`,
		"<script>",
		"print-color-adjust: exact",
		"prefers-reduced-motion",
		"@page",
		"@media print",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if regexp.MustCompile(`(?:src|href)="https?://`).MatchString(s) {
		t.Fatal("rendered deck loads external resources")
	}
}

func TestRuntimeAssetHooks(t *testing.T) {
	js, err := assetFiles.ReadFile("assets/deck.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	for _, want := range []string{
		"ArrowRight", "ArrowLeft", "PageUp", "PageDown", "Space", "Home", "End",
		"KeyF", "KeyO", "KeyN", "requestFullscreen", "replaceState", "window.print",
		"data-deck-goto", "data-deck-ready", "本页无备注 / No notes for this slide",
		"deck-measuring", "fitSlides", "beforeprint", "ResizeObserver", "isInteractive",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("runtime missing %q", want)
		}
	}
	for _, bad := range []string{"fetch(", "XMLHttpRequest", "eval(", "new Function", "https://", "http://"} {
		if strings.Contains(s, bad) {
			t.Errorf("runtime must not contain %q", bad)
		}
	}
}

func TestSlideDensityHeuristic(t *testing.T) {
	denseBullets := make([]Bullet, 6)
	for i := range denseBullets {
		denseBullets[i] = Bullet{Text: "x"}
	}
	denseColumns := make([]Column, 3)
	for i := range denseColumns {
		bs := make([]string, 5)
		for j := range bs {
			bs[j] = "x"
		}
		denseColumns[i] = Column{Heading: "h", Bullets: bs}
	}
	denseKPI := make([]Stat, 5)
	for i := range denseKPI {
		denseKPI[i] = Stat{Label: "l", Value: "v"}
	}
	denseTable := &Table{Headers: []string{"a"}, Rows: make([][]string, 9)}
	for i := range denseTable.Rows {
		denseTable.Rows[i] = []string{"x"}
	}

	cases := []struct {
		name  string
		slide Slide
		want  bool
	}{
		{"title", Slide{Layout: "title"}, false},
		{"short bullets", Slide{Layout: "bullets", Bullets: []Bullet{{Text: "short"}}}, false},
		{"many bullets", Slide{Layout: "bullets", Bullets: denseBullets}, true},
		{"long bullets", Slide{Layout: "bullets", Bullets: []Bullet{{Text: strings.Repeat("界", 300), Detail: strings.Repeat("界", 500)}}}, true},
		{"short columns", Slide{Layout: "columns", Columns: []Column{{Heading: "H", Bullets: []string{"one"}}}}, false},
		{"many columns", Slide{Layout: "columns", Columns: denseColumns}, true},
		{"few stats", Slide{Layout: "kpi", Stats: []Stat{{Label: "L", Value: "1"}}}, false},
		{"many stats", Slide{Layout: "kpi", Stats: denseKPI}, true},
		{"small table", Slide{Layout: "table", Table: &Table{Headers: []string{"a"}, Rows: [][]string{{"x"}}}}, false},
		{"dense table", Slide{Layout: "table", Table: denseTable}, true},
		{"chart", Slide{Layout: "chart", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1}}}}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := slideIsDense(tc.slide); got != tc.want {
				t.Fatalf("slideIsDense = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRenderEmitsDensityMarker(t *testing.T) {
	bullets := make([]Bullet, 8)
	for i := range bullets {
		bullets[i] = Bullet{Text: "x"}
	}
	d := Deck{Title: "Ops", Slides: []Slide{
		{Layout: "title"},
		{Layout: "bullets", Title: "Dense", Bullets: bullets},
	}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if got := strings.Count(s[strings.Index(s, "</head>"):], `data-density="dense"`); got != 1 {
		t.Fatalf("density markers = %d, want 1", got)
	}
	if !strings.Contains(s, `data-slide="2" aria-roledescription="slide" aria-label="2 / 2" data-density="dense"`) {
		t.Fatal("dense marker missing on dense slide section")
	}
}

func TestRenderDarkThemeKeepsPrintColors(t *testing.T) {
	d := validDeck()
	d.Theme = ThemeDark
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if !strings.Contains(s, `data-theme="dark"`) || !strings.Contains(s, "print-color-adjust: exact") {
		t.Fatal("dark theme must be preserved for print with exact color adjustment")
	}
}

func TestRenderChromeIsBilingualAndHiddenByDefault(t *testing.T) {
	html, _, err := Render(validDeck())
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{
		`aria-label="上一页 / Previous slide"`,
		`aria-label="下一页 / Next slide"`,
		`aria-label="幻灯片概览 / Slide overview"`,
		`aria-label="演讲者备注 / Speaker notes"`,
		`aria-label="全屏 / Fullscreen"`,
		`aria-label="打印 / Print"`,
		"data-deck-overview hidden",
		"data-deck-notes hidden",
		"break-after: page",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRenderChromeHiddenUntilRuntimeReady(t *testing.T) {
	html, _, err := Render(validDeck())
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	// Thumbnails load the rendered document with scripts disabled (sandbox=""),
	// so the static document must keep playback chrome hidden until deck.js
	// marks the root ready.
	if !strings.Contains(s, `<html data-theme="light">`) {
		t.Fatal("static document must not carry the data-deck-ready marker")
	}
	for _, pattern := range []string{
		`\.deck-controls\s*\{[^}]*\bdisplay:\s*none\b`,
		`\.deck-progress\s*\{[^}]*\bdisplay:\s*none\b`,
		`html\[data-deck-ready\]\s+\.deck-controls\s*\{[^}]*\bdisplay:\s*flex\b`,
		`html\[data-deck-ready\]\s+\.deck-progress\s*\{[^}]*\bdisplay:\s*block\b`,
	} {
		if !regexp.MustCompile(pattern).MatchString(s) {
			t.Errorf("missing CSS readiness rule %q", pattern)
		}
	}
	if !strings.Contains(s, `document.documentElement.setAttribute("data-deck-ready", "true")`) {
		t.Error("runtime does not set the data-deck-ready marker")
	}
}

func TestRenderOverviewDoesNotDuplicateChartIDs(t *testing.T) {
	d := Deck{Title: "Ops", Slides: []Slide{
		{Layout: "title"},
		{Layout: "chart", Title: "Trend", Chart: &Chart{Labels: []string{"Mon"}, Series: []Series{{Name: "CPU", Values: []float64{1}}}}},
	}}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	if got := strings.Count(s, `id="chart-title-2"`); got != 1 {
		t.Fatalf("chart title id occurrences = %d, want 1", got)
	}
	if got := strings.Count(s, `class="deck-overview-item"`); got != len(d.Slides) {
		t.Fatalf("overview entries = %d, want %d", got, len(d.Slides))
	}
	if !strings.Contains(s, `aria-labelledby="chart-title-2"`) {
		t.Fatal("chart SVG missing from slide")
	}
}
