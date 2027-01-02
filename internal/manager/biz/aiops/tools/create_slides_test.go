package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/basetool"
)

type fakeSlidesStore struct {
	title, html string
	count       int
	called      int
}

func (f *fakeSlidesStore) SaveSlides(_ context.Context, title, html string, count int) (string, string, error) {
	f.called++
	f.title, f.html, f.count = title, html, count
	return "0123456789abcdef01234567", "/api/pages/0123456789abcdef01234567", nil
}

func TestCreateSlidesToolSavesRenderedDeck(t *testing.T) {
	store := &fakeSlidesStore{}
	tool := NewCreateSlidesTool(store, nil)
	out, err := tool.InvokableRun(t.Context(), `{"title":"Ops Review","slides":[{"layout":"title"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["url"] != "/pages/0123456789abcdef01234567" || got["slide_count"] != float64(1) {
		t.Fatalf("response = %v", got)
	}
	if store.called != 1 || store.title != "Ops Review" || store.count != 1 || !strings.Contains(store.html, "data-slide=\"1\"") {
		t.Fatalf("store = %+v", store)
	}
	if !strings.Contains(got["note"].(string), "Markdown") {
		t.Fatalf("note = %v", got["note"])
	}
	if !strings.Contains(store.html, `data-theme-mode="system"`) {
		t.Fatal("default theme must be system")
	}
}

func TestCreateSlidesToolRendersNewLayoutsAndFields(t *testing.T) {
	store := &fakeSlidesStore{}
	tool := NewCreateSlidesTool(store, nil)
	args := `{
		"title":"Ops Review","kicker":"2027 Q1","footer":"Platform Team · 2027-04-08","theme":"dark",
		"slides":[
			{"layout":"title"},
			{"layout":"section","kicker":"Part","title":"Overview","stat":"99.98%","stat_label":"uptime"},
			{"layout":"statement","kicker":"Thesis","title":"Alerts down 42%","lead":"MTTR 8.4 min","tags":["99.98%"]},
			{"layout":"kpi","kicker":"KPIs","title":"Metrics","stats":[{"label":"Uptime","value":"99.98%","hint":"+0.18pt","tone":"good","spark":[99.6,99.98]}]},
			{"layout":"chart","kicker":"Trend","title":"Trend","lead":"Automation up","chart":{"labels":["Q1","Q2"],"series":[{"name":"Auto","values":[62,86]}],"unit":"%"}},
			{"layout":"compare","kicker":"Impact","title":"Before and after","compare":{"left_title":"Before","right_title":"After","rows":[{"label":"Alerts","before":"78","after":"42","delta":"-46%"}]}},
			{"layout":"table","kicker":"SLO","title":"Services","table":{"headers":["Service","State"],"rows":[["gateway","稳定"],["bus","风险"]],"status_column":2}},
			{"layout":"steps","kicker":"Plan","title":"Q2 plan","steps":[{"title":"Automate","detail":"Cover 92%","meta":"Goal 92%"}]},
			{"layout":"closing","kicker":"讨论","title":"Next steps","subtitle":"Review"}
		]
	}`
	out, err := tool.InvokableRun(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["slide_count"] != float64(9) || store.count != 9 {
		t.Fatalf("count = %v / %d", got["slide_count"], store.count)
	}
	for _, want := range []string{
		`data-theme="dark" data-theme-mode="dark"`,
		`class="section-index">01</div>`,
		`<span class="num">42%</span>`,
		`class="compare-grid"`,
		`class="status status-good"`,
		`class="status status-bad"`,
		`class="steps-grid steps-grid--1"`,
		`data-deck-action="theme"`,
	} {
		if !strings.Contains(store.html, want) {
			t.Errorf("rendered deck missing %q", want)
		}
	}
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
		if _, err := NewCreateSlidesTool(store, nil).InvokableRun(t.Context(), raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
		if store.called != 0 {
			t.Fatalf("saved invalid args %s", raw)
		}
	}
	if _, err := NewCreateSlidesTool(nil, nil).InvokableRun(t.Context(), `{"title":"x","slides":[{"layout":"title"}]}`); err == nil {
		t.Fatal("nil store accepted")
	}
}

func TestCreateSlidesToolInfo(t *testing.T) {
	info, err := NewCreateSlidesTool(&fakeSlidesStore{}, nil).Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != ToolNameCreateSlides || info.Class != "write" || info.Confirmation != basetool.ConfirmationNotRequired {
		t.Fatalf("info = %+v", info)
	}
	for _, want := range []string{"load_skill", "slides_design", "light", "dark", "system"} {
		if !strings.Contains(info.WhenToUse+info.Description, want) {
			t.Errorf("tool guidance missing %q", want)
		}
	}
	schema := string(info.Parameters)
	for _, want := range []string{
		`"layout"`, `"title"`, `"slides"`, `"additionalProperties"`, `"bullets"`, `"stats"`,
		`"columns"`, `"table"`, `"chart"`, `"closing"`, `"statement"`, `"compare"`, `"steps"`,
		`"kicker"`, `"footer"`, `"lead"`, `"tags"`, `"stat_label"`, `"tone"`, `"spark"`, `"status_column"`,
		`"system"`, `"light"`, `"dark"`,
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema missing %q", want)
		}
	}
}

func TestCreateSlidesSchemaChartTextLimits(t *testing.T) {
	info, err := NewCreateSlidesTool(&fakeSlidesStore{}, nil).Info(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties struct {
			Slides struct {
				Items struct {
					Properties struct {
						Chart struct {
							Properties struct {
								Labels struct {
									Items struct {
										MaxLength int `json:"maxLength"`
									} `json:"items"`
								} `json:"labels"`
								Series struct {
									Items struct {
										Properties struct {
											Name struct {
												MaxLength int `json:"maxLength"`
											} `json:"name"`
										} `json:"properties"`
									} `json:"items"`
								} `json:"series"`
							} `json:"properties"`
						} `json:"chart"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"slides"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(info.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	chart := schema.Properties.Slides.Items.Properties.Chart.Properties
	if chart.Labels.Items.MaxLength != 80 {
		t.Fatalf("chart labels maxLength = %d, want 80", chart.Labels.Items.MaxLength)
	}
	if chart.Series.Items.Properties.Name.MaxLength != 60 {
		t.Fatalf("chart series name maxLength = %d, want 60", chart.Series.Items.Properties.Name.MaxLength)
	}
}
