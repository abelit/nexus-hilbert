# HTML Slides Presentation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `create_slides` agent capability that turns structured content into a self-contained, PPT-like playable HTML deck stored and played as a new "演示" artifact kind under 产物.

**Architecture:** A new `internal/manager/biz/slides` package validates a structured `Deck` and renders escaped HTML via `html/template` plus an embedded trusted CSS/JS runtime. The existing pages `FileStore` stores slides with `kind=slides` metadata; HTTP serves them under a dedicated script-enabled sandboxed CSP (never `allow-same-origin`). The `create_slides` tool is wired into chat (v2/v3), registry, workflow tool bag and flow prompt generation. The React artifacts page adds a 演示 tab, a `PresentationViewer` for preview/full-screen playback, and reuses share/delete/download.

**Tech Stack:** Go stdlib `html/template` + `embed`, existing manager biz/data/server layers; React 18 + TypeScript + Tailwind 3; Vitest + MSW; Playwright.

**Spec:** `docs/superpowers/specs/2027-01-02-html-slides-presentation-design.md`

## Global Constraints

- Slides HTML is generated only from structured `slides.Deck` via `html/template`; no model-authored HTML/CSS/JS, no raw HTML fields, no external network resources or fonts.
- Slides CSP (exact):
  `sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'`
  Never combine `allow-scripts` with `allow-same-origin`. Ordinary pages keep exact CSP `sandbox allow-popups allow-downloads` and script-disabled viewer.
- In-app presentation iframe sandbox is exactly `allow-scripts allow-modals allow-downloads`; meta CSP embedded in deck HTML is:
  `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'`
- Tool: name `create_slides`, `Class: "write"`, `Confirmation: not-required`, core tier, always-available in v2 and v3 worker filters; not exposed to external MCP.
- Limits (by rune unless noted): slides 1–40 inclusive (cover included, no auto cover); deck title ≤200 required, subtitle ≤200; slide title ≤120, subtitle ≤200, notes ≤1000; bullets ≤8 (`text` 300, `detail` 500); stats ≤6 (`label`/`value` 60, `hint` 120); columns ≤3 (`heading` 80, bullet 200 each, ≤6 each); table ≤8 columns × 15 rows (`caption` 160, header 60, cell 120, row widths == headers); chart ≤4 series × 12 points (`caption`/`unit` 160, labels count == every series values count, finite numbers); layouts: `title`, `section`, `bullets`, `kpi`, `table`, `chart`, `columns`; theme `light` (default) or `dark`.
- Cover: `Render` does not auto-insert; `slides[0]` is page 1. A `title`-layout slide may omit `title`/`subtitle`, falling back to deck `title`/`subtitle`. Other layouts require non-empty slide `title`. `slide_count == len(slides)`.
- No DB migrations, no new third-party Go/npm dependencies, no new sidebar item; entry is 产物 → 演示 (`/pages?tab=slides`) plus command palette route.
- All new React user-visible strings use `tr('中文', 'English')`; reuse `PageHeader`/`Tabs`/`Modal`/`EmptyStateCard`/`Button`; follow `docs/design/frontend-design-language.md`.
- Commit messages/PR text English, Conventional Commits; no Han characters in commit messages.
- Spec's non-goals (external MCP exposure, images/videos, .pptx, editor, presenter view) stay out of scope.

## Review Focus

- **Malicious or malformed content**: titles/bullets/table cells/chart labels containing `<script>`, `<img onerror>`, HTML entities, very long Unicode, or NaN/Inf chart values — must be escaped or rejected without breaking template structure; owned by Tasks 1–2 tests.
- **Sandbox isolation**: slides HTML must never be able to read parent `localStorage`/DOM or make network requests; any `allow-same-origin` regression or missing CSP must fail tests — owned by Tasks 5, 9, 12.
- **Print/PDF fidelity**: dark theme decks, many slides, and controls/overlays — print keeps deck theme, hides chrome, all slides visible one per page with exact page count; owned by Tasks 3, 12.
- **Legacy pages compatibility**: pages without `kind` and ordinary `serve_page` output must keep the script-disabled CSP/viewer and existing print flow; owned by Tasks 4, 5, 9, 12.
- **Near-limit decks through workflow string substitution**: 40 slides with quotes/newlines in cells and `slides` passed as a JSON string via `{{nodes.x.output.answer}}` must coerce correctly; owned by Tasks 1, 8.

---

### Task 1: Slides deck model and validation

**Files:**
- Create: `internal/manager/biz/slides/deck.go`
- Test: `internal/manager/biz/slides/deck_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces: package `slides`:
  ```go
  const (
      ThemeLight  = "light"
      ThemeDark   = "dark"
      MaxSlides   = 40
  )
  type Deck struct {
      Title    string  `json:"title"`
      Subtitle string  `json:"subtitle,omitempty"`
      Theme    string  `json:"theme,omitempty"`
      Slides   []Slide `json:"slides"`
  }
  type Slide struct {
      Layout   string   `json:"layout"`
      Title    string   `json:"title,omitempty"`
      Subtitle string   `json:"subtitle,omitempty"`
      Bullets  []Bullet `json:"bullets,omitempty"`
      Stats    []Stat   `json:"stats,omitempty"`
      Columns  []Column `json:"columns,omitempty"`
      Table    *Table   `json:"table,omitempty"`
      Chart    *Chart   `json:"chart,omitempty"`
      Notes    string   `json:"notes,omitempty"`
  }
  type Bullet struct { Text string `json:"text"`; Detail string `json:"detail,omitempty"` }
  type Stat struct { Label string `json:"label"`; Value string `json:"value"`; Hint string `json:"hint,omitempty"` }
  type Column struct { Heading string `json:"heading"`; Bullets []string `json:"bullets"` }
  type Table struct { Headers []string `json:"headers"`; Rows [][]string `json:"rows"`; Caption string `json:"caption,omitempty"` }
  type Chart struct { Labels []string `json:"labels"`; Series []Series `json:"series"`; Unit string `json:"unit,omitempty"`; Caption string `json:"caption,omitempty"` }
  type Series struct { Name string `json:"name"`; Values []float64 `json:"values"` }
  func Validate(d Deck) error
  ```
- `Validate` applies all limits and rules in Global Constraints; empty `Theme` is valid (means light); unknown layout/theme and layout-specific missing payloads return errors mentioning the slide index (1-based) and field.

- [ ] **Step 1: Write failing tests** in `deck_test.go`

```go
func validDeck() Deck {
    return Deck{Title: "Weekly Ops", Slides: []Slide{{Layout: "title"}}}
}

func TestValidateAcceptsMinimalAndAllLayouts(t *testing.T) {
    if err := Validate(validDeck()); err != nil { t.Fatalf("minimal: %v", err) }
    d := Deck{Title: "Ops", Theme: ThemeDark, Slides: []Slide{
        {Layout: "title"},
        {Layout: "section", Title: "Agenda"},
        {Layout: "bullets", Title: "Findings", Bullets: []Bullet{{Text: "CPU ok", Detail: "p95 41%"}}},
        {Layout: "kpi", Title: "KPIs", Stats: []Stat{{Label: "Hosts", Value: "32", Hint: "online"}}},
        {Layout: "columns", Title: "Compare", Columns: []Column{{Heading: "A", Bullets: []string{"one"}}}},
        {Layout: "table", Title: "List", Table: &Table{Headers: []string{"Name", "State"}, Rows: [][]string{{"db-1", "ok"}}}},
        {Layout: "chart", Title: "Trend", Chart: &Chart{Labels: []string{"Mon", "Tue"}, Series: []Series{{Name: "CPU", Values: []float64{1.5, 2.0}}}}},
    }}
    if err := Validate(d); err != nil { t.Fatalf("all layouts: %v", err) }
}

func TestValidateCoverFallbackAndLayoutTitles(t *testing.T) {
    d := validDeck(); d.Slides = []Slide{{Layout: "title"}, {Layout: "section", Title: ""}}
    if err := Validate(d); err == nil { t.Fatal("non-title layout without title must fail") }
    d = validDeck(); d.Slides = []Slide{{Layout: "title", Title: "Custom", Subtitle: "Sub"}}
    if err := Validate(d); err != nil { t.Fatalf("title slide override: %v", err) }
}

func TestValidateLimitsAndShapes(t *testing.T) {
    cases := map[string]func(*Deck){
        "empty slides": func(d *Deck) { d.Slides = nil },
        "too many slides": func(d *Deck) { d.Slides = make([]Slide, 41); for i := range d.Slides { d.Slides[i] = Slide{Layout: "title"} } },
        "missing deck title": func(d *Deck) { d.Title = "" },
        "bad layout": func(d *Deck) { d.Slides = []Slide{{Layout: "bogus", Title: "x"}} },
        "bad theme": func(d *Deck) { d.Theme = "blue" },
        "too many bullets": func(d *Deck) { bs := make([]Bullet, 9); for i := range bs { bs[i] = Bullet{Text: "x"} }; d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: bs}} },
        "bullet text too long": func(d *Deck) { d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: []Bullet{{Text: strings.Repeat("a", 301)}}}} },
        "too many stats": func(d *Deck) { st := make([]Stat, 7); d.Slides = []Slide{{Layout: "kpi", Title: "t", Stats: st}} },
        "too many columns": func(d *Deck) { d.Slides = []Slide{{Layout: "columns", Title: "t", Columns: make([]Column, 4)}} },
        "table missing": func(d *Deck) { d.Slides = []Slide{{Layout: "table", Title: "t"}} },
        "table header mismatch": func(d *Deck) { d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a", "b"}, Rows: [][]string{{"only"}}}} } },
        "table too many rows": func(d *Deck) { rows := make([][]string, 16); for i := range rows { rows[i] = []string{"a"} }; d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: rows}}} },
        "chart missing": func(d *Deck) { d.Slides = []Slide{{Layout: "chart", Title: "t"}} },
        "chart length mismatch": func(d *Deck) { d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1, 2}}}}}} },
        "chart non-finite": func(d *Deck) { d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{math.NaN()}}}}}} },
        "chart too many series": func(d *Deck) { ss := make([]Series, 5); for i := range ss { ss[i] = Series{Name: "s", Values: []float64{1}} }; d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: ss}}} },
        "notes too long": func(d *Deck) { d.Slides = []Slide{{Layout: "title", Notes: strings.Repeat("n", 1001)}} },
    }
    for name, mutate := range cases {
        t.Run(name, func(t *testing.T) {
            d := validDeck(); mutate(&d)
            if err := Validate(d); err == nil { t.Fatal("expected validation error") }
        })
    }
}
```
Include boundary-valid assertions too (e.g. 40 slides, bullet text exactly 300, table 8×15, chart 4×12) in a `TestValidateAcceptsLimits` test.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/slides/...`
Expected: FAIL (package/types/functions undefined).

- [ ] **Step 3: Implement `deck.go`** with the types above and `Validate` covering every rule and limit; count runes via `utf8.RuneCountInString`; use `math.IsNaN`/`math.IsInf`; slide errors include 1-based index.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/slides/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/slides/deck.go internal/manager/biz/slides/deck_test.go
git commit -m "feat: add slides deck model and validation"
```

---

### Task 2: Slides HTML renderer, layouts, chart SVG, escaping

**Files:**
- Create: `internal/manager/biz/slides/render.go`, `internal/manager/biz/slides/assets/deck.html.tmpl`, `internal/manager/biz/slides/assets/deck.css`, `internal/manager/biz/slides/assets/deck.js` (minimal placeholder `(() => {})();` until Task 3)
- Test: `internal/manager/biz/slides/render_test.go`

**Interfaces:**
- Consumes: `Deck`, `Slide`, `Validate`, `ThemeLight`, `ThemeDark` from Task 1.
- Produces:
  ```go
  func Render(d Deck) (html []byte, slideCount int, err error)
  ```
  Package-level `var assetFiles embed.FS` embedded via `//go:embed assets/*` (tests read assets through it). `Render` calls `Validate`, defaults empty theme to `light`, returns non-nil error and empty html on invalid input. Rendered HTML begins with `<!doctype html>` and contains `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'">`, `<html data-theme="light|dark">`, `<main class="deck-stage">`, one `<section class="slide" data-slide="N">` per slide with `data-active` on slide 1 only. Every slide includes heading/content markup by layout; `chart` renders inline SVG (`<svg ... role="img">`, bars) plus a visually hidden data table; `table` renders `<table><thead><th>…`; `notes` carried in an attribute/data container for the runtime. `title` layout uses slide title/subtitle or deck fallback. CSS defines 16:9 stage scaling, theme variables and semantic colors; system font stack only.

- [ ] **Step 1: Write failing tests** in `render_test.go`

```go
func TestRenderStructureAndDefaults(t *testing.T) {
    html, count, err := Render(validDeck())
    if err != nil || count != 1 { t.Fatalf("render = %d, %v", count, err) }
    s := string(html)
    for _, want := range []string{
        "<!doctype html>",
        `data-theme="light"`,
        `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'`,
        `class="deck-stage"`,
        `data-slide="1"`,
        `data-active`,
        `<title>Weekly Ops</title>`,
        `Weekly Ops`,
    } { if !strings.Contains(s, want) { t.Errorf("missing %q", want) } }
    if strings.Count(s, `data-slide="`) != 1 { t.Fatalf("slide count mismatch") }
}

func TestRenderEscapesAllContent(t *testing.T) {
    d := Deck{Title: `</title><script>alert(1)</script>`, Slides: []Slide{
        {Layout: "title", Subtitle: `<img src=x onerror=alert(1)>`},
        {Layout: "bullets", Title: `T<svg onload=alert(1)>`, Bullets: []Bullet{{Text: `<script>alert(2)</script>`}}},
        {Layout: "table", Title: "T", Table: &Table{Headers: []string{`<b>H</b>`}, Rows: [][]string{{`<iframe>`}}}},
        {Layout: "chart", Title: "C", Chart: &Chart{Labels: []string{`<script>alert(3)</script>`}, Series: []Series{{Name: "s", Values: []float64{1}}}}},
    }}
    html, _, err := Render(d); if err != nil { t.Fatal(err) }
    s := string(html)
    for _, bad := range []string{`alert(1)</script>`, `<img src=x onerror`, `<svg onload`, `<script>alert(2)</script>`, `<iframe>`, `<b>H</b>`} {
        if strings.Contains(s, bad) { t.Fatalf("unescaped %q", bad) }
    }
    for _, escaped := range []string{`&lt;script&gt;alert(2)&lt;/script&gt;`, `&lt;img src=x onerror=alert(1)&gt;`} {
        if !strings.Contains(s, escaped) { t.Errorf("missing escaped %q", escaped) }
    }
}

func TestRenderAllLayoutsAndChart(t *testing.T) {
    // deck from Task 1 all-layouts; assert:
    // - title fallback renders deck title/subtitle when omitted
    // - slides contain "CPU ok", "p95 41%", "Hosts", "32", "Compare", "db-1", "Mon"
    // - chart output contains `<svg` and `role="img"` and `<rect`
    // - rendered slide sections count == len(slides)
}

func TestRenderRejectsInvalidDeck(t *testing.T) {
    d := validDeck(); d.Slides = nil
    html, _, err := Render(d)
    if err == nil || len(html) != 0 { t.Fatalf("invalid deck rendered: %q, %v", html, err) }
}

func TestRenderThemeDark(t *testing.T) {
    d := validDeck(); d.Theme = ThemeDark
    html, _, err := Render(d); if err != nil { t.Fatal(err) }
    if !strings.Contains(string(html), `data-theme="dark"`) { t.Fatal("theme missing") }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/slides/...`
Expected: FAIL (Render/undefined assets).

- [ ] **Step 3: Implement `render.go` + template + base CSS**

Render precomputes slide view models (resolved titles/subtitles, pre-rendered escaped chart SVG, hidden chart data table rows). Use `html/template` escaping for all fields; pass embedded CSS/JS via `template.CSS`/`template.JS` typed values (only platform assets). Chart helper builds SVG with `html.EscapeString` for labels/series names; values validated finite. CSS: `.deck-stage` 16:9 responsive stage (CSS container units or equivalent), theme variables for `light`/`dark`, layout classes for all 7 layouts, system fonts, no external URLs.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/slides/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/slides/render.go internal/manager/biz/slides/render_test.go internal/manager/biz/slides/assets
git commit -m "feat: render structured slides to self-contained HTML"
```

---

### Task 3: Playback runtime JS, controls/overlays markup, print CSS

**Files:**
- Create: `internal/manager/biz/slides/assets/deck.js`
- Modify: `internal/manager/biz/slides/assets/deck.html.tmpl`, `internal/manager/biz/slides/assets/deck.css`
- Test: `internal/manager/biz/slides/render_test.go`

**Interfaces:**
- Consumes: Task 2 renderer and HTML hooks.
- Produces: rendered HTML includes `<div class="deck-controls" role="toolbar" ...>` with buttons carrying `data-deck-action="prev|next|overview|notes|fullscreen|print"`; slide counter `.deck-counter`; progress element; `<div class="deck-overview" data-deck-overview hidden>`; `<aside class="deck-notes" data-deck-notes hidden>`; inline `<script>` with embedded `deck.js`. `deck.js` (IIFE, strict, no dependencies/network) implements: keyboard nav (`ArrowLeft`/`ArrowRight`/`PageUp`/`PageDown`/`Space`/`Shift+Space`/`Home`/`End`), prev/next buttons, touch swipe, counter/progress update, hash `#N` initial slide, best-effort `history.replaceState` in try/catch, `F` calls `requestFullscreen()` on `document.documentElement`, `O` toggles overview and buttons with `data-deck-goto="N"` jump to slide N, `N` toggles notes (shows current slide's notes or localized "本页无备注 / No notes for this slide"), `Esc` closes overlays, print button and `Ctrl/Cmd+P` call `window.print()` (preventDefault), bilingual aria-labels/titles. Print CSS: `@media print` hides controls/overview/notes, shows every slide, `break-after: page`, `@page` 16:9, `print-color-adjust: exact`; respects `prefers-reduced-motion`.

- [ ] **Step 1: Write failing tests** in `render_test.go`

```go
func TestRenderIncludesPlaybackChromeAndRuntime(t *testing.T) {
    html, _, err := Render(validDeck()); if err != nil { t.Fatal(err) }
    s := string(html)
    for _, action := range []string{"prev", "next", "overview", "notes", "fullscreen", "print"} {
        if !strings.Contains(s, `data-deck-action="`+action+`"`) { t.Errorf("missing control %s", action) }
    }
    for _, want := range []string{"deck-overview", "deck-notes", "deck-counter", "<script>", "print-color-adjust: exact", "@page", "@media print"} {
        if !strings.Contains(s, want) { t.Errorf("missing %q", want) }
    }
    if regexp.MustCompile(`(?:src|href)="https?://`).MatchString(s) { t.Fatal("rendered deck loads external resources") }
}

func TestRuntimeAssetHooks(t *testing.T) {
    js, err := assetFiles.ReadFile("assets/deck.js"); if err != nil { t.Fatal(err) }
    s := string(js)
    for _, want := range []string{"ArrowRight", "ArrowLeft", "Home", "End", "KeyF", "KeyO", "KeyN", "requestFullscreen", "replaceState", "window.print", "data-deck-goto"} {
        if !strings.Contains(s, want) { t.Errorf("runtime missing %q", want) }
    }
}

func TestRenderDarkThemeKeepsPrintColors(t *testing.T) {
    d := validDeck(); d.Theme = ThemeDark
    html, _, err := Render(d); if err != nil { t.Fatal(err) }
    s := string(html)
    if !strings.Contains(s, `data-theme="dark"`) || !strings.Contains(s, "print-color-adjust: exact") {
        t.Fatal("dark theme must be preserved for print with exact color adjustment")
    }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/slides/...`
Expected: FAIL (missing controls/runtime/assertions).

- [ ] **Step 3: Implement template chrome, `deck.js`, and CSS**

Add control/overview/notes markup and `<script>` embedding to template; implement runtime JS; add print/control/overlay CSS with light/dark theme colors and reduced motion. No network calls or dynamic code evaluation.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/slides/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/slides/assets internal/manager/biz/slides/render_test.go
git commit -m "feat: add slides playback runtime and print styles"
```

---

### Task 4: Pages metadata kind/slide_count and slides storage

**Files:**
- Modify: `internal/manager/model/pages/model.go`, `internal/manager/data/pages/files.go`
- Test: `internal/manager/data/pages/files_test.go`

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces:
  - `pagesmodel.KindPage = "page"`, `pagesmodel.KindSlides = "slides"`; `Metadata` adds `Kind string \`json:"kind,omitempty"\`` and `SlideCount int \`json:"slide_count,omitempty"\``.
  - `FileStore.SavePage` writes `kind=page` (signature unchanged).
  - `FileStore.SaveSlides(ctx context.Context, title, html string, slideCount int) (id, url string, err error)` writes `pages/<id>/index.html` + `meta.json` with `kind=slides`, `slide_count`, title, source from ctx, URL `/api/pages/<id>`.
  - `FileStore.GetPage(ctx context.Context, id string) (pagesmodel.Metadata, error)` validates id, requires HTML to exist, reads `meta.json` (fallback title from `<title>`, empty kind for legacy sidecar-less data), derives ID/URL from path.

- [ ] **Step 1: Write failing tests** in `files_test.go`

```go
func TestFileStoreSlidesMetadataAndKinds(t *testing.T) {
    ctx := basetool.WithArtifactSource(context.Background(), basetool.ArtifactSourceChat)
    s := FileStore{Dir: t.TempDir()}
    pageID, _, err := s.SavePage(ctx, "Page", "<title>Page</title>")
    if err != nil { t.Fatal(err) }
    slideID, url, err := s.SaveSlides(ctx, " Deck ", "<title>Deck</title>", 3)
    if err != nil || url != "/api/pages/"+slideID { t.Fatalf("save slides = %q, %v", url, err) }
    meta, err := s.GetPage(ctx, slideID)
    if err != nil || meta.Kind != pagesmodel.KindSlides || meta.SlideCount != 3 || meta.Title != "Deck" || meta.Source != "chat" {
        t.Fatalf("slide meta = %+v, %v", meta, err)
    }
    pageMeta, err := s.GetPage(ctx, pageID)
    if err != nil || pageMeta.Kind != pagesmodel.KindPage { t.Fatalf("page meta = %+v, %v", pageMeta, err) }
    items, err := s.List(ctx)
    if err != nil || len(items) != 2 { t.Fatalf("list = %v, %v", items, err) }
    if _, err := s.GetPage(ctx, "../outside"); err == nil { t.Fatal("accepted invalid id") }
    if _, err := s.GetPage(ctx, "0123456789abcdef01234567"); err == nil { t.Fatal("accepted missing page") }
}
```
Update existing `TestFileStoreLayoutsAndMetadata` to assert `items[0].Kind == pagesmodel.KindPage` and that a hand-written legacy `meta.json` without kind yields empty Kind from `GetPage`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/data/pages/...`
Expected: FAIL (fields/methods undefined).

- [ ] **Step 3: Implement model fields and FileStore changes** (extract shared save helper; keep legacy flat `ReadPageHTML` support intact; `Delete` unchanged).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/data/pages/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/model/pages/model.go internal/manager/data/pages/files.go internal/manager/data/pages/files_test.go
git commit -m "feat: store slides metadata as page artifacts"
```

---

### Task 5: HTTP per-kind CSP and artifact metadata endpoint

**Files:**
- Modify: `internal/manager/server/pages/http.go`
- Test: `internal/manager/server/pages/http_test.go`

**Interfaces:**
- Consumes: Task 4 `GetPage`, `Metadata.Kind/SlideCount`, `SaveSlides`.
- Produces:
  - Handler `Store` adds `GetPage(ctx context.Context, id string) (pagesmodel.Metadata, error)`.
  - Constants:
    ```go
    const pageCSP = "sandbox allow-popups allow-downloads"
    const slidesCSP = "sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"
    ```
  - `GET /api/pages/{id}` and public `GET /api/p/{token}` serve HTML with `Content-Security-Policy` chosen by stored kind (page/empty → `pageCSP`; slides → `slidesCSP`), plus `X-Content-Type-Options: nosniff` and HTML content type.
  - New protected `GET /api/v1/pages/{id}` returns the metadata JSON (404 on missing/invalid); list/delete/share routes unchanged.

- [ ] **Step 1: Write failing test** in `http_test.go` (add alongside existing test, reuse router/auth helper style)

```go
func TestSlideRoutesUseSandboxedScriptPolicyAndMetadata(t *testing.T) {
    const slidesCSP = "sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'"
    // mount handler like TestPageRoutes...; save slides via pagesdata.FileStore.SaveSlides(t.Context(), "Deck", "<html>deck</html>", 4)
    // authed GET /api/pages/{id}: 200, body, CSP == slidesCSP, CSP contains allow-scripts, does not contain allow-same-origin
    // POST /api/v1/pages/{id}/share then GET public path unauthenticated: 200, CSP == slidesCSP
    // GET /api/v1/pages/{id} authed: 200 JSON kind=slides slide_count=4 title=Deck; unauthenticated 401; missing id 404
    // DELETE /api/v1/pages/{id} authed: 204; subsequent GET metadata 404 and share 404
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/server/pages/...`
Expected: FAIL (slides route returns page CSP; metadata route missing).

- [ ] **Step 3: Implement handler changes**; keep existing page CSP string/behavior unchanged so current test passes.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/server/pages/...`
Expected: PASS (including existing `TestPageRoutesAuthenticationSharingAndDeletion`).

- [ ] **Step 5: Commit**

```bash
git add internal/manager/server/pages/http.go internal/manager/server/pages/http_test.go
git commit -m "feat: serve slides with sandboxed script policy"
```

---

### Task 6: `create_slides` agent tool

**Files:**
- Create: `internal/manager/biz/aiops/tools/create_slides.go`, `internal/manager/biz/aiops/tools/create_slides_test.go`

**Interfaces:**
- Consumes: `slides.Deck`, `slides.Render` (Tasks 1–2); artifact source context via `basetool` (handled by store).
- Produces:
  ```go
  const ToolNameCreateSlides = "create_slides"
  type SlidesStore interface {
      SaveSlides(ctx context.Context, title, html string, slideCount int) (id string, url string, err error)
  }
  type CreateSlidesTool struct { ... }
  func NewCreateSlidesTool(s SlidesStore, log *slog.Logger) *CreateSlidesTool
  ```
- `Info`: Name `create_slides`, Chinese `WhenToUse` for "PPT / 幻灯片 / 演示 / 汇报材料" (plain report pages use `serve_page`), Description says it renders structured slides into a playable hosted presentation and returns the URL. `Class: "write"`, `Confirmation: basetool.ConfirmationNotRequired`. Parameters JSON schema mirrors `slides.Deck` exactly: required `["title","slides"]`, `additionalProperties:false` at every object, `theme` enum `["light","dark"]`, `layout` enum `["title","section","bullets","kpi","table","chart","columns"]`, nested fields/properties per Task 1 with limits in descriptions; `slides` array minItems 1 maxItems 40.
- `InvokableRun`: error if store nil; strict `json.Decoder` with `DisallowUnknownFields` and trailing-content check into `slides.Deck`; call `slides.Render`; call `store.SaveSlides(ctx, in.Title, string(html), count)`; return JSON `{"id": id, "url": "/pages/"+id, "slide_count": count, "note": ...}` where note (Chinese) tells the model to present a Markdown link `[播放演示文稿](/pages/<id>)`, not a bare path, and mentions the artifact is private and under 产物 → 演示. Log hosted id/url like `serve_page`.

- [ ] **Step 1: Write failing tests** in `create_slides_test.go`

```go
type fakeSlidesStore struct { title, html string; count int; called int }
func (f *fakeSlidesStore) SaveSlides(_ context.Context, title, html string, count int) (string, string, error) {
    f.called++; f.title, f.html, f.count = title, html, count
    return "0123456789abcdef01234567", "/api/pages/0123456789abcdef01234567", nil
}

func TestCreateSlidesToolSavesRenderedDeck(t *testing.T) {
    store := &fakeSlidesStore{}
    tool := NewCreateSlidesTool(store, nil)
    out, err := tool.InvokableRun(t.Context(), `{"title":"Ops Review","slides":[{"layout":"title"}]}`)
    if err != nil { t.Fatal(err) }
    var got map[string]any
    if err := json.Unmarshal([]byte(out), &got); err != nil { t.Fatal(err) }
    if got["url"] != "/pages/0123456789abcdef01234567" || got["slide_count"] != float64(1) { t.Fatalf("response = %v", got) }
    if store.called != 1 || store.title != "Ops Review" || store.count != 1 || !strings.Contains(store.html, "data-slide=\"1\"") { t.Fatalf("store = %+v", store) }
    if !strings.Contains(got["note"].(string), "Markdown") { t.Fatalf("note = %v", got["note"]) }
}

func TestCreateSlidesToolRejectsInvalidArguments(t *testing.T) {
    cases := []string{
        `{"title":"x","slides":[]}`,
        `{"title":"x","slides":[{"layout":"title"}],"extra":1}`,
        `{"title":"x","slides":[{"layout":"table"}]}`,
        `{"title":"x","slides":[{"layout":"title"}]} trailing`,
        `not json`,
    }
    for _, raw := range cases {
        store := &fakeSlidesStore{}
        if _, err := NewCreateSlidesTool(store, nil).InvokableRun(t.Context(), raw); err == nil { t.Fatalf("accepted %s", raw) }
        if store.called != 0 { t.Fatalf("saved invalid args %s", raw) }
    }
    if _, err := NewCreateSlidesTool(nil, nil).InvokableRun(t.Context(), `{"title":"x","slides":[{"layout":"title"}]}`); err == nil { t.Fatal("nil store accepted") }
}

func TestCreateSlidesToolInfo(t *testing.T) {
    info, err := NewCreateSlidesTool(&fakeSlidesStore{}, nil).Info(t.Context())
    if err != nil { t.Fatal(err) }
    if info.Name != ToolNameCreateSlides || info.Class != "write" || info.Confirmation != basetool.ConfirmationNotRequired { t.Fatalf("info = %+v", info) }
    schema := string(info.Parameters)
    for _, want := range []string{`"layout"`, `"title"`, `"slides"`, `"additionalProperties"`, `"bullets"`, `"stats"`, `"columns"`, `"table"`, `"chart"`} {
        if !strings.Contains(schema, want) { t.Errorf("schema missing %q", want) }
    }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/aiops/tools/ -run TestCreateSlides`
Expected: FAIL (undefined).

- [ ] **Step 3: Implement `create_slides.go`** with the schema and strict decode/render/save/response flow.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/aiops/tools/ -run TestCreateSlides`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/aiops/tools/create_slides.go internal/manager/biz/aiops/tools/create_slides_test.go
git commit -m "feat: add create_slides agent tool"
```

---

### Task 7: Wire `create_slides` into registry, bootstrap, tool tiers and runtimes

**Files:**
- Modify: `internal/manager/biz/aiops/tools/registry.go`, `internal/manager/biz/aiops/tools/toolbag.go`, `internal/manager/biz/aiops/runtime/v2/chatruntime/worker.go`, `internal/manager/biz/aiops/runtime/v3/chatruntime/worker.go`, `cmd/nexus-hilbert/bootstrap_extensions.go`
- Test: `internal/manager/biz/aiops/tools/registry_test.go`, `internal/manager/biz/aiops/tools/toolbag_test.go` (or new test in tools pkg), v2/v3 `worker_filter_test.go`

**Interfaces:**
- Consumes: `ToolNameCreateSlides`, `NewCreateSlidesTool`, `SlidesStore` from Task 6.
- Produces:
  - `Registry` field `slidesStore SlidesStore` + `func (r *Registry) SetSlidesStore(s SlidesStore)`; `BuildBaseTools` appends `NewCreateSlidesTool(r.slidesStore, r.log)` when non-nil.
  - `tierByName["create_slides"] = "core"` in `toolbag.go`.
  - `alwaysAvailableTools["create_slides"] = true` in both v2 and v3 `worker.go`.
  - `bootstrap_extensions.go`: inside the pages-dir success branch call `aiops.toolsReg.SetSlidesStore(pageStore)`; add `aiopstoolsdec.Wrap(aiopstools.NewCreateSlidesTool(pageStore, log), quickDeps)` to the runtime `AppendToolBag` list; update the info log text to mention `create_slides`.

- [ ] **Step 1: Write failing tests**

In `registry_test.go`:
```go
func TestBuildBaseTools_CreateSlidesOnlyWhenStoreWired(t *testing.T) {
    reg := NewRegistry(nil, nil, nil, nil, nil, nil, nil, slog.Default())
    if containsName(toolInfoNames(t, reg.BuildBaseTools().AllTools()), ToolNameCreateSlides) { t.Fatal("create_slides registered without store") }
    reg.SetSlidesStore(&fakeSlidesStore{})
    if !containsName(toolInfoNames(t, reg.BuildBaseTools().AllTools()), ToolNameCreateSlides) { t.Fatal("create_slides missing with store") }
}
```
In `toolbag_test.go` (or a new `toolbag_core_test.go`): `if !IsCoreToolName("create_slides") { t.Fatal("create_slides must be core") }`.
In each of v2/v3 `worker_filter_test.go`:
```go
func TestFilterToolsForAgentRole_ViewerKeepsCreateSlides(t *testing.T) {
    bag := []basetool.BaseTool{
        &originTool{name: "create_slides", class: "write"},
        &originTool{name: "host_restart_service", class: "write"},
    }
    view := filterToolsForAgentRole(bag, nil, true, true)
    if !toolbagHas(view, "create_slides") { t.Fatal("viewer lost create_slides") }
    if toolbagHas(view, "host_restart_service") { t.Fatal("viewer kept mutating tool") }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/aiops/tools/ ./internal/manager/biz/aiops/runtime/v2/chatruntime/ ./internal/manager/biz/aiops/runtime/v3/chatruntime/ -run 'TestBuildBaseTools_CreateSlides|TestCreateSlides|TestFilterToolsForAgentRole_ViewerKeepsCreateSlides'`
Expected: FAIL.

- [ ] **Step 3: Implement wiring edits** in registry, toolbag, both worker files, and bootstrap.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/aiops/tools/... ./internal/manager/biz/aiops/runtime/v2/chatruntime/... ./internal/manager/biz/aiops/runtime/v3/chatruntime/... ./cmd/nexus-hilbert/...`
Expected: PASS; `go build ./cmd/nexus-hilbert` succeeds.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/aiops/tools/registry.go internal/manager/biz/aiops/tools/toolbag.go internal/manager/biz/aiops/tools/registry_test.go internal/manager/biz/aiops/runtime/v2/chatruntime/worker.go internal/manager/biz/aiops/runtime/v3/chatruntime/worker.go internal/manager/biz/aiops/runtime/v2/chatruntime/worker_filter_test.go internal/manager/biz/aiops/runtime/v3/chatruntime/worker_filter_test.go cmd/nexus-hilbert/bootstrap_extensions.go
git commit -m "feat: wire create_slides into agent runtimes"
```
(Include any new toolbag test file in the add list.)

---

### Task 8: Flow catalog, workflow generation prompt and coercion test

**Files:**
- Modify: `internal/manager/service/flow/catalog.go`, `internal/manager/biz/flow/generate.go`
- Test: `internal/manager/service/flow/catalog_test.go`, `internal/manager/biz/flow/generate_test.go`, `internal/manager/biz/flow/coerce_test.go`

**Interfaces:**
- Consumes: `aiopstools.ToolNameCreateSlides` (Task 6).
- Produces: `flowToolLabelZhMap["create_slides"] = "生成演示文稿"`; `flowToolDescZhMap["create_slides"] = "根据结构化内容生成可播放的 HTML 演示文稿。"`; generation prompt adds a "## 演示文稿范式（用户要"生成 PPT / 幻灯片 / 演示"时）" section instructing an `llm` node to output a slides JSON array (layouts `title/section/bullets/kpi/table/chart/columns`) then a `tool` node `create_slides` with args `{"title":"...","slides":"{{nodes.<llm_id>.output.answer}}"}`.

- [ ] **Step 1: Write failing tests**

`catalog_test.go`:
```go
func TestCreateSlidesIsAvailableToWorkflowPalette(t *testing.T) {
    name := aiopstools.ToolNameCreateSlides
    if isWorkflowPaletteExcludedTool(name) || isFlowRuntimeUnsupportedTool(name) { t.Fatalf("%s excluded from workflow", name) }
    if flowToolLabelZh(name) != "生成演示文稿" { t.Fatalf("label = %q", flowToolLabelZh(name)) }
    if flowToolDescZh(name) == "" { t.Fatal("missing description") }
}
```
`generate_test.go`:
```go
func TestGenSystemPromptSlidesParadigm(t *testing.T) {
    prompt := genSystemPrompt(nil)
    for _, want := range []string{"演示文稿范式", "create_slides", "slides", "title/section/bullets/kpi/table/chart/columns", `"title"`, "{{nodes."} {
        if !strings.Contains(prompt, want) { t.Fatalf("prompt missing %q", want) }
    }
}
```
Write the prompt section using those exact tokens (the layout list as `title/section/bullets/kpi/table/chart/columns` and an args example containing `"slides":"{{nodes.<id>.output.answer}}"`).

`coerce_test.go`:
```go
func TestCoerceArgsToSchemaParsesSlidesJSONString(t *testing.T) {
    schema := json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"},"slides":{"type":"array"}}}`)
    got := CoerceArgsToSchema(`{"title":"Deck","slides":"[{\"layout\":\"title\"}]"}`, schema)
    var args struct { Slides []map[string]any `json:"slides"` }
    if err := json.Unmarshal([]byte(got), &args); err != nil || len(args.Slides) != 1 || args.Slides[0]["layout"] != "title" {
        t.Fatalf("coerced = %s, %v", got, err)
    }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/manager/biz/flow/ ./internal/manager/service/flow/ -run 'TestCreateSlides|TestGenSystemPromptSlidesParadigm|TestCoerceArgsToSchemaParsesSlidesJSONString'`
Expected: FAIL (missing labels/prompt).

- [ ] **Step 3: Implement catalog maps and prompt section** (keep existing report web paradigm and example intact).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -race ./internal/manager/biz/flow/... ./internal/manager/service/flow/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/service/flow/catalog.go internal/manager/service/flow/catalog_test.go internal/manager/biz/flow/generate.go internal/manager/biz/flow/generate_test.go internal/manager/biz/flow/coerce_test.go
git commit -m "feat: teach workflow generation to use create_slides"
```

---

### Task 9: Frontend presentation viewer, API metadata, and kind routing

**Files:**
- Modify: `web/src/api/pages.ts`, `web/src/pages/PageView.tsx`
- Create: `web/src/components/PresentationViewer.tsx`
- Test: `web/src/components/PresentationViewer.test.tsx`, `web/src/pages/PageView.slides.test.tsx`, `web/src/api/pages.test.ts`

**Interfaces:**
- Consumes: Task 5 `GET /api/v1/pages/{id}`; existing `fetchPageHTML`.
- Produces:
  - `HostedPage` adds `kind?: 'page' | 'slides' | ''` and `slide_count?: number`.
  - `getPage(id: string): Promise<HostedPage>` calls `request<HostedPage>('GET', `/pages/${encodeURIComponent(id)}`)`.
  - `PresentationViewer` component props `{ html: string; title: string; previewId?: string; downloading?: boolean; onDownload?: () => void; children?: ReactNode }`. Preview mode (`previewId` set) renders toolbar with `全屏放映` (opens `/pages/<previewId>/view` in new tab via `window.open(..., '_blank', 'noopener')`), `下载 HTML` (disabled while downloading; calls `onDownload`), and `children`; full-screen mode renders only the iframe. Iframe attrs: `sandbox="allow-scripts allow-modals allow-downloads"`, `allow="fullscreen"`, `allowFullScreen`, `srcDoc={html}`; preview class `aspect-video w-full rounded-md border border-border bg-black`, full-screen class `h-screen w-screen border-0 bg-black`.
  - `PageView` fetches `getPage(id)` + `fetchPageHTML(id)`; if `kind === 'slides'` renders `PresentationViewer` (no previewId) else existing `HostedPageViewer`; failures/loading keep existing UI.

- [ ] **Step 1: Write failing tests**

`PresentationViewer.test.tsx`:
```tsx
it('sandboxes scripts without same-origin and lets parent use the toolbar', () => {
  const open = vi.spyOn(window, 'open').mockImplementation(() => null);
  const onDownload = vi.fn();
  render(<PresentationViewer html="<html></html>" title="Deck" previewId="abc" onDownload={onDownload}><span>share</span></PresentationViewer>);
  const frame = screen.getByTitle('Deck');
  expect(frame).toHaveAttribute('sandbox', 'allow-scripts allow-modals allow-downloads');
  expect(frame.getAttribute('sandbox')).not.toContain('allow-same-origin');
  expect(frame.getAttribute('allow')).toContain('fullscreen');
  expect(frame).toHaveAttribute('allowfullscreen');
  fireEvent.click(screen.getByRole('button', { name: /全屏放映|Present full screen/ }));
  expect(open).toHaveBeenCalledWith('/pages/abc/view', '_blank', 'noopener');
  fireEvent.click(screen.getByRole('button', { name: /下载 HTML|Download HTML/ }));
  expect(onDownload).toHaveBeenCalled();
  expect(screen.getByText('share')).toBeInTheDocument();
});
```
Also test full-screen variant (no previewId) has no toolbar buttons.

`PageView.slides.test.tsx`: `vi.mock('@/api/pages', ...)`; render with `MemoryRouter initialEntries={['/pages/slide1/view']}` and `Routes` route `/pages/:id/view`; mock `getPage` slides meta + `fetchPageHTML` html → expect iframe sandbox contains `allow-scripts` and not `allow-same-origin`; mock page meta → expect iframe sandbox does NOT contain `allow-scripts`.

`pages.test.ts`: MSW handler `GET /api/v1/pages/abc` returns `{id:'abc',title:'Deck',kind:'slides',slide_count:3}`; `getPage('abc')` resolves with kind slides.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd web && npm test -- src/components/PresentationViewer.test.tsx src/pages/PageView.slides.test.tsx src/api/pages.test.ts`
Expected: FAIL.

- [ ] **Step 3: Implement** API changes, `PresentationViewer.tsx`, and `PageView.tsx` kind routing; use `tr('中文','English')` for toolbar labels; use `Play`/`Download` lucide icons; follow existing button styles (`Button variant="subtle" size="sm"`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd web && npm test -- src/components/PresentationViewer.test.tsx src/pages/PageView.slides.test.tsx src/api/pages.test.ts`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/api/pages.ts web/src/api/pages.test.ts web/src/components/PresentationViewer.tsx web/src/components/PresentationViewer.test.tsx web/src/pages/PageView.tsx web/src/pages/PageView.slides.test.tsx
git commit -m "feat: add presentation viewer and artifact kind routing"
```

---

### Task 10: Artifacts page 演示 tab and actions

**Files:**
- Modify: `web/src/pages/Pages.tsx`
- Create: `web/src/lib/artifactDownload.ts`, `web/src/lib/artifactDownload.test.ts`
- Test: `web/src/pages/Pages.slides.test.tsx`

**Interfaces:**
- Consumes: `PresentationViewer`, `getPage` (Task 9); existing `listPages`, `fetchPageHTML`, `sharePage`, `deletePage`; Task 5 metadata.
- Produces:
  - `web/src/lib/artifactDownload.ts`:
    ```ts
    export function artifactDownloadFilename(title: string, id: string): string // sanitize [\\/:*?"<>|] + control chars to _, trim dots, max 80 chars, fallback id, append .html
    export function downloadHTML(filename: string, html: string): void // Blob type text/html;charset=utf-8, object URL, anchor download click, revoke
    ```
  - `Pages.tsx`: tab union `'pages' | 'slides' | 'reports' | 'packets'`; `?tab=slides`; `页面` list filters `kind !== 'slides'`, `演示` filters `kind === 'slides'`, tab order 页面 / 演示 / 报告 / 数据包; subtitle for 演示; cards show 16:9 thumbnail (iframe `sandbox=""` scripts-disabled showing slide 1), title, `slide_count` 页, source badge, time; actions `放映` (new tab `/pages/:id/view`), `分享` (existing 30-day link, copy), `下载 HTML` (fetch HTML → `downloadHTML(artifactDownloadFilename(title, id), html)`; error goes to page error banner), `删除` (canWrite only). Search/empty states: first-time empty `EmptyStateCard` (no create button) with hint about `create_slides`; no-match `EmptyStateCard` with 清除筛选. Preview modal for slides uses `PresentationViewer` with previewId + share child + `onDownload`; page branch unchanged. Deep link `/pages/:id` for slides switches to 演示 tab and opens preview; closing returns to `/pages?tab=slides` for slides (or `/pages` for pages). `useAssistantPage` reports slides tab state `{tab, slide_count: slides.length, selected_id, loading}`. `PageThumb` accepts a slide variant with 16:9 ratio (`1100×619`) for slides.

- [ ] **Step 1: Write failing tests**

`artifactDownload.test.ts`:
```ts
it('sanitizes filenames and falls back to id', () => {
  expect(artifactDownloadFilename('季度/运维:报告', 'abc')).toBe('季度_运维_报告.html');
  expect(artifactDownloadFilename('   ', 'abc')).toBe('abc.html');
  expect(artifactDownloadFilename('.hidden.', 'abc')).toBe('hidden.html');
});
```
`Pages.slides.test.tsx` (MSW like `DailyTools.test.tsx`; stub `ResizeObserver`; set locale zh-CN):
- handlers: `GET /api/v1/pages` returns page `{id:'aaaaaaaaaaaaaaaaaaaaaaaa',title:'巡检页面',kind:'page',...}` and slide `{id:'bbbbbbbbbbbbbbbbbbbbbbbb',title:'周报演示',kind:'slides',slide_count:6,...}`; `GET /api/pages/:id` returns minimal HTML; `/api/v1/pages/:id` returns matching meta.
- default `/pages`: shows 巡检页面, not 周报演示; clicking tab 演示 shows 周报演示 with `6 页`, not 巡检页面.
- `/pages?tab=slides` with no slides: `EmptyStateCard` shows `还没有生成的演示文稿` and no create button; with slides and search `zzz`: shows `无匹配的演示文稿` + `清除筛选`, clicking restores the slide card.
- deep link `/pages/bbbbbbbbbbbbbbbbbbbbbbbb`: opens dialog titled 周报演示 with iframe sandbox `allow-scripts` and no `allow-same-origin`; 演示 tab active.
- viewer role (`nexus-hilbert.auth` state role viewer): no delete button on slide cards.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd web && npm test -- src/lib/artifactDownload.test.ts src/pages/Pages.slides.test.tsx`
Expected: FAIL.

- [ ] **Step 3: Implement** download util and Pages changes, reusing existing card/button/tab patterns; keep page tab behavior and `HostedPageViewer` untouched.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd web && npm test -- src/lib/artifactDownload.test.ts src/pages/Pages.slides.test.tsx src/components/HostedPageViewer.test.tsx src/pages/Pages.packet-viewer.test.tsx`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/pages/Pages.tsx web/src/pages/Pages.slides.test.tsx web/src/lib/artifactDownload.ts web/src/lib/artifactDownload.test.ts
git commit -m "feat: add slides tab to artifacts page"
```

---

### Task 11: Command palette entry for presentations

**Files:**
- Modify: `web/src/lib/routes.ts`
- Test: create `web/src/lib/routes.test.ts`

**Interfaces:**
- Consumes: existing `ROUTE_DEFS` structure.
- Produces: route def `{ path: '/pages?tab=slides', zh: '演示文稿', en: 'Presentations', keywords: ['slides', 'ppt', 'presentation', '演示文稿', '幻灯片', 'yanshi'], group: '日常' }`.

- [ ] **Step 1: Write failing test** `web/src/lib/routes.test.ts`

```ts
import { describe, expect, it } from 'vitest';
import { APP_ROUTES } from './routes';

describe('APP_ROUTES', () => {
  it('exposes the presentations entry under Daily', () => {
    const route = APP_ROUTES.find((r) => r.path === '/pages?tab=slides');
    expect(route).toBeDefined();
    expect(route?.group).toBe('日常');
    expect(route?.keywords).toContain('ppt');
  });
});
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd web && npm test -- src/lib/routes.test.ts`
Expected: FAIL.

- [ ] **Step 3: Add the route def** near the 日常/artifact entries in `ROUTE_DEFS`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd web && npm test -- src/lib/routes.test.ts`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add web/src/lib/routes.ts web/src/lib/routes.test.ts
git commit -m "feat: add presentations to command palette"
```

---

### Task 12: Playwright E2E spec, checked fixture and visual checks

**Files:**
- Create: `internal/manager/biz/slides/e2e_fixture_test.go`, `web/e2e/fixtures/slides-deck.html`, `web/e2e/html-slides.spec.ts`

**Interfaces:**
- Consumes: `slides.Render` (Task 3), all frontend tasks.
- Produces: a checked-in fixture rendered by the real Go renderer and verified by `TestE2EFixture` (`go test ./internal/manager/biz/slides -run TestE2EFixture -update` writes it; without `-update` compares exact bytes). Sample deck: 3 slides — title (`季度运维回顾`/`Q4 OPS REVIEW`), bullets with notes (`SLIDE-TWO-NOTES`), chart/table with ASCII markers; must trigger real controls/runtime.

- [ ] **Step 1: Write Go fixture test** in `e2e_fixture_test.go`

```go
var updateFixture = flag.Bool("update", false, "rewrite web/e2e/fixtures/slides-deck.html")

func TestE2EFixture(t *testing.T) {
    const path = "../../../../web/e2e/fixtures/slides-deck.html"
    html, _, err := Render(sampleE2EDeck())
    if err != nil { t.Fatal(err) }
    if *updateFixture { if err := os.WriteFile(path, html, 0o644); err != nil { t.Fatal(err) }; return }
    want, err := os.ReadFile(path); if err != nil { t.Fatalf("missing fixture; run go test ./internal/manager/biz/slides -run TestE2EFixture -update: %v", err) }
    if string(want) != string(html) { t.Fatal("fixture drift; run go test ./internal/manager/biz/slides -run TestE2EFixture -update") }
}
```
Run `go test ./internal/manager/biz/slides -run TestE2EFixture -update` to create the fixture, then run without `-update` (PASS).

- [ ] **Step 2: Write `web/e2e/html-slides.spec.ts`** modeled on `hosted-page-print.spec.ts` (`test.use({ storageState: { cookies: [], origins: [] } })`, init localStorage locale/auth, mock `/api/` routes; page route returns fixture from `readFileSync` for `/api/pages/<slideId>`, metadata for `/api/v1/pages/<slideId>` and list for `/api/v1/pages` containing one slides artifact and one page artifact). Tests:

```ts
// 1. tabs + preview sandbox + playback
// goto /pages?tab=slides: slide title visible, page title absent, "3 页" visible;
// click preview: dialog iframe has sandbox allow-scripts/modals/downloads without allow-same-origin and allowfullscreen;
// frame shows slide 1; press ArrowRight -> slide 2 visible; press End -> slide 3; press Home -> slide 1;
// press O -> overview visible, click data-deck-goto=2 -> slide 2 visible; press N -> notes shows SLIDE-TWO-NOTES.

// 2. public share is playable and isolated
// route /api/p/share-token with CSP header "sandbox allow-scripts allow-modals allow-downloads; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'";
// goto /api/p/share-token#2: slide 2 visible; ArrowLeft -> slide 1;
// page.evaluate(() => { try { localStorage.getItem('x'); return 'readable' } catch { return 'blocked' } }) === 'blocked';
// page.evaluate(() => fetch('/api/v1/pages').then(() => 'ok', () => 'blocked')) === 'blocked';

// 3. print output
// goto /api/p/share-token; add beforeprint listener on documentElement (data-printed) via evaluate; click [data-deck-action=print]; expect html[data-printed];
// const pdf = await page.pdf({ path: testInfo.outputPath('slides.pdf') }); expect page count regex (/\/Type\s*\/Page\b/g, 3) === 3;
// repeat a print check with the fixture served with data-theme="dark" (dark deck keeps print page count 3 and theme attribute unchanged)

// 4. download
// goto /pages?tab=slides; const [download] = await Promise.all([page.waitForEvent('download'), click 下载 HTML]);
// expect(download.suggestedFilename()).toBe('季度运维回顾.html'); read file content: starts with <!doctype html> and contains Content-Security-Policy.

// 5. responsive + screenshots
// for width of [390, 768, 1280, 1920]: setViewportSize; open tab and preview; expect documentElement scrollWidth <= clientWidth and dialog scrollWidth <= clientWidth; toolbar buttons in viewport;
// emulate colorScheme light/dark and locale zh/en, save screenshots via testInfo.outputPath(...) for visual inspection.
```
(Adjust specific frame locators/visibility assertions to the real template; keep the assertions above.)

- [ ] **Step 3: Run Go fixture test and E2E**

Run: `go test ./internal/manager/biz/slides/...` (PASS). Start any local server for the built SPA, e.g. `cd web && npm run build && npx vite preview --port 4173` in background, then `cd web && E2E_BASE_URL=http://127.0.0.1:4173 npx playwright test e2e/html-slides.spec.ts --project=chromium --no-deps`.
Expected: PASS (if Chrome channel unavailable, pass `E2E_BROWSER_CHANNEL=chrome` or adapt to the locally installed Playwright browser; record the env limitation honestly if it cannot run).

- [ ] **Step 4: Run existing print regression**

Run: `cd web && E2E_BASE_URL=http://127.0.0.1:4173 npx playwright test e2e/hosted-page-print.spec.ts --project=chromium --no-deps`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/manager/biz/slides/e2e_fixture_test.go web/e2e/fixtures/slides-deck.html web/e2e/html-slides.spec.ts
git commit -m "test: add slides presentation browser coverage"
```

---

### Task 13: Full verification and delivery checks

**Files:**
- Modify: only files needing fixes from verification.

**Interfaces:**
- Consumes: all prior tasks.
- Produces: verified branch with honest verification record.

- [ ] **Step 1: Run Go checks**

Run:
```bash
go test -race ./internal/manager/biz/slides/... ./internal/manager/biz/aiops/tools/... ./internal/manager/data/pages/... ./internal/manager/server/pages/... ./internal/manager/biz/aiops/runtime/v2/chatruntime/... ./internal/manager/biz/aiops/runtime/v3/chatruntime/... ./internal/manager/biz/flow/... ./internal/manager/service/flow/...
go test ./...
make arch-lint
```
Expected: PASS; if `arch-lint` tool is missing, report it separately (do not count as pass).

- [ ] **Step 2: Run frontend checks**

Run:
```bash
cd web
npm test -- src/api/pages.test.ts src/components/PresentationViewer.test.tsx src/pages/PageView.slides.test.tsx src/pages/Pages.slides.test.tsx src/lib/artifactDownload.test.ts src/lib/routes.test.ts src/components/HostedPageViewer.test.tsx src/pages/Pages.packet-viewer.test.tsx
npm run build
npm run lint
```
Expected: PASS; report any baseline lint issues separately.

- [ ] **Step 3: Run browser verification and capture screenshots**

Run Task 12 Playwright specs, then inspect screenshots for light/dark, zh/en at 390/768/1280/1920 px for the 演示 tab and preview modal; verify no horizontal overflow, all controls reachable, contrast readable, and print/playback behaviors. If a screenshot cannot be produced, state exactly what was not visually verified.

- [ ] **Step 4: Final diff checks**

Run: `git diff --check` and `git status --short`; ensure no generated/scratch files are staged and no secret/unrelated changes exist. Update the spec/plan only if implementation deviated; if deviating, record why in PR.

- [ ] **Step 5: Commit any fixes**

```bash
git add <changed verification-fix files>
git commit -m "fix: address slides presentation verification findings"
```
(Only if there are changes; otherwise no commit.)
