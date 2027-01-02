package slides

import (
	"math"
	"strings"
	"testing"
)

func validDeck() Deck {
	return Deck{Title: "Weekly Ops", Slides: []Slide{{Layout: "title"}}}
}

func TestValidateAcceptsMinimalAndAllLayouts(t *testing.T) {
	if err := Validate(validDeck()); err != nil {
		t.Fatalf("minimal: %v", err)
	}
	d := Deck{Title: "Ops", Theme: ThemeDark, Slides: []Slide{
		{Layout: "title"},
		{Layout: "section", Title: "Agenda"},
		{Layout: "bullets", Title: "Findings", Bullets: []Bullet{{Text: "CPU ok", Detail: "p95 41%"}}},
		{Layout: "kpi", Title: "KPIs", Stats: []Stat{{Label: "Hosts", Value: "32", Hint: "online"}}},
		{Layout: "columns", Title: "Compare", Columns: []Column{{Heading: "A", Bullets: []string{"one"}}}},
		{Layout: "table", Title: "List", Table: &Table{Headers: []string{"Name", "State"}, Rows: [][]string{{"db-1", "ok"}}}},
		{Layout: "chart", Title: "Trend", Chart: &Chart{Labels: []string{"Mon", "Tue"}, Series: []Series{{Name: "CPU", Values: []float64{1.5, 2.0}}}}},
	}}
	if err := Validate(d); err != nil {
		t.Fatalf("all layouts: %v", err)
	}
}

func TestValidateCoverFallbackAndLayoutTitles(t *testing.T) {
	d := validDeck()
	d.Slides = []Slide{{Layout: "title"}, {Layout: "section", Title: ""}}
	if err := Validate(d); err == nil {
		t.Fatal("non-title layout without title must fail")
	}
	d = validDeck()
	d.Slides = []Slide{{Layout: "title", Title: "Custom", Subtitle: "Sub"}}
	if err := Validate(d); err != nil {
		t.Fatalf("title slide override: %v", err)
	}
}

func TestValidateLimitsAndShapes(t *testing.T) {
	cases := map[string]func(*Deck){
		"empty slides": func(d *Deck) { d.Slides = nil },
		"too many slides": func(d *Deck) {
			d.Slides = make([]Slide, 41)
			for i := range d.Slides {
				d.Slides[i] = Slide{Layout: "title"}
			}
		},
		"missing deck title": func(d *Deck) { d.Title = "" },
		"bad layout":         func(d *Deck) { d.Slides = []Slide{{Layout: "bogus", Title: "x"}} },
		"bad theme":          func(d *Deck) { d.Theme = "blue" },
		"too many bullets": func(d *Deck) {
			bs := make([]Bullet, 9)
			for i := range bs {
				bs[i] = Bullet{Text: "x"}
			}
			d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: bs}}
		},
		"bullet text too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: []Bullet{{Text: strings.Repeat("a", 301)}}}}
		},
		"too many stats": func(d *Deck) {
			st := make([]Stat, 7)
			d.Slides = []Slide{{Layout: "kpi", Title: "t", Stats: st}}
		},
		"too many columns": func(d *Deck) {
			d.Slides = []Slide{{Layout: "columns", Title: "t", Columns: make([]Column, 4)}}
		},
		"table missing": func(d *Deck) { d.Slides = []Slide{{Layout: "table", Title: "t"}} },
		"table header mismatch": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a", "b"}, Rows: [][]string{{"only"}}}}}
		},
		"table too many rows": func(d *Deck) {
			rows := make([][]string, 16)
			for i := range rows {
				rows[i] = []string{"a"}
			}
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: rows}}}
		},
		"chart missing": func(d *Deck) { d.Slides = []Slide{{Layout: "chart", Title: "t"}} },
		"chart length mismatch": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1, 2}}}}}}
		},
		"chart non-finite": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{math.NaN()}}}}}}
		},
		"chart too many series": func(d *Deck) {
			ss := make([]Series, 5)
			for i := range ss {
				ss[i] = Series{Name: "s", Values: []float64{1}}
			}
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: ss}}}
		},
		"notes too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "title", Notes: strings.Repeat("n", 1001)}}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := validDeck()
			mutate(&d)
			if err := Validate(d); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestValidateAcceptsLimits(t *testing.T) {
	rpt := func(s string, n int) string { return strings.Repeat(s, n) }

	d := Deck{
		Title:    rpt("界", 200),
		Subtitle: rpt("界", 200),
		Theme:    ThemeLight,
	}
	for len(d.Slides) < MaxSlides-6 {
		d.Slides = append(d.Slides, Slide{Layout: "title"})
	}

	bullets := make([]Bullet, 8)
	for i := range bullets {
		bullets[i] = Bullet{Text: rpt("界", 300), Detail: rpt("界", 500)}
	}
	stats := make([]Stat, 6)
	for i := range stats {
		stats[i] = Stat{Label: rpt("界", 60), Value: rpt("界", 60), Hint: rpt("界", 120)}
	}
	columns := make([]Column, 3)
	for i := range columns {
		colBullets := make([]string, 6)
		for j := range colBullets {
			colBullets[j] = rpt("界", 200)
		}
		columns[i] = Column{Heading: rpt("界", 80), Bullets: colBullets}
	}
	headers := make([]string, 8)
	for i := range headers {
		headers[i] = rpt("界", 60)
	}
	rows := make([][]string, 15)
	for i := range rows {
		row := make([]string, 8)
		for j := range row {
			row[j] = rpt("界", 120)
		}
		rows[i] = row
	}
	labels := make([]string, 12)
	for i := range labels {
		labels[i] = rpt("界", 80)
	}
	series := make([]Series, 4)
	for i := range series {
		values := make([]float64, 12)
		for j := range values {
			values[j] = float64(j) * 1.5
		}
		series[i] = Series{Name: rpt("系", 60), Values: values}
	}

	d.Slides = append(d.Slides,
		Slide{Layout: "section", Title: rpt("界", 120), Subtitle: rpt("界", 200), Notes: rpt("界", 1000)},
		Slide{Layout: "bullets", Title: "t", Bullets: bullets},
		Slide{Layout: "kpi", Title: "t", Stats: stats},
		Slide{Layout: "columns", Title: "t", Columns: columns},
		Slide{Layout: "table", Title: "t", Table: &Table{Headers: headers, Rows: rows, Caption: rpt("界", 160)}},
		Slide{Layout: "chart", Title: "t", Chart: &Chart{Labels: labels, Series: series, Unit: rpt("界", 160), Caption: rpt("界", 160)}},
	)
	if len(d.Slides) != MaxSlides {
		t.Fatalf("test deck has %d slides, want %d", len(d.Slides), MaxSlides)
	}
	if err := Validate(d); err != nil {
		t.Fatalf("deck at limits: %v", err)
	}
}

func TestValidateChartTextLimits(t *testing.T) {
	chartDeck := func(label, name string) Deck {
		return Deck{Title: "Ops", Slides: []Slide{{
			Layout: "chart", Title: "Trend",
			Chart: &Chart{Labels: []string{label}, Series: []Series{{Name: name, Values: []float64{1}}}},
		}}}
	}
	if err := Validate(chartDeck(strings.Repeat("界", 80), strings.Repeat("系", 60))); err != nil {
		t.Fatalf("labels 80 and series name 60 runes must pass: %v", err)
	}
	if err := Validate(chartDeck(strings.Repeat("界", 81), "s")); err == nil {
		t.Fatal("chart label with 81 runes must fail")
	} else if !strings.Contains(err.Error(), "chart.labels[0]") {
		t.Fatalf("label error = %v", err)
	}
	if err := Validate(chartDeck("a", strings.Repeat("系", 61))); err == nil {
		t.Fatal("chart series name with 61 runes must fail")
	} else if !strings.Contains(err.Error(), "chart.series[0].name") {
		t.Fatalf("series name error = %v", err)
	}
}

func TestValidateCountsRunes(t *testing.T) {
	// 300 CJK runes are 900 bytes; rune counting must accept them up to the limit.
	d := validDeck()
	d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: []Bullet{{Text: strings.Repeat("界", 300)}}}}
	if err := Validate(d); err != nil {
		t.Fatalf("300 runes must pass: %v", err)
	}
	d.Slides[0].Bullets[0].Text = strings.Repeat("界", 301)
	if err := Validate(d); err == nil {
		t.Fatal("301 runes must fail")
	}

	d = validDeck()
	d.Title = strings.Repeat("界", 200)
	if err := Validate(d); err != nil {
		t.Fatalf("deck title 200 runes must pass: %v", err)
	}
	d.Title = strings.Repeat("界", 201)
	if err := Validate(d); err == nil {
		t.Fatal("deck title 201 runes must fail")
	}
}

func TestValidateErrorsIncludeSlideIndexAndField(t *testing.T) {
	cases := []struct {
		name  string
		deck  Deck
		wants []string
	}{
		{
			name:  "bad layout",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "bogus"}}},
			wants: []string{"slide 2", "layout"},
		},
		{
			name:  "missing slide title",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "section"}}},
			wants: []string{"slide 2", "title"},
		},
		{
			name:  "missing table",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "table", Title: "t"}}},
			wants: []string{"slide 2", "table"},
		},
		{
			name: "chart mismatch",
			deck: Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {
				Layout: "chart", Title: "t",
				Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1, 2}}}},
			}}},
			wants: []string{"slide 2", "chart"},
		},
		{
			name:  "missing bullets",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "bullets", Title: "t"}}},
			wants: []string{"slide 2", "bullets"},
		},
		{
			name:  "missing stats",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "kpi", Title: "t"}}},
			wants: []string{"slide 2", "stats"},
		},
		{
			name:  "missing columns",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "columns", Title: "t"}}},
			wants: []string{"slide 2", "columns"},
		},
		{
			name:  "notes too long",
			deck:  Deck{Title: "T", Slides: []Slide{{Layout: "title"}, {Layout: "title", Notes: strings.Repeat("n", 1001)}}},
			wants: []string{"slide 2", "notes"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.deck)
			if err == nil {
				t.Fatal("expected validation error")
			}
			for _, want := range tc.wants {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q missing %q", err.Error(), want)
				}
			}
		})
	}
}

func TestValidateRejectsInvalidPayloadShapes(t *testing.T) {
	cases := map[string]func(*Deck){
		"deck title too long": func(d *Deck) { d.Title = strings.Repeat("a", 201) },
		"deck subtitle too long": func(d *Deck) {
			d.Subtitle = strings.Repeat("a", 201)
		},
		"slide title too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "section", Title: strings.Repeat("a", 121)}}
		},
		"slide subtitle too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "title", Subtitle: strings.Repeat("a", 201)}}
		},
		"bullet detail too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "bullets", Title: "t", Bullets: []Bullet{{Text: "x", Detail: strings.Repeat("a", 501)}}}}
		},
		"stat label too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "kpi", Title: "t", Stats: []Stat{{Label: strings.Repeat("a", 61), Value: "1"}}}}
		},
		"stat value too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "L", Value: strings.Repeat("a", 61)}}}}
		},
		"stat hint too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "L", Value: "1", Hint: strings.Repeat("a", 121)}}}}
		},
		"column heading too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "columns", Title: "t", Columns: []Column{{Heading: strings.Repeat("a", 81)}}}}
		},
		"column too many bullets": func(d *Deck) {
			bs := make([]string, 7)
			d.Slides = []Slide{{Layout: "columns", Title: "t", Columns: []Column{{Heading: "H", Bullets: bs}}}}
		},
		"column bullet too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "columns", Title: "t", Columns: []Column{{Heading: "H", Bullets: []string{strings.Repeat("a", 201)}}}}}
		},
		"table headers empty": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Rows: [][]string{{"a"}}}}}
		},
		"table rows empty": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}}}}
		},
		"table too many columns": func(d *Deck) {
			headers := make([]string, 9)
			row := make([]string, 9)
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: headers, Rows: [][]string{row}}}}
		},
		"table caption too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: [][]string{{"a"}}, Caption: strings.Repeat("a", 161)}}}
		},
		"table header too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{strings.Repeat("a", 61)}, Rows: [][]string{{"a"}}}}}
		},
		"table cell too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: [][]string{{strings.Repeat("a", 121)}}}}}
		},
		"chart labels empty": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Series: []Series{{Name: "s", Values: []float64{1}}}}}}
		},
		"chart series empty": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}}}}
		},
		"chart too many points": func(d *Deck) {
			labels := make([]string, 13)
			values := make([]float64, 13)
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: labels, Series: []Series{{Name: "s", Values: values}}}}}
		},
		"chart label too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{strings.Repeat("a", 81)}, Series: []Series{{Name: "s", Values: []float64{1}}}}}}
		},
		"chart series name too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: strings.Repeat("a", 61), Values: []float64{1}}}}}}
		},
		"chart infinite value": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{math.Inf(1)}}}}}}
		},
		"chart unit too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1}}}, Unit: strings.Repeat("a", 161)}}}
		},
		"chart caption too long": func(d *Deck) {
			d.Slides = []Slide{{Layout: "chart", Title: "t", Chart: &Chart{Labels: []string{"a"}, Series: []Series{{Name: "s", Values: []float64{1}}}, Caption: strings.Repeat("a", 161)}}}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := validDeck()
			mutate(&d)
			if err := Validate(d); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestValidateAllowsEmptyThemeAndUnusedFields(t *testing.T) {
	d := Deck{Title: "Ops", Slides: []Slide{{Layout: "title", Bullets: []Bullet{{Text: "ignored"}}}}}
	if err := Validate(d); err != nil {
		t.Fatalf("empty theme and unused payload: %v", err)
	}
}

func TestValidateThemeSystemAndNewFields(t *testing.T) {
	d := Deck{
		Title:  "Ops Review",
		Kicker: strings.Repeat("界", 60),
		Footer: strings.Repeat("界", 120),
		Theme:  ThemeSystem,
		Slides: []Slide{
			{Layout: "title", Kicker: strings.Repeat("界", 60), Lead: strings.Repeat("界", 400), Tags: []string{"a", "b", "c", strings.Repeat("界", 60)}},
			{Layout: "section", Title: "Agenda", Stat: strings.Repeat("界", 60), StatLabel: strings.Repeat("界", 60)},
			{Layout: "statement", Title: "Thesis"},
			{Layout: "kpi", Title: "KPIs", Stats: []Stat{{Label: "Uptime", Value: "99.98%", Tone: "good", Spark: []float64{99.6, 99.98}}}},
			{Layout: "compare", Title: "Before/After", Compare: &Compare{
				LeftTitle: "Before", RightTitle: "After",
				Rows: []CompareRow{{Label: "Alerts", Before: "78", After: "42", Delta: "-46%"}},
			}},
			{Layout: "table", Title: "Services", Table: &Table{
				Headers: []string{"Service", "Status"}, Rows: [][]string{{"gateway", "ok"}}, StatusColumn: 2,
			}},
			{Layout: "steps", Title: "Plan", Steps: []Step{{Title: "Automate", Detail: "Cover 92%", Meta: "Goal 92%"}}},
			{Layout: "closing", Title: "Next steps", Subtitle: "Review"},
		},
	}
	if err := Validate(d); err != nil {
		t.Fatalf("new fields at limits: %v", err)
	}
	for _, theme := range []string{"", ThemeLight, ThemeDark, ThemeSystem} {
		d := validDeck()
		d.Theme = theme
		if err := Validate(d); err != nil {
			t.Fatalf("theme %q: %v", theme, err)
		}
	}
}

func TestValidateRejectsInvalidNewFields(t *testing.T) {
	slideDeck := func(s Slide) Deck {
		if s.Layout == "" {
			s.Layout = "title"
		}
		return Deck{Title: "Ops", Slides: []Slide{s}}
	}
	cases := map[string]func(*Deck){
		"deck kicker too long": func(d *Deck) { d.Kicker = strings.Repeat("界", 61) },
		"deck footer too long": func(d *Deck) { d.Footer = strings.Repeat("界", 121) },
		"slide kicker too long": func(d *Deck) {
			*d = slideDeck(Slide{Kicker: strings.Repeat("界", 61)})
		},
		"lead too long": func(d *Deck) {
			*d = slideDeck(Slide{Lead: strings.Repeat("界", 401)})
		},
		"too many tags": func(d *Deck) {
			*d = slideDeck(Slide{Tags: []string{"a", "b", "c", "d", "e"}})
		},
		"tag too long": func(d *Deck) {
			*d = slideDeck(Slide{Tags: []string{strings.Repeat("界", 61)}})
		},
		"stat line too long": func(d *Deck) {
			*d = slideDeck(Slide{Stat: strings.Repeat("界", 61)})
		},
		"stat label too long": func(d *Deck) {
			*d = slideDeck(Slide{StatLabel: strings.Repeat("界", 61)})
		},
		"invalid stat tone": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "a", Value: "1", Tone: "great"}}})
		},
		"spark one point": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "a", Value: "1", Spark: []float64{1}}}})
		},
		"spark too many points": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "a", Value: "1", Spark: make([]float64, 13)}}})
		},
		"spark non-finite": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "kpi", Title: "t", Stats: []Stat{{Label: "a", Value: "1", Spark: []float64{1, math.NaN()}}}})
		},
		"table status column negative": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: [][]string{{"x"}}, StatusColumn: -1}})
		},
		"table status column past end": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "table", Title: "t", Table: &Table{Headers: []string{"a"}, Rows: [][]string{{"x"}}, StatusColumn: 2}})
		},
		"compare missing": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "compare", Title: "t"})
		},
		"compare missing side title": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "compare", Title: "t", Compare: &Compare{LeftTitle: "Before", Rows: []CompareRow{{Label: "a", Before: "1", After: "2"}}}})
		},
		"compare missing rows": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "compare", Title: "t", Compare: &Compare{LeftTitle: "Before", RightTitle: "After"}})
		},
		"compare too many rows": func(d *Deck) {
			rows := make([]CompareRow, 7)
			for i := range rows {
				rows[i] = CompareRow{Label: "a", Before: "1", After: "2"}
			}
			*d = slideDeck(Slide{Layout: "compare", Title: "t", Compare: &Compare{LeftTitle: "Before", RightTitle: "After", Rows: rows}})
		},
		"compare row missing value": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "compare", Title: "t", Compare: &Compare{LeftTitle: "Before", RightTitle: "After", Rows: []CompareRow{{Label: "a", Before: "1"}}}})
		},
		"compare delta too long": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "compare", Title: "t", Compare: &Compare{LeftTitle: "Before", RightTitle: "After", Rows: []CompareRow{{Label: "a", Before: "1", After: "2", Delta: strings.Repeat("界", 25)}}}})
		},
		"steps missing": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "steps", Title: "t"})
		},
		"too many steps": func(d *Deck) {
			steps := make([]Step, 5)
			for i := range steps {
				steps[i] = Step{Title: "s"}
			}
			*d = slideDeck(Slide{Layout: "steps", Title: "t", Steps: steps})
		},
		"step missing title": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "steps", Title: "t", Steps: []Step{{Detail: "x"}}})
		},
		"step title too long": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "steps", Title: "t", Steps: []Step{{Title: strings.Repeat("界", 81)}}})
		},
		"step detail too long": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "steps", Title: "t", Steps: []Step{{Title: "s", Detail: strings.Repeat("界", 201)}}})
		},
		"step meta too long": func(d *Deck) {
			*d = slideDeck(Slide{Layout: "steps", Title: "t", Steps: []Step{{Title: "s", Meta: strings.Repeat("界", 61)}}})
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			d := validDeck()
			mutate(&d)
			if err := Validate(d); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
