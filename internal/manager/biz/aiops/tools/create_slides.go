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
    "title": {
      "type": "string",
      "description": "Deck title (required, max 200 characters)."
    },
    "subtitle": {
      "type": "string",
      "description": "Optional deck subtitle shown on the title slide (max 200 characters)."
    },
    "kicker": {
      "type": "string",
      "description": "Optional short eyebrow/meta line shown top-right and on the cover (max 60 characters)."
    },
    "footer": {
      "type": "string",
      "description": "Optional running footer shown bottom-left and on the cover (max 120 characters)."
    },
    "theme": {
      "type": "string",
      "enum": [
        "light",
        "dark",
        "system"
      ],
      "description": "Theme mode. light = Editorial light style; dark = Midnight dark style; system follows the viewer's OS theme (default system). Viewers can switch theme inside the deck."
    },
    "slides": {
      "type": "array",
      "minItems": 1,
      "maxItems": 40,
      "description": "Slides in presentation order (1 to 40). A cohesive deck usually moves: title/closing cover, section divider, statement thesis, kpi metrics, chart/table evidence, compare/steps, closing.",
      "items": {
        "type": "object",
        "properties": {
          "layout": {
            "type": "string",
            "enum": [
              "title",
              "closing",
              "section",
              "statement",
              "bullets",
              "kpi",
              "table",
              "chart",
              "columns",
              "compare",
              "steps"
            ],
            "description": "Slide layout. title: cover (title/subtitle optional, fall back to deck values). closing: closing slide (title required, cover styling). section: divider with auto number and optional stat. statement: one big thesis in title with optional lead and tags. bullets: requires bullets. kpi: requires stats. columns: requires columns. table: requires table. chart: requires chart (bar chart). compare: requires compare. steps: requires steps (ordered 1-4 items)."
          },
          "title": {
            "type": "string",
            "description": "Slide title (max 120 characters). Required for every layout except title; for statement this is the headline thesis sentence."
          },
          "subtitle": {
            "type": "string",
            "description": "Optional slide subtitle (max 200 characters)."
          },
          "kicker": {
            "type": "string",
            "description": "Optional short eyebrow above the headline (max 60 characters)."
          },
          "lead": {
            "type": "string",
            "description": "Optional supporting paragraph/insight (max 400 characters): statement detail or chart takeaway."
          },
          "tags": {
            "type": "array",
            "maxItems": 4,
            "description": "Optional short metric chips for a statement slide (max 4).",
            "items": {
              "type": "string",
              "description": "Chip text (max 60 characters)."
            }
          },
          "stat": {
            "type": "string",
            "description": "Optional large metric shown on a section divider (max 60 characters)."
          },
          "stat_label": {
            "type": "string",
            "description": "Optional label for the section stat (max 60 characters)."
          },
          "bullets": {
            "type": "array",
            "maxItems": 8,
            "description": "Required for layout bullets; at most 8 items.",
            "items": {
              "type": "object",
              "properties": {
                "text": {
                  "type": "string",
                  "description": "Bullet point (max 300 characters)."
                },
                "detail": {
                  "type": "string",
                  "description": "Optional supporting detail (max 500 characters)."
                }
              },
              "required": [
                "text"
              ],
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
                "label": {
                  "type": "string",
                  "description": "KPI label (max 60 characters)."
                },
                "value": {
                  "type": "string",
                  "description": "KPI value (max 60 characters)."
                },
                "hint": {
                  "type": "string",
                  "description": "Optional delta/context hint, e.g. '较上季度 -42%' (max 120 characters)."
                },
                "tone": {
                  "type": "string",
                  "enum": [
                    "good",
                    "warn",
                    "bad",
                    "neutral"
                  ],
                  "description": "Semantic tone for the hint (default neutral). Use good for improvements and bad/warn for regressions."
                },
                "spark": {
                  "type": "array",
                  "minItems": 2,
                  "maxItems": 12,
                  "description": "Optional 2-12 finite numbers for a small trend sparkline (shown in dark theme).",
                  "items": {
                    "type": "number"
                  }
                }
              },
              "required": [
                "label",
                "value"
              ],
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
                "heading": {
                  "type": "string",
                  "description": "Column heading (max 80 characters)."
                },
                "bullets": {
                  "type": "array",
                  "maxItems": 6,
                  "items": {
                    "type": "string",
                    "description": "Bullet point (max 200 characters)."
                  }
                }
              },
              "required": [
                "heading",
                "bullets"
              ],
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
                "items": {
                  "type": "string",
                  "description": "Header label (max 60 characters)."
                }
              },
              "rows": {
                "type": "array",
                "minItems": 1,
                "maxItems": 15,
                "description": "Each row must have the same number of cells as headers.",
                "items": {
                  "type": "array",
                  "items": {
                    "type": "string",
                    "description": "Cell text (max 120 characters)."
                  }
                }
              },
              "caption": {
                "type": "string",
                "description": "Optional caption (max 160 characters)."
              },
              "status_column": {
                "type": "integer",
                "minimum": 0,
                "maximum": 8,
                "description": "Optional 1-based column index rendered as status chips; cells map stable/稳定 to good, watch/关注 to warn, risk/风险 to bad."
              }
            },
            "required": [
              "headers",
              "rows"
            ],
            "additionalProperties": false
          },
          "chart": {
            "type": "object",
            "description": "Required for layout chart (bar chart). Prefer one series for a single trend or two series that share a unit; avoid dual axes.",
            "properties": {
              "labels": {
                "type": "array",
                "minItems": 1,
                "maxItems": 12,
                "description": "Category labels (at most 12 points).",
                "items": {
                  "type": "string",
                  "maxLength": 80,
                  "description": "Category label (max 80 characters)."
                }
              },
              "series": {
                "type": "array",
                "minItems": 1,
                "maxItems": 4,
                "description": "Data series; each series values length must equal labels length.",
                "items": {
                  "type": "object",
                  "properties": {
                    "name": {
                      "type": "string",
                      "maxLength": 60,
                      "description": "Series name (max 60 characters)."
                    },
                    "values": {
                      "type": "array",
                      "description": "Finite numeric values; length must equal labels length.",
                      "items": {
                        "type": "number"
                      }
                    }
                  },
                  "required": [
                    "name",
                    "values"
                  ],
                  "additionalProperties": false
                }
              },
              "unit": {
                "type": "string",
                "description": "Optional unit label (max 160 characters; short units like % or ms also suffix axis/labels)."
              },
              "caption": {
                "type": "string",
                "description": "Optional caption (max 160 characters)."
              }
            },
            "required": [
              "labels",
              "series"
            ],
            "additionalProperties": false
          },
          "compare": {
            "type": "object",
            "description": "Required for layout compare: before/after panels with aligned rows.",
            "properties": {
              "left_title": {
                "type": "string",
                "description": "Left (before) panel title (required, max 80 characters)."
              },
              "right_title": {
                "type": "string",
                "description": "Right (after) panel title (required, max 80 characters)."
              },
              "rows": {
                "type": "array",
                "minItems": 1,
                "maxItems": 6,
                "items": {
                  "type": "object",
                  "properties": {
                    "label": {
                      "type": "string",
                      "description": "Metric label (required, max 60 characters)."
                    },
                    "before": {
                      "type": "string",
                      "description": "Before value (required, max 60 characters)."
                    },
                    "after": {
                      "type": "string",
                      "description": "After value (required, max 60 characters)."
                    },
                    "delta": {
                      "type": "string",
                      "description": "Optional change chip, e.g. -46% (max 24 characters)."
                    }
                  },
                  "required": [
                    "label",
                    "before",
                    "after"
                  ],
                  "additionalProperties": false
                }
              }
            },
            "required": [
              "left_title",
              "right_title",
              "rows"
            ],
            "additionalProperties": false
          },
          "steps": {
            "type": "array",
            "minItems": 1,
            "maxItems": 4,
            "description": "Required for layout steps; ordered items (1-4). Only use when the content is truly sequential.",
            "items": {
              "type": "object",
              "properties": {
                "title": {
                  "type": "string",
                  "description": "Step title (required, max 80 characters)."
                },
                "detail": {
                  "type": "string",
                  "description": "Optional supporting detail (max 200 characters)."
                },
                "meta": {
                  "type": "string",
                  "description": "Optional target/meta label (max 60 characters)."
                }
              },
              "required": [
                "title"
              ],
              "additionalProperties": false
            }
          },
          "notes": {
            "type": "string",
            "description": "Optional speaker notes (max 1000 characters)."
          }
        },
        "required": [
          "layout"
        ],
        "additionalProperties": false
      }
    }
  },
  "required": [
    "title",
    "slides"
  ],
  "additionalProperties": false
}`)

const createSlidesWhenToUse = "当用户要求生成 PPT、幻灯片、演示文稿或汇报材料时使用：" +
	"先调用 load_skill 读取 slides_design（如果本轮可用）并遵循它组织叙事、版式与文案，再把结构化的 slides 数据渲染成可播放的演示文稿并返回访问链接。" +
	"主题支持 light（编辑感浅色）、dark（深空科技深色）与 system（默认，跟随观看者系统主题并可切换）。普通网页报告用 serve_page，不要用此工具。"

// Info — Class=write: it publishes a presentation (side-effecting) but not destructive.
func (t *CreateSlidesTool) Info(_ context.Context) (*basetool.ToolInfo, error) {
	return &basetool.ToolInfo{
		Name:         ToolNameCreateSlides,
		Description:  "Render structured slides into a polished, playable, self-contained hosted presentation (layouts: title/closing/section/statement/bullets/kpi/table/chart/columns/compare/steps; light=Editorial, dark=Midnight, system follows the viewer); return its URL to give the user. Load the slides_design skill first when available.",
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
