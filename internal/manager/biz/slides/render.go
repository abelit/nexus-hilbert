package slides

import (
	"bytes"
	"embed"
	"fmt"
	stdhtml "html"
	"html/template"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// assetFiles holds the trusted platform template and runtime assets.
//
//go:embed assets/*
var assetFiles embed.FS

var (
	assetsOnce   sync.Once
	deckTemplate *template.Template
	deckCSS      string
	deckJS       string
	assetsErr    error
)

// loadAssets parses and caches the embedded template, CSS and JS.
func loadAssets() (*template.Template, string, string, error) {
	assetsOnce.Do(func() {
		css, err := assetFiles.ReadFile("assets/deck.css")
		if err != nil {
			assetsErr = fmt.Errorf("read slides css: %w", err)
			return
		}
		js, err := assetFiles.ReadFile("assets/deck.js")
		if err != nil {
			assetsErr = fmt.Errorf("read slides js: %w", err)
			return
		}
		tmplBytes, err := assetFiles.ReadFile("assets/deck.html.tmpl")
		if err != nil {
			assetsErr = fmt.Errorf("read slides template: %w", err)
			return
		}
		tmpl, err := template.New("deck").Parse(string(tmplBytes))
		if err != nil {
			assetsErr = fmt.Errorf("parse slides template: %w", err)
			return
		}
		deckTemplate = tmpl
		deckCSS = string(css)
		deckJS = string(js)
	})
	return deckTemplate, deckCSS, deckJS, assetsErr
}

// Render validates a deck and renders it to a self-contained HTML document.
// The returned slide count always equals len(d.Slides). Invalid decks return
// an error and no HTML.
func Render(d Deck) (html []byte, slideCount int, err error) {
	if err = Validate(d); err != nil {
		return nil, 0, err
	}
	themeMode := d.Theme
	if themeMode == "" {
		themeMode = ThemeSystem
	}
	initialTheme := ThemeLight
	if themeMode == ThemeDark {
		initialTheme = ThemeDark
	}
	tmpl, css, js, err := loadAssets()
	if err != nil {
		return nil, 0, err
	}

	view := deckView{
		Title:        d.Title,
		Kicker:       d.Kicker,
		Footer:       d.Footer,
		ThemeMode:    themeMode,
		InitialTheme: initialTheme,
		CSS:          template.CSS(css),
		JS:           template.JS(js),
		SlideCount:   len(d.Slides),
		Slides:       make([]slideView, 0, len(d.Slides)),
	}
	sectionOrdinal := 0
	for i, s := range d.Slides {
		sv := buildSlideView(i, s, d)
		if s.Layout == layoutSection {
			sectionOrdinal++
			sv.SectionIndex = fmt.Sprintf("%02d", sectionOrdinal)
		}
		view.Slides = append(view.Slides, sv)
	}

	var buf bytes.Buffer
	if err = tmpl.Execute(&buf, view); err != nil {
		return nil, 0, fmt.Errorf("execute slides template: %w", err)
	}
	return buf.Bytes(), len(d.Slides), nil
}

type deckView struct {
	Title        string
	Kicker       string
	Footer       string
	ThemeMode    string
	InitialTheme string
	CSS          template.CSS
	JS           template.JS
	SlideCount   int
	Slides       []slideView
}

type slideView struct {
	Index        int
	Layout       string
	Title        string
	Subtitle     string
	Kicker       string
	Lead         string
	Tags         []string
	Stat         string
	StatLabel    string
	SectionIndex string
	Statement    template.HTML
	Active       bool
	Notes        string
	Dense        bool
	Bullets      []Bullet
	Stats        []statView
	Columns      []Column
	Table        *tableView
	Chart        *chartView
	Compare      *Compare
	Steps        []stepView
}

type statView struct {
	Label     string
	Value     string
	Hint      string
	ToneClass string
	TrendDown bool
	ShowArrow bool
	Spark     template.HTML
}

type stepView struct {
	Index  string
	Title  string
	Detail string
	Meta   string
}

type tableView struct {
	Headers []string
	Rows    [][]tableCellView
	Caption string
	Dense   bool
}

type tableCellView struct {
	Text     string
	IsStatus bool
	Tone     string
}

type chartView struct {
	// SVG is platform-generated markup whose interpolated user strings are
	// all escaped with html.EscapeString by renderChartSVG.
	SVG     template.HTML
	Caption string
	Unit    string
	Insight string
	Legend  []legendView
	Headers []string
	Rows    []chartRowView
}

type legendView struct {
	Index int
	Name  string
}

type chartRowView struct {
	Label  string
	Values []string
}

var highlightNumberRE = regexp.MustCompile(`\d+(?:[.,]\d+)*(?:\s?(?:%|pt|min))?`)

// highlightNumbers wraps numeric tokens in the statement headline with a span
// for emphasis. Every text segment is escaped before interpolation, so the
// returned markup contains only platform-generated spans and escaped user text.
func highlightNumbers(text string) template.HTML {
	var b strings.Builder
	last := 0
	for _, loc := range highlightNumberRE.FindAllStringIndex(text, -1) {
		b.WriteString(stdhtml.EscapeString(text[last:loc[0]]))
		b.WriteString(`<span class="num">`)
		b.WriteString(stdhtml.EscapeString(text[loc[0]:loc[1]]))
		b.WriteString(`</span>`)
		last = loc[1]
	}
	b.WriteString(stdhtml.EscapeString(text[last:]))
	return template.HTML(b.String())
}

func statusTone(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "稳定", "正常", "健康", "通过", "低风险", "ok", "good", "healthy", "stable", "pass":
		return "good"
	case "关注", "警告", "注意", "观察", "watch", "warn", "warning", "medium":
		return "warn"
	case "风险", "异常", "失败", "故障", "严重", "高危", "risk", "critical", "high", "error", "fail":
		return "bad"
	default:
		return "neutral"
	}
}

func sparkSVG(values []float64) template.HTML {
	if len(values) < 2 {
		return ""
	}
	const w, h = 92.0, 26.0
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := maxV - minV
	if span == 0 {
		span = 1
	}
	var b strings.Builder
	b.WriteString(`<svg viewBox="0 0 92 26" aria-hidden="true" focusable="false"><path d="`)
	for i, v := range values {
		x := 2 + float64(i)*(w-4)/float64(len(values)-1)
		y := h - 3 - (v-minV)/span*(h-8)
		if i == 0 {
			b.WriteString("M")
		} else {
			b.WriteString("L")
		}
		b.WriteString(coord(x))
		b.WriteString(",")
		b.WriteString(coord(y))
	}
	b.WriteString(`" fill="none" stroke="var(--accent-2)" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"></path>`)
	lastX := 2 + (w - 4)
	lastY := h - 3 - (values[len(values)-1]-minV)/span*(h-8)
	b.WriteString(`<circle cx="`)
	b.WriteString(coord(lastX))
	b.WriteString(`" cy="`)
	b.WriteString(coord(lastY))
	b.WriteString(`" r="2.6" fill="var(--accent-2)"></circle></svg>`)
	return template.HTML(b.String())
}

func buildSlideView(slideIdx int, s Slide, d Deck) slideView {
	vs := slideView{
		Index:     slideIdx + 1,
		Layout:    s.Layout,
		Title:     s.Title,
		Subtitle:  s.Subtitle,
		Kicker:    s.Kicker,
		Lead:      s.Lead,
		Tags:      s.Tags,
		Stat:      s.Stat,
		StatLabel: s.StatLabel,
		Active:    slideIdx == 0,
		Notes:     s.Notes,
		Dense:     slideIsDense(s),
		Bullets:   s.Bullets,
		Columns:   s.Columns,
		Compare:   s.Compare,
	}
	if s.Layout == layoutTitle {
		if strings.TrimSpace(vs.Title) == "" {
			vs.Title = d.Title
		}
		if strings.TrimSpace(vs.Subtitle) == "" {
			vs.Subtitle = d.Subtitle
		}
		if strings.TrimSpace(vs.Kicker) == "" {
			vs.Kicker = d.Kicker
		}
	}
	if s.Layout == layoutStatement {
		vs.Statement = highlightNumbers(vs.Title)
	}
	vs.Stats = make([]statView, 0, len(s.Stats))
	for _, st := range s.Stats {
		tone := st.Tone
		if tone == "" {
			tone = "neutral"
		}
		showArrow := st.Hint != "" && (tone == "good" || tone == "warn" || tone == "bad")
		vs.Stats = append(vs.Stats, statView{
			Label:     st.Label,
			Value:     st.Value,
			Hint:      st.Hint,
			ToneClass: "tone-" + tone,
			TrendDown: strings.ContainsAny(st.Hint, "-−↓"),
			ShowArrow: showArrow,
			Spark:     sparkSVG(st.Spark),
		})
	}
	vs.Steps = make([]stepView, 0, len(s.Steps))
	for i, st := range s.Steps {
		vs.Steps = append(vs.Steps, stepView{
			Index:  fmt.Sprintf("%02d", i+1),
			Title:  st.Title,
			Detail: st.Detail,
			Meta:   st.Meta,
		})
	}
	if s.Layout == layoutTable && s.Table != nil {
		tv := &tableView{
			Headers: s.Table.Headers,
			Caption: s.Table.Caption,
			Dense:   tableIsDense(s.Table),
			Rows:    make([][]tableCellView, len(s.Table.Rows)),
		}
		for ri, row := range s.Table.Rows {
			cells := make([]tableCellView, len(row))
			for ci, cell := range row {
				cv := tableCellView{Text: cell}
				if s.Table.StatusColumn > 0 && ci == s.Table.StatusColumn-1 {
					cv.IsStatus = true
					cv.Tone = statusTone(cell)
				}
				cells[ci] = cv
			}
			tv.Rows[ri] = cells
		}
		vs.Table = tv
	}
	if s.Layout == layoutChart && s.Chart != nil {
		vs.Chart = buildChartView(s.Chart, vs.Title, vs.Index, s.Lead)
	}
	return vs
}

// slideIsDense marks slides whose accepted content is dense enough to benefit
// from compact typography before the runtime auto-fit pass runs. The marker is
// only a hint: deck.js measures every slide and scales the layout to fit.
func slideIsDense(s Slide) bool {
	switch s.Layout {
	case layoutBullets:
		total := 0
		for _, b := range s.Bullets {
			total += utf8.RuneCountInString(b.Text) + utf8.RuneCountInString(b.Detail)
		}
		return len(s.Bullets) >= 6 || total > 700
	case layoutColumns:
		total, count := 0, 0
		for _, c := range s.Columns {
			total += utf8.RuneCountInString(c.Heading)
			for _, b := range c.Bullets {
				total += utf8.RuneCountInString(b)
				count++
			}
		}
		return count >= 13 || total > 900
	case layoutKPI:
		total := 0
		for _, st := range s.Stats {
			total += utf8.RuneCountInString(st.Label) + utf8.RuneCountInString(st.Value) + utf8.RuneCountInString(st.Hint)
		}
		return len(s.Stats) >= 5 || total > 400
	case layoutTable:
		return tableIsDense(s.Table)
	case layoutStatement:
		total := utf8.RuneCountInString(s.Title) + utf8.RuneCountInString(s.Lead)
		for _, tag := range s.Tags {
			total += utf8.RuneCountInString(tag)
		}
		return total > 260 || len(s.Tags) > 3
	case layoutCompare:
		total := 0
		if s.Compare != nil {
			total += utf8.RuneCountInString(s.Compare.LeftTitle) + utf8.RuneCountInString(s.Compare.RightTitle)
			for _, row := range s.Compare.Rows {
				total += utf8.RuneCountInString(row.Label) + utf8.RuneCountInString(row.Before) + utf8.RuneCountInString(row.After) + utf8.RuneCountInString(row.Delta)
			}
			if len(s.Compare.Rows) >= 5 {
				return true
			}
		}
		return total > 320
	case layoutSteps:
		total := 0
		for _, st := range s.Steps {
			total += utf8.RuneCountInString(st.Title) + utf8.RuneCountInString(st.Detail) + utf8.RuneCountInString(st.Meta)
		}
		return len(s.Steps) >= 4 || total > 360
	case layoutTitle, layoutClosing:
		return utf8.RuneCountInString(s.Title)+utf8.RuneCountInString(s.Subtitle) > 240
	default:
		return false
	}
}

func tableIsDense(t *Table) bool {
	if t == nil {
		return false
	}
	if len(t.Rows) > 8 || len(t.Headers) > 5 {
		return true
	}
	total := utf8.RuneCountInString(t.Caption)
	for _, h := range t.Headers {
		total += utf8.RuneCountInString(h)
	}
	for _, row := range t.Rows {
		for _, cell := range row {
			total += utf8.RuneCountInString(cell)
		}
	}
	return total > 1200
}

func buildChartView(ch *Chart, slideTitle string, slideIdx int, insight string) *chartView {
	headers := make([]string, len(ch.Series))
	legend := make([]legendView, len(ch.Series))
	for i, series := range ch.Series {
		headers[i] = series.Name
		legend[i] = legendView{Index: i + 1, Name: series.Name}
	}
	rows := make([]chartRowView, len(ch.Labels))
	for i, label := range ch.Labels {
		row := chartRowView{Label: label, Values: make([]string, len(ch.Series))}
		for j, series := range ch.Series {
			row.Values[j] = strconv.FormatFloat(series.Values[i], 'f', -1, 64)
		}
		rows[i] = row
	}
	return &chartView{
		SVG:     template.HTML(renderChartSVG(ch, slideTitle, slideIdx)),
		Caption: ch.Caption,
		Unit:    ch.Unit,
		Insight: insight,
		Legend:  legend,
		Headers: headers,
		Rows:    rows,
	}
}

const (
	chartWidth     = 960.0
	chartHeight    = 420.0
	chartPadLeft   = 64.0
	chartPadRight  = 20.0
	chartPadTop    = 18.0
	chartPadBottom = 40.0
)

// renderChartSVG builds the inline bar chart SVG. All user-provided strings
// (labels, series names, title) are escaped with html.EscapeString, and all
// numbers come from validated finite values. Colors come from theme CSS tokens.
func renderChartSVG(ch *Chart, slideTitle string, slideIdx int) string {
	title := strings.TrimSpace(slideTitle)
	if title == "" {
		title = "Chart"
	}
	titleID := "chart-title-" + strconv.Itoa(slideIdx)
	if len(ch.Labels) == 0 || len(ch.Series) == 0 {
		return `<svg class="chart-svg" viewBox="0 0 960 420" role="img" aria-labelledby="` +
			titleID + `"><title id="` + titleID + `">` + stdhtml.EscapeString(title) + `</title></svg>`
	}
	plotW := chartWidth - chartPadLeft - chartPadRight
	plotTop := chartPadTop
	plotBottom := chartHeight - chartPadBottom
	minV, maxV := 0.0, 0.0
	for _, series := range ch.Series {
		for _, v := range series.Values {
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
	}
	ticks := niceTicks(minV, maxV, 4)
	scaleMin, scaleMax := ticks[0], ticks[len(ticks)-1]
	if scaleMax <= scaleMin {
		scaleMax = scaleMin + 1
	}
	maxAbsTick := 0.0
	for _, t := range ticks {
		if a := math.Abs(t); a > maxAbsTick {
			maxAbsTick = a
		}
	}
	axisFormat := axisFormatFor(maxAbsTick)
	unit := strings.TrimSpace(ch.Unit)
	axisUnit := ""
	if unit != "" && utf8.RuneCountInString(unit) <= 4 {
		axisUnit = unit
	}
	scaleSpan := scaleMax - scaleMin
	yFor := func(v float64) float64 {
		var frac float64
		if math.IsInf(scaleSpan, 0) {
			frac = (v/2 - scaleMin/2) / (scaleMax/2 - scaleMin/2)
		} else if scaleSpan > 0 {
			frac = (v - scaleMin) / scaleSpan
		}
		return plotBottom - frac*(plotBottom-plotTop)
	}
	zeroY := yFor(0)

	var b strings.Builder
	b.WriteString(`<svg class="chart-svg" viewBox="0 0 960 420" role="img" aria-labelledby="`)
	b.WriteString(titleID)
	b.WriteString(`">`)
	b.WriteString(`<title id="`)
	b.WriteString(titleID)
	b.WriteString(`">`)
	b.WriteString(stdhtml.EscapeString(title))
	b.WriteString(`</title>`)

	b.WriteString(`<g class="chart-grid">`)
	for _, t := range ticks {
		y := yFor(t)
		class := "chart-grid-line"
		if formatAxisValue(t, axisFormat) == "0" {
			class = "chart-axis-line"
		}
		fmt.Fprintf(&b, `<line class="%s" x1="%s" y1="%s" x2="%s" y2="%s"></line>`,
			class, coord(chartPadLeft), coord(y), coord(chartWidth-chartPadRight), coord(y))
	}
	b.WriteString(`</g><g class="chart-y-labels">`)
	for _, t := range ticks {
		label := fitText(formatAxisValue(t, axisFormat)+axisUnit, chartPadLeft-14, 15)
		fmt.Fprintf(&b, `<text class="chart-tick-text" x="%s" y="%s" text-anchor="end" font-size="15">%s</text>`,
			coord(chartPadLeft-12), coord(yFor(t)+5), stdhtml.EscapeString(label))
	}
	b.WriteString(`</g>`)

	bandW := plotW / float64(len(ch.Labels))
	nSeries := len(ch.Series)
	const barGap = 6.0
	barW := (bandW*0.62 - barGap*float64(nSeries-1)) / float64(nSeries)
	if barW > 46 {
		barW = 46
	}
	if barW < 2 {
		barW = 2
	}
	groupW := barW*float64(nSeries) + barGap*float64(nSeries-1)

	b.WriteString(`<g class="chart-bars">`)
	for si, series := range ch.Series {
		for pi, v := range series.Values {
			if v == 0 {
				continue
			}
			bandX := chartPadLeft + float64(pi)*bandW
			x := bandX + (bandW-groupW)/2 + float64(si)*(barW+barGap)
			vy := yFor(v)
			top := math.Min(vy, zeroY)
			h := math.Abs(vy - zeroY)
			if h < 1 {
				h = 1
				top = zeroY - 1
				if vy > zeroY {
					top = zeroY
				}
			}
			rx := 4.0
			if h/2 < rx {
				rx = h / 2
			}
			tip := series.Name + " · " + ch.Labels[pi] + ": " + formatChartValue(v)
			if unit != "" {
				tip += unit
			}
			fmt.Fprintf(&b, `<rect class="chart-bar chart-series-%d" x="%s" y="%s" width="%s" height="%s" rx="%s"><title>%s</title></rect>`,
				si+1, coord(x), coord(top), coord(barW), coord(h), coord(rx), stdhtml.EscapeString(tip))
		}
	}
	b.WriteString(`</g>`)

	// Direct value labels only on the latest category for each series.
	lastIdx := len(ch.Labels) - 1
	lastBandX := chartPadLeft + float64(lastIdx)*bandW
	for si, series := range ch.Series {
		if lastIdx < 0 || lastIdx >= len(series.Values) {
			continue
		}
		v := series.Values[lastIdx]
		x := lastBandX + (bandW-groupW)/2 + float64(si)*(barW+barGap) + barW/2
		vy := yFor(v)
		y := vy - 9
		if v < 0 {
			y = vy + 17
		}
		label := formatChartValue(v) + axisUnit
		fmt.Fprintf(&b, `<text class="chart-value-label chart-value-series-%d" x="%s" y="%s" text-anchor="middle" font-size="14">%s</text>`,
			si+1, coord(x), coord(y), stdhtml.EscapeString(label))
	}

	b.WriteString(`<g class="chart-x-labels">`)
	for pi, label := range ch.Labels {
		cx := chartPadLeft + (float64(pi)+0.5)*bandW
		shown := fitText(label, bandW-8, 15)
		fmt.Fprintf(&b, `<text class="chart-x-label" x="%s" y="%s" text-anchor="middle" font-size="15">%s</text>`,
			coord(cx), coord(plotBottom+26), stdhtml.EscapeString(shown))
	}
	b.WriteString(`</g>`)
	b.WriteString(`</svg>`)
	return b.String()
}

func formatChartValue(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

const (
	axisFormatPlain = iota
	axisFormatK
	axisFormatM
	axisFormatScientific
)

func axisFormatFor(maxAbs float64) int {
	switch {
	case maxAbs == 0:
		return axisFormatPlain
	case maxAbs >= 1e15:
		return axisFormatScientific
	case maxAbs >= 1e6:
		return axisFormatM
	case maxAbs >= 1e4:
		return axisFormatK
	case maxAbs < 1e-4:
		return axisFormatScientific
	default:
		return axisFormatPlain
	}
}

func formatScientific(v float64) string {
	s := strconv.FormatFloat(v, 'e', 1, 64)
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		return strings.TrimSuffix(s[:i], ".0") + s[i:]
	}
	return s
}

func formatAxisValue(v float64, format int) string {
	if v == 0 {
		return "0"
	}
	sign := ""
	abs := v
	if abs < 0 {
		sign = "-"
		abs = -abs
	}
	switch format {
	case axisFormatScientific:
		return sign + formatScientific(abs)
	case axisFormatM:
		return sign + trimFloat(abs/1e6, 1) + "M"
	case axisFormatK:
		return sign + trimFloat(abs/1e3, 1) + "K"
	default:
		switch {
		case abs >= 1:
			return trimFloat(v, 2)
		case abs >= 0.01:
			return trimFloat(v, 4)
		default:
			return trimFloat(v, 8)
		}
	}
}

func trimFloat(v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func niceTicks(min, max float64, target int) []float64 {
	if min > 0 {
		min = 0
	}
	if max < 0 {
		max = 0
	}
	if min == 0 && max == 0 {
		return []float64{0, 1}
	}
	// Work in halved space if the span overflows float64.
	scale := 1.0
	if math.IsInf(max-min, 0) {
		min /= 2
		max /= 2
		scale = 2
	}
	span := max - min
	raw := span / float64(target)
	if raw <= 0 || math.IsNaN(raw) || math.IsInf(raw, 0) {
		ticks := []float64{0}
		if lo := sanitizeFinite(min * scale); lo < 0 {
			ticks = append([]float64{lo}, ticks...)
		}
		if hi := sanitizeFinite(max * scale); hi > 0 {
			ticks = append(ticks, hi)
		}
		if len(ticks) == 1 {
			ticks = append(ticks, 1)
		}
		return ticks
	}
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	norm := raw / mag
	var step float64
	switch {
	case norm <= 1:
		step = mag
	case norm <= 2:
		step = 2 * mag
	case norm <= 2.5:
		step = 2.5 * mag
	case norm <= 5:
		step = 5 * mag
	default:
		step = 10 * mag
	}
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		step = span
	}
	if step <= 0 {
		step = 1
	}
	// Work with integer step indices so (end - start) cannot overflow when
	// the original value range spans most of float64.
	startIdx := math.Floor(min / step)
	endIdx := math.Ceil(max / step)
	count := int(endIdx-startIdx) + 1
	if count < 2 {
		count = 2
	}
	if count > 64 {
		count = 64
	}
	ticks := make([]float64, 0, count)
	for i := 0; i < count; i++ {
		v := (startIdx + float64(i)) * step
		if v == 0 {
			v = 0
		}
		t := sanitizeFinite(v * scale)
		if len(ticks) > 0 && t <= ticks[len(ticks)-1] {
			continue
		}
		ticks = append(ticks, t)
	}
	if len(ticks) == 0 {
		return []float64{0, 1}
	}
	return ticks
}

func sanitizeFinite(v float64) float64 {
	switch {
	case math.IsNaN(v):
		return 0
	case math.IsInf(v, 1):
		return math.MaxFloat64
	case math.IsInf(v, -1):
		return -math.MaxFloat64
	default:
		return v
	}
}

func estimateTextWidth(s string, fontSize float64) float64 {
	var w float64
	for _, r := range s {
		w += runeWidth(r, fontSize)
	}
	return w
}

func runeWidth(r rune, fontSize float64) float64 {
	switch {
	case r == ' ':
		return fontSize * 0.28
	case r >= 0x2E80:
		return fontSize
	default:
		return fontSize * 0.56
	}
}

func fitText(s string, maxWidth, fontSize float64) string {
	if maxWidth <= 0 {
		return ""
	}
	if estimateTextWidth(s, fontSize) <= maxWidth {
		return s
	}
	const ellipsis = "…"
	ellipsisW := estimateTextWidth(ellipsis, fontSize)
	if ellipsisW >= maxWidth {
		return ellipsis
	}
	var b strings.Builder
	var w float64
	for _, r := range s {
		rw := runeWidth(r, fontSize)
		if w+rw+ellipsisW > maxWidth {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	if b.Len() == 0 {
		return ellipsis
	}
	return strings.TrimRight(b.String(), " ") + ellipsis
}

func coord(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	r := math.Round(v*100) / 100
	if r == 0 {
		return "0"
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}
