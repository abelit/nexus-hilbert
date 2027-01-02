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
		Subtitle: "可用性、告警治理与自动化进展",
		Kicker:   "2027 Q1 · 运维季度回顾",
		Footer:   "平台可靠性团队 · 2027-04-08",
		Theme:    ThemeSystem,
		Slides: []Slide{
			{Layout: "title"},
			{
				Layout:    "section",
				Kicker:    "季度概览",
				Title:     "季度概览",
				Subtitle:  "稳定性、响应效率与自动化水位",
				Stat:      "99.98%",
				StatLabel: "季度可用性",
			},
			{
				Layout: "statement",
				Kicker: "核心结论",
				Title:  "告警噪声下降 42%，季度可用性稳定在 99.98%。",
				Lead:   "自动化处置覆盖 86% 的常规告警，平均恢复时间从 14 分钟降至 8.4 分钟。",
				Tags:   []string{"可用性 99.98%", "自动处置率 86%", "MTTR 8.4 min"},
			},
			{
				Layout:   "kpi",
				Kicker:   "关键指标",
				Title:    "关键指标",
				Subtitle: "较上季度变化",
				Stats: []Stat{
					{Label: "可用性", Value: "99.98%", Hint: "较上季度 +0.18pt", Tone: "good", Spark: []float64{99.6, 99.7, 99.8, 99.88, 99.98}},
					{Label: "告警总量", Value: "1,284", Hint: "较上季度 -42%", Tone: "good", Spark: []float64{2410, 2050, 1760, 1540, 1284}},
					{Label: "平均恢复 MTTR", Value: "8.4 min", Hint: "较上季度 -40%", Tone: "good", Spark: []float64{14, 13, 11, 10, 8.4}},
					{Label: "自动处置率", Value: "86%", Hint: "较上季度 +18pt", Tone: "good", Spark: []float64{62, 70, 78, 82, 86}},
				},
			},
			{
				Layout:   "chart",
				Kicker:   "趋势",
				Title:    "处置方式变化",
				Subtitle: "近四个季度 · 单位 %",
				Lead:     "人工介入连续下降，自动处置率一年提升 24 个百分点。",
				Notes:    "SLIDE-FIVE-NOTES",
				Chart: &Chart{
					Labels: []string{"Q1", "Q2", "Q3", "Q4"},
					Series: []Series{
						{Name: "自动处置率", Values: []float64{62, 70, 78, 86}},
						{Name: "人工介入率", Values: []float64{52, 38, 25, 14}},
					},
					Unit:    "%",
					Caption: "SLIDE-FIVE-CAPTION",
				},
			},
			{
				Layout:   "compare",
				Kicker:   "治理成效",
				Title:    "告警治理前后",
				Subtitle: "Q3 治理前 → Q1 治理后",
				Compare: &Compare{
					LeftTitle:  "治理前 · Q3",
					RightTitle: "治理后 · Q1",
					Rows: []CompareRow{
						{Label: "日均告警", Before: "78 条", After: "42 条", Delta: "-46%"},
						{Label: "人工介入", Before: "52%", After: "14%", Delta: "-38pt"},
						{Label: "平均恢复", Before: "14 min", After: "8.4 min", Delta: "-40%"},
						{Label: "夜间告警", Before: "19 条", After: "6 条", Delta: "-68%"},
					},
				},
			},
			{
				Layout:   "table",
				Kicker:   "服务水位",
				Title:    "重点服务 SLO",
				Subtitle: "错误预算与当前状态",
				Table: &Table{
					Headers:      []string{"服务", "可用性", "错误预算", "状态"},
					Rows:         [][]string{{"订单网关", "99.99%", "剩余 68%", "稳定"}, {"支付路由", "99.98%", "剩余 41%", "关注"}, {"库存中心", "99.95%", "剩余 22%", "风险"}, {"消息总线", "99.93%", "剩余 9%", "风险"}},
					StatusColumn: 4,
				},
			},
			{
				Layout:   "steps",
				Kicker:   "行动计划",
				Title:    "Q2 行动计划",
				Subtitle: "三个优先事项",
				Steps: []Step{
					{Title: "扩大自动处置覆盖", Detail: "覆盖 92% 的常规告警，沉淀 12 个处置剧本。", Meta: "目标 · 92%"},
					{Title: "统一告警分级与值班", Detail: "按业务影响重新分级，压缩夜间打扰与升级路径。", Meta: "目标 · 降噪 30%"},
					{Title: "SLO 驱动的容量巡检", Detail: "把错误预算和容量水位纳入周度巡检，提前 7 天预警。", Meta: "目标 · 提前 7 天"},
				},
			},
			{Layout: "closing", Kicker: "讨论", Title: "下一步讨论", Subtitle: "复盘结论 · 资源投入 · Q2 验收标准"},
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
		Theme: ThemeSystem,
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
	if count != 9 {
		t.Fatalf("fixture slide count = %d, want 9", count)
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
		"核心结论",
		"SLIDE-FIVE-NOTES",
		"SLIDE-FIVE-CAPTION",
		`data-deck-action="print"`,
		`data-deck-action="theme"`,
		`data-deck-goto="2"`,
		`data-theme-mode="system"`,
	} {
		if !strings.Contains(s, marker) {
			t.Errorf("fixture missing marker %q", marker)
		}
	}
}
