// Package slides defines the structured deck model and validation for
// agent-generated HTML presentations.
package slides

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	ThemeLight = "light"
	ThemeDark  = "dark"
	MaxSlides  = 40
)

// Deck is the structured input for a presentation.
type Deck struct {
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle,omitempty"`
	Theme    string  `json:"theme,omitempty"`
	Slides   []Slide `json:"slides"`
}

// Slide is one page of a deck.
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

// Bullet is a point with an optional supporting detail.
type Bullet struct {
	Text   string `json:"text"`
	Detail string `json:"detail,omitempty"`
}

// Stat is a KPI tile.
type Stat struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Hint  string `json:"hint,omitempty"`
}

// Column is a side-by-side column of bullet points.
type Column struct {
	Heading string   `json:"heading"`
	Bullets []string `json:"bullets"`
}

// Table is tabular slide content.
type Table struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	Caption string     `json:"caption,omitempty"`
}

// Chart is bar chart slide content.
type Chart struct {
	Labels  []string `json:"labels"`
	Series  []Series `json:"series"`
	Unit    string   `json:"unit,omitempty"`
	Caption string   `json:"caption,omitempty"`
}

// Series is one chart data series.
type Series struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

const (
	layoutTitle   = "title"
	layoutSection = "section"
	layoutBullets = "bullets"
	layoutKPI     = "kpi"
	layoutColumns = "columns"
	layoutTable   = "table"
	layoutChart   = "chart"
)

const (
	maxDeckTitle  = 200
	maxSubtitle   = 200
	maxSlideTitle = 120
	maxNotes      = 1000

	maxBullets      = 8
	maxBulletText   = 300
	maxBulletDetail = 500

	maxStats     = 6
	maxStatLabel = 60
	maxStatValue = 60
	maxStatHint  = 120

	maxColumns       = 3
	maxColumnHeading = 80
	maxColumnBullets = 6
	maxColumnBullet  = 200

	maxTableCols   = 8
	maxTableRows   = 15
	maxTableHeader = 60
	maxTableCell   = 120
	maxCaption     = 160
	maxChartUnit   = 160

	maxChartSeries     = 4
	maxChartPoints     = 12
	maxChartLabel      = 80
	maxChartSeriesName = 60
)

var validLayouts = map[string]bool{
	layoutTitle:   true,
	layoutSection: true,
	layoutBullets: true,
	layoutKPI:     true,
	layoutColumns: true,
	layoutTable:   true,
	layoutChart:   true,
}

// Validate checks deck-level, per-slide and per-layout limits and required
// payloads. All text lengths are measured in runes.
func Validate(d Deck) error {
	if strings.TrimSpace(d.Title) == "" {
		return fmt.Errorf("deck title is required")
	}
	if err := checkText("deck title", d.Title, maxDeckTitle); err != nil {
		return err
	}
	if err := checkText("deck subtitle", d.Subtitle, maxSubtitle); err != nil {
		return err
	}
	switch d.Theme {
	case "", ThemeLight, ThemeDark:
	default:
		return fmt.Errorf("deck theme %q is invalid: must be %q or %q", d.Theme, ThemeLight, ThemeDark)
	}
	if len(d.Slides) < 1 || len(d.Slides) > MaxSlides {
		return fmt.Errorf("deck slides must contain between 1 and %d slides, got %d", MaxSlides, len(d.Slides))
	}
	for i, s := range d.Slides {
		if err := validateSlide(i+1, s); err != nil {
			return err
		}
	}
	return nil
}

func validateSlide(idx int, s Slide) error {
	if !validLayouts[s.Layout] {
		return fmt.Errorf("slide %d: layout %q is invalid; must be one of title, section, bullets, kpi, columns, table, chart", idx, s.Layout)
	}
	if err := checkSlideText(idx, "title", s.Title, maxSlideTitle); err != nil {
		return err
	}
	if s.Layout != layoutTitle && strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("slide %d: title is required for layout %q", idx, s.Layout)
	}
	if err := checkSlideText(idx, "subtitle", s.Subtitle, maxSubtitle); err != nil {
		return err
	}
	if err := checkSlideText(idx, "notes", s.Notes, maxNotes); err != nil {
		return err
	}

	switch s.Layout {
	case layoutBullets:
		if len(s.Bullets) == 0 {
			return fmt.Errorf("slide %d: bullets is required for layout %q", idx, s.Layout)
		}
	case layoutKPI:
		if len(s.Stats) == 0 {
			return fmt.Errorf("slide %d: stats is required for layout %q", idx, s.Layout)
		}
	case layoutColumns:
		if len(s.Columns) == 0 {
			return fmt.Errorf("slide %d: columns is required for layout %q", idx, s.Layout)
		}
	case layoutTable:
		if s.Table == nil {
			return fmt.Errorf("slide %d: table is required for layout %q", idx, s.Layout)
		}
		if len(s.Table.Headers) == 0 {
			return fmt.Errorf("slide %d: table.headers is required for layout %q", idx, s.Layout)
		}
		if len(s.Table.Rows) == 0 {
			return fmt.Errorf("slide %d: table.rows is required for layout %q", idx, s.Layout)
		}
	case layoutChart:
		if s.Chart == nil {
			return fmt.Errorf("slide %d: chart is required for layout %q", idx, s.Layout)
		}
		if len(s.Chart.Labels) == 0 {
			return fmt.Errorf("slide %d: chart.labels is required for layout %q", idx, s.Layout)
		}
		if len(s.Chart.Series) == 0 {
			return fmt.Errorf("slide %d: chart.series is required for layout %q", idx, s.Layout)
		}
	}

	if err := validateBullets(idx, s.Bullets); err != nil {
		return err
	}
	if err := validateStats(idx, s.Stats); err != nil {
		return err
	}
	if err := validateColumns(idx, s.Columns); err != nil {
		return err
	}
	if err := validateTable(idx, s.Table); err != nil {
		return err
	}
	if err := validateChart(idx, s.Chart); err != nil {
		return err
	}
	return nil
}

func validateBullets(idx int, bullets []Bullet) error {
	if len(bullets) > maxBullets {
		return fmt.Errorf("slide %d: bullets must not exceed %d items, got %d", idx, maxBullets, len(bullets))
	}
	for i, b := range bullets {
		if err := checkSlideText(idx, fmt.Sprintf("bullets[%d].text", i), b.Text, maxBulletText); err != nil {
			return err
		}
		if err := checkSlideText(idx, fmt.Sprintf("bullets[%d].detail", i), b.Detail, maxBulletDetail); err != nil {
			return err
		}
	}
	return nil
}

func validateStats(idx int, stats []Stat) error {
	if len(stats) > maxStats {
		return fmt.Errorf("slide %d: stats must not exceed %d items, got %d", idx, maxStats, len(stats))
	}
	for i, st := range stats {
		if err := checkSlideText(idx, fmt.Sprintf("stats[%d].label", i), st.Label, maxStatLabel); err != nil {
			return err
		}
		if err := checkSlideText(idx, fmt.Sprintf("stats[%d].value", i), st.Value, maxStatValue); err != nil {
			return err
		}
		if err := checkSlideText(idx, fmt.Sprintf("stats[%d].hint", i), st.Hint, maxStatHint); err != nil {
			return err
		}
	}
	return nil
}

func validateColumns(idx int, columns []Column) error {
	if len(columns) > maxColumns {
		return fmt.Errorf("slide %d: columns must not exceed %d items, got %d", idx, maxColumns, len(columns))
	}
	for i, col := range columns {
		if err := checkSlideText(idx, fmt.Sprintf("columns[%d].heading", i), col.Heading, maxColumnHeading); err != nil {
			return err
		}
		if len(col.Bullets) > maxColumnBullets {
			return fmt.Errorf("slide %d: columns[%d].bullets must not exceed %d items, got %d", idx, i, maxColumnBullets, len(col.Bullets))
		}
		for j, b := range col.Bullets {
			if err := checkSlideText(idx, fmt.Sprintf("columns[%d].bullets[%d]", i, j), b, maxColumnBullet); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateTable(idx int, tbl *Table) error {
	if tbl == nil {
		return nil
	}
	if err := checkSlideText(idx, "table.caption", tbl.Caption, maxCaption); err != nil {
		return err
	}
	if len(tbl.Headers) > maxTableCols {
		return fmt.Errorf("slide %d: table.headers must not exceed %d columns, got %d", idx, maxTableCols, len(tbl.Headers))
	}
	for i, h := range tbl.Headers {
		if err := checkSlideText(idx, fmt.Sprintf("table.headers[%d]", i), h, maxTableHeader); err != nil {
			return err
		}
	}
	if len(tbl.Rows) > maxTableRows {
		return fmt.Errorf("slide %d: table.rows must not exceed %d rows, got %d", idx, maxTableRows, len(tbl.Rows))
	}
	for i, row := range tbl.Rows {
		if len(row) != len(tbl.Headers) {
			return fmt.Errorf("slide %d: table.rows[%d] has %d cells, want %d to match headers", idx, i, len(row), len(tbl.Headers))
		}
		for j, cell := range row {
			if err := checkSlideText(idx, fmt.Sprintf("table.rows[%d][%d]", i, j), cell, maxTableCell); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateChart(idx int, ch *Chart) error {
	if ch == nil {
		return nil
	}
	if err := checkSlideText(idx, "chart.unit", ch.Unit, maxChartUnit); err != nil {
		return err
	}
	if err := checkSlideText(idx, "chart.caption", ch.Caption, maxCaption); err != nil {
		return err
	}
	if len(ch.Labels) > maxChartPoints {
		return fmt.Errorf("slide %d: chart.labels must not exceed %d points, got %d", idx, maxChartPoints, len(ch.Labels))
	}
	for i, label := range ch.Labels {
		if err := checkSlideText(idx, fmt.Sprintf("chart.labels[%d]", i), label, maxChartLabel); err != nil {
			return err
		}
	}
	if len(ch.Series) > maxChartSeries {
		return fmt.Errorf("slide %d: chart.series must not exceed %d series, got %d", idx, maxChartSeries, len(ch.Series))
	}
	for i, s := range ch.Series {
		if err := checkSlideText(idx, fmt.Sprintf("chart.series[%d].name", i), s.Name, maxChartSeriesName); err != nil {
			return err
		}
		if len(s.Values) != len(ch.Labels) {
			return fmt.Errorf("slide %d: chart.series[%d].values has %d points, want %d to match labels", idx, i, len(s.Values), len(ch.Labels))
		}
		for j, v := range s.Values {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("slide %d: chart.series[%d].values[%d] must be a finite number", idx, i, j)
			}
		}
	}
	return nil
}

func checkText(field, value string, limit int) error {
	if n := utf8.RuneCountInString(value); n > limit {
		return fmt.Errorf("%s must not exceed %d characters, got %d", field, limit, n)
	}
	return nil
}

func checkSlideText(idx int, field, value string, limit int) error {
	if n := utf8.RuneCountInString(value); n > limit {
		return fmt.Errorf("slide %d: %s must not exceed %d characters, got %d", idx, field, limit, n)
	}
	return nil
}
