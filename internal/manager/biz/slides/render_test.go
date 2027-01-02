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
		`data-theme-mode="system"`,
		`default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'`,
		`class="deck-stage"`,
		`<main class="deck-stage">`,
		`class="slide slide-title"`,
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
		{Layout: "statement", Title: "Latency down 42%", Lead: "Faster recovery", Tags: []string{"p95"}},
		{Layout: "compare", Title: "Before and after", Compare: &Compare{LeftTitle: "Before", RightTitle: "After", Rows: []CompareRow{{Label: "Alerts", Before: "78", After: "42", Delta: "-46%"}}}},
		{Layout: "steps", Title: "Plan", Steps: []Step{{Title: "Step one", Detail: "Do it", Meta: "Goal"}}},
		{Layout: "closing", Title: "Thanks"},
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
		"Latency down",
		"Faster recovery",
		"Before and after",
		"Before",
		"After",
		"Step one",
		"Thanks",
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
	if !strings.Contains(s, `<h1 class="cover-title">Deck Title</h1>`) {
		t.Error("title slide did not fall back to deck title")
	}
	if !strings.Contains(s, `<p class="cover-sub">Deck Subtitle</p>`) {
		t.Error("title slide did not fall back to deck subtitle")
	}
	if !strings.Contains(s, `<h1 class="cover-title">Custom Title</h1>`) {
		t.Error("title slide override title missing")
	}
	if !strings.Contains(s, `<p class="cover-sub">Custom Subtitle</p>`) {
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
		`class="legend"`,
		`chart-bar chart-series-1`,
		`chart-bar chart-series-2`,
		`chart-grid-line`,
		`chart-axis-line`,
		`chart-x-label`,
		`chart-value-label chart-value-series-1`,
		`ms</text>`,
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
	for _, action := range []string{"prev", "next", "overview", "notes", "theme", "fullscreen", "print"} {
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
		"KeyF", "KeyO", "KeyN", "KeyT", "requestFullscreen", "replaceState", "window.print",
		"data-deck-goto", "data-deck-ready", "本页无备注 / No notes for this slide",
		"deck-measuring", "fitSlides", "beforeprint", "ResizeObserver", "isInteractive",
		"data-theme-mode", "matchMedia", "applyTheme", "cycleTheme", "prefers-color-scheme: dark",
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
		`aria-label="主题：跟随系统 / Theme: System"`,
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
	if !regexp.MustCompile(`<html [^>]*data-theme="light"[^>]*>`).MatchString(s) {
		t.Fatal("static document must render the light theme")
	}
	if strings.Contains(s, `data-deck-ready="true"`) || strings.Contains(s, `data-deck-ready>`) {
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

func TestRenderThemesAndBootstrap(t *testing.T) {
	cases := []struct {
		theme     string
		wantTheme string
		wantMode  string
	}{
		{ThemeLight, ThemeLight, ThemeLight},
		{ThemeDark, ThemeDark, ThemeDark},
		{ThemeSystem, ThemeLight, ThemeSystem},
		{"", ThemeLight, ThemeSystem},
	}
	for _, tc := range cases {
		d := validDeck()
		d.Theme = tc.theme
		html, _, err := Render(d)
		if err != nil {
			t.Fatalf("theme %q: %v", tc.theme, err)
		}
		s := string(html)
		wantTag := `data-theme="` + tc.wantTheme + `" data-theme-mode="` + tc.wantMode + `"`
		if !strings.Contains(s, wantTag) {
			t.Errorf("theme %q: missing %q", tc.theme, wantTag)
		}
		if !strings.Contains(s, `matchMedia("(prefers-color-scheme: dark)")`) {
			t.Errorf("theme %q: missing system bootstrap", tc.theme)
		}
		if !strings.Contains(s, `html[data-theme="light"]`) || !strings.Contains(s, `html[data-theme="dark"]`) {
			t.Errorf("theme %q: both theme token scopes must be embedded", tc.theme)
		}
		// System mode resolves before first paint; explicit modes keep their theme.
		if tc.theme == ThemeSystem || tc.theme == "" {
			if !strings.Contains(s, `root.setAttribute("data-theme", dark ? "dark" : "light")`) {
				t.Errorf("theme %q: bootstrap must resolve system mode", tc.theme)
			}
		}
	}
}

func TestRenderNewLayoutsFieldsAndStatuses(t *testing.T) {
	d := Deck{
		Title:  "Ops Review",
		Kicker: "2027 Q1 · 运维季度回顾",
		Footer: "Platform Reliability · 2027-04-08",
		Slides: []Slide{
			{Layout: "title"},
			{Layout: "section", Kicker: "Part one", Title: "Overview", Stat: "99.98%", StatLabel: "uptime"},
			{Layout: "section", Kicker: "Part two", Title: "Plan"},
			{
				Layout: "statement", Kicker: "结论", Title: "Alerts down 42% and uptime 99.98%",
				Lead: "MTTR fell to 8.4 min.", Tags: []string{"99.98%", "42%"},
			},
			{
				Layout: "kpi", Kicker: "指标", Title: "KPIs", Subtitle: "vs last quarter",
				Stats: []Stat{
					{Label: "Uptime", Value: "99.98%", Hint: "+0.18pt", Tone: "good", Spark: []float64{99.6, 99.98}},
					{Label: "Alerts", Value: "1,284", Hint: "-42%", Tone: "warn"},
				},
			},
			{
				Layout: "compare", Kicker: "成效", Title: "Before and after", Subtitle: "Q3 → Q1",
				Compare: &Compare{LeftTitle: "Before", RightTitle: "After", Rows: []CompareRow{
					{Label: "Daily alerts", Before: "78", After: "42", Delta: "-46%"},
				}},
			},
			{
				Layout: "table", Kicker: "SLO", Title: "Service SLO",
				Table: &Table{
					Headers:      []string{"Service", "State"},
					Rows:         [][]string{{"gateway", "稳定"}, {"router", "关注"}, {"bus", "风险"}, {"other", "未知"}},
					StatusColumn: 2,
				},
			},
			{
				Layout: "steps", Kicker: "Plan", Title: "Q2 plan",
				Steps: []Step{{Title: "Automate", Detail: "Cover 92%", Meta: "Goal 92%"}, {Title: "Triage", Detail: "Less noise", Meta: "Goal -30%"}},
			},
			{Layout: "closing", Kicker: "讨论", Title: "Next steps", Subtitle: "Review and Q2 goals"},
		},
	}
	html, count, err := Render(d)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if count != len(d.Slides) {
		t.Fatalf("count = %d, want %d", count, len(d.Slides))
	}
	s := string(html)
	for _, want := range []string{
		"2027 Q1 · 运维季度回顾",
		"Platform Reliability · 2027-04-08",
		`<div class="section-index">01</div>`,
		`<div class="section-index">02</div>`,
		`<div class="section-stat"><strong>99.98%</strong><span>uptime</span></div>`,
		`<span class="num">42%</span>`,
		`<span class="num">99.98%</span>`,
		`<span class="tag">99.98%</span>`,
		`kpi-hint tone-good has-arrow`,
		`kpi-hint tone-warn has-arrow is-down`,
		`class="kpi-spark"`,
		`class="compare-grid"`,
		`<span class="row-label">Daily alerts</span>`,
		`<em class="delta">-46%</em>`,
		`<span class="status status-good"><i aria-hidden="true"></i>稳定</span>`,
		`<span class="status status-warn"><i aria-hidden="true"></i>关注</span>`,
		`<span class="status status-bad"><i aria-hidden="true"></i>风险</span>`,
		`<span class="status status-neutral"><i aria-hidden="true"></i>未知</span>`,
		`class="steps-grid steps-grid--2"`,
		`<span class="step-num">01</span>`,
		`<span class="step-num">02</span>`,
		`class="slide slide-closing"`,
		`class="art art-editorial"`,
		`class="art art-midnight"`,
		`class="brand-extra"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(s, "data-theme-mode=\"system\"") && !strings.Contains(s, "data-theme=\"light\"") {
		t.Fatal("system theme must start with the light theme before bootstrap")
	}
}

func TestRenderEscapesStatementTagsCompareStepsAndKicker(t *testing.T) {
	d := Deck{
		Title:  "Safe",
		Kicker: `</span><img src=x onerror=alert(1)>`,
		Footer: `<script>alert(2)</script>`,
		Slides: []Slide{
			{
				Layout: "statement", Title: `Growth <script>alert(3)</script> 42%`,
				Lead: `<b>lead</b>`, Tags: []string{`<iframe>`},
			},
			{
				Layout: "compare", Title: "Compare",
				Compare: &Compare{LeftTitle: `<svg onload=alert(4)>`, RightTitle: "After", Rows: []CompareRow{
					{Label: `<b>L</b>`, Before: `<i>B</i>`, After: `<u>A</u>`, Delta: `<em>D</em>`},
				}},
			},
			{
				Layout: "steps", Title: "Steps",
				Steps: []Step{{Title: `<script>alert(5)</script>`, Detail: `<img src=y onerror=alert(6)>`, Meta: `<b>M</b>`}},
			},
			{
				Layout: "table", Title: "Table",
				Table: &Table{Headers: []string{"A", "状态"}, Rows: [][]string{{"x", `</span><script>alert(7)</script>`}}, StatusColumn: 2},
			},
		},
	}
	html, _, err := Render(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, bad := range []string{
		`<img src=x onerror=alert(1)>`, `<script>alert(2)</script>`, `<script>alert(3)</script>`,
		`<b>lead</b>`, `<iframe>`, `<svg onload=alert(4)>`, `<b>L</b>`, `<i>B</i>`,
		`<script>alert(5)</script>`, `<img src=y onerror=alert(6)>`, `<script>alert(7)</script>`,
	} {
		if strings.Contains(s, bad) {
			t.Fatalf("unescaped %q", bad)
		}
	}
	for _, escaped := range []string{
		`&lt;script&gt;alert(3)&lt;/script&gt;`, `<span class="num">42%</span>`,
		`&lt;img src=x onerror=alert(1)&gt;`, `&lt;iframe&gt;`,
	} {
		if !strings.Contains(s, escaped) {
			t.Errorf("missing escaped %q", escaped)
		}
	}
}
