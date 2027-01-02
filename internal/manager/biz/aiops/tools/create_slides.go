package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/basetool"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/slides"
)

// ToolNameCreateSlides is the wire name.
const ToolNameCreateSlides = "create_slides"

// SlidesStore is the seam to the hosted-slides store. It persists the rendered
// HTML deck and its metadata so the manager can serve it at /pages/<id>.
type SlidesStore interface {
	// SaveSlides stores a rendered presentation and returns its id and the
	// relative URL the manager serves it at (e.g. /api/pages/<id>).
	SaveSlides(ctx context.Context, title, html string, slideCount int) (id string, url string, err error)
}

// CreateSlidesTool renders a structured presentation deck into a playable,
// self-contained HTML page and hosts it at an internal URL.
type CreateSlidesTool struct {
	store SlidesStore
	log   *slog.Logger
}

// NewCreateSlidesTool builds the tool.
func NewCreateSlidesTool(s SlidesStore, log *slog.Logger) *CreateSlidesTool {
	if log == nil {
		log = slog.Default()
	}
	return &CreateSlidesTool{store: s, log: log}
}

var createSlidesSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "title": { "type": "string", "description": "Deck title (required, max 200 characters)." },
    "subtitle": { "type": "string", "description": "Optional deck subtitle shown on the title slide (max 200 characters)." },
    "theme": { "type": "string", "enum": ["light", "dark"], "description": "Color theme; defaults to light." },
    "slides": {
      "type": "array",
      "minItems": 1,
      "maxItems": 40,
      "description": "Slides in presentation order (1 to 40).",
      "items": {
        "type": "object",
        "properties": {
          "layout": {
            "type": "string",
            "enum": ["title", "section", "bullets", "kpi", "table", "chart", "columns"],
            "description": "Slide layout. title: cover (title and subtitle optional, fall back to deck values). section: section divider. bullets: requires bullets. kpi: requires stats. columns: requires columns. table: requires table. chart: requires chart."
          },
          "title": { "type": "string", "description": "Slide title; required for every layout except title (max 120 characters)." },
          "subtitle": { "type": "string", "description": "Optional slide subtitle (max 200 characters)." },
          "bullets": {
            "type": "array",
            "maxItems": 8,
            "description": "Required for layout bullets; at most 8 items.",
            "items": {
              "type": "object",
              "properties": {
                "text": { "type": "string", "description": "Bullet point (max 300 characters)." },
                "detail": { "type": "string", "description": "Optional supporting detail (max 500 characters)." }
              },
              "required": ["text"],
              "additionalProperties": false
            }
          },
          "stats": {
            "type": "array",
            "maxItems": 6,
            "description": "Required for layout kpi; at most 6 KPI tiles.",
            "items": {
              "type": "object",
              "properties": {
                "label": { "type": "string", "description": "KPI label (max 60 characters)." },
                "value": { "type": "string", "description": "KPI value (max 60 characters)." },
                "hint": { "type": "string", "description": "Optional hint (max 120 characters)." }
              },
              "required": ["label", "value"],
              "additionalProperties": false
            }
          },
          "columns": {
            "type": "array",
            "maxItems": 3,
            "description": "Required for layout columns; at most 3 columns.",
            "items": {
              "type": "object",
              "properties": {
                "heading": { "type": "string", "description": "Column heading (max 80 characters)." },
                "bullets": {
                  "type": "array",
                  "maxItems": 6,
                  "items": { "type": "string", "description": "Bullet point (max 200 characters)." }
                }
              },
              "required": ["heading", "bullets"],
              "additionalProperties": false
            }
          },
          "table": {
            "type": "object",
            "description": "Required for layout table.",
            "properties": {
              "headers": {
                "type": "array",
                "minItems": 1,
                "maxItems": 8,
                "items": { "type": "string", "description": "Header label (max 60 characters)." }
              },
              "rows": {
                "type": "array",
                "minItems": 1,
                "maxItems": 15,
                "description": "Each row must have the same number of cells as headers.",
                "items": {
                  "type": "array",
                  "items": { "type": "string", "description": "Cell text (max 120 characters)." }
                }
              },
              "caption": { "type": "string", "description": "Optional caption (max 160 characters)." }
            },
            "required": ["headers", "rows"],
            "additionalProperties": false
          },
          "chart": {
            "type": "object",
            "description": "Required for layout chart (bar chart).",
            "properties": {
              "labels": {
                "type": "array",
                "minItems": 1,
                "maxItems": 12,
                "description": "Category labels (at most 12 points).",
                "items": { "type": "string", "maxLength": 80, "description": "Category label (max 80 characters)." }
              },
              "series": {
                "type": "array",
                "minItems": 1,
                "maxItems": 4,
                "description": "Data series; each series values length must equal labels length.",
                "items": {
                  "type": "object",
                  "properties": {
                    "name": { "type": "string", "maxLength": 60, "description": "Series name (max 60 characters)." },
                    "values": {
                      "type": "array",
                      "description": "Numeric values; length must equal labels length.",
                      "items": { "type": "number" }
                    }
                  },
                  "required": ["name", "values"],
                  "additionalProperties": false
                }
              },
              "unit": { "type": "string", "description": "Optional unit label (max 160 characters)." },
              "caption": { "type": "string", "description": "Optional caption (max 160 characters)." }
            },
            "required": ["labels", "series"],
            "additionalProperties": false
          },
          "notes": { "type": "string", "description": "Optional speaker notes (max 1000 characters)." }
        },
        "required": ["layout"],
        "additionalProperties": false
      }
    }
  },
  "required": ["title", "slides"],
  "additionalProperties": false
}`)

const createSlidesWhenToUse = "当用户要求生成 PPT、幻灯片、演示文稿或汇报材料时使用：" +
	"把结构化的 slides 数据渲染成可播放的演示文稿并返回访问链接。普通网页报告用 serve_page，不要用此工具。"

// Info — Class=write: it publishes a presentation (side-effecting) but not destructive.
func (t *CreateSlidesTool) Info(_ context.Context) (*basetool.ToolInfo, error) {
	return &basetool.ToolInfo{
		Name:         ToolNameCreateSlides,
		Description:  "Render structured slides (title/section/bullets/kpi/table/chart/columns layouts) into a playable, self-contained hosted presentation and return its URL to give the user.",
		WhenToUse:    createSlidesWhenToUse,
		Parameters:   createSlidesSchema,
		Class:        "write",
		Confirmation: basetool.ConfirmationNotRequired,
	}, nil
}

// InvokableRun validates and renders the deck, saves it, and returns its URL.
func (t *CreateSlidesTool) InvokableRun(ctx context.Context, argsJSON string, _ ...basetool.InvokeOption) (string, error) {
	if t.store == nil {
		return "", fmt.Errorf("create_slides: slides store not wired")
	}
	var in slides.Deck
	decoder := json.NewDecoder(strings.NewReader(argsJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		return "", fmt.Errorf("create_slides: invalid slides arguments: %w", err)
	}
	if strings.TrimSpace(argsJSON[decoder.InputOffset():]) != "" {
		return "", fmt.Errorf("create_slides: unexpected trailing arguments")
	}
	html, count, err := slides.Render(in)
	if err != nil {
		return "", fmt.Errorf("create_slides: %w", err)
	}
	id, _, err := t.store.SaveSlides(ctx, in.Title, string(html), count)
	if err != nil {
		return "", fmt.Errorf("create_slides: %w", err)
	}
	// Hand the user the IN-APP artifact link, not the raw /api/pages read
	// endpoint: presentations are private (login required) and a bare API path
	// 401s on a top-level click. /pages/<id> opens the presentation in the 产物
	// viewer, where the user is already authenticated and can share it.
	viewURL := "/pages/" + id
	t.log.Info("create_slides: hosted", slog.String("id", id), slog.String("url", viewURL))
	response := map[string]any{
		"id":          id,
		"url":         viewURL,
		"slide_count": count,
		// Tell the model to render url as a Markdown link, not a bare path —
		// so the user gets a clickable "播放演示文稿" instead of /pages/<hash> text.
		"note": "演示文稿已生成。请用 Markdown 链接形式把它给用户（例如 [播放演示文稿](" + viewURL + ")），不要只贴路径文本。该文稿是私有产物，需登录查看，位于「产物 → 演示」；要发给未登录的人，让用户去「产物 → 演示」里点「分享」生成公开链接。",
	}
	out, _ := json.Marshal(response)
	return string(out), nil
}
