package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/basetool"
)

// ToolNameCreateSkill is the wire name.
const ToolNameCreateSkill = "create_skill"

// CreateSkillProposal is the normalized skill draft the tool hands to the
// approval inbox.
type CreateSkillProposal struct {
	Name               string
	Description        string
	WhenToUse          string
	Body               string
	Content            string
	ActivationMode     string
	ActivationKeywords []string
}

// SkillCreateProposer queues a custom skill creation for human approval.
type SkillCreateProposer interface {
	ProposeCreate(ctx context.Context, in CreateSkillProposal, sessionID string, userID uint64) (id string, err error)
}

// CreateSkillTool is the create_skill BaseTool.
type CreateSkillTool struct {
	proposer SkillCreateProposer
	log      *slog.Logger
}

// NewCreateSkillTool builds the tool.
func NewCreateSkillTool(p SkillCreateProposer, log *slog.Logger) *CreateSkillTool {
	if log == nil {
		log = slog.Default()
	}
	return &CreateSkillTool{proposer: p, log: log}
}

// CreateSkillSchema is the args JSON Schema.
var CreateSkillSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "name": {
      "type": "string",
      "description": "Skill name in lowercase snake_case: letters, digits and underscores, starting with a letter or digit (max 64 chars)."
    },
    "description": {
      "type": "string",
      "description": "One-line description shown to the LLM when listing skills. Required unless content is provided."
    },
    "when_to_use": {
      "type": "string",
      "description": "Optional guidance on when the LLM should pick this skill."
    },
    "body": {
      "type": "string",
      "description": "Markdown body (instructions) of the skill. Required unless content is provided."
    },
    "activation_mode": {
      "type": "string",
      "enum": ["always", "keyword"],
      "description": "Optional activation mode. keyword activates on the listed keywords."
    },
    "activation_keywords": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Keywords used when activation_mode is keyword."
    },
    "content": {
      "type": "string",
      "description": "Optional complete SKILL.md document (YAML frontmatter + markdown body). When provided it overrides the structured fields above."
    }
  },
  "required": ["name"]
}`)

const createSkillWhenToUse = "当用户希望创建新的自定义技能（SKILL.md）、把一套流程固化成可复用技能时用。" +
	"你可以直接生成完整 SKILL.md 传给 content，或填写 name / description / body 等结构化字段；" +
	"创建会在当前对话弹出确认卡片，用户批准后才落盘生效。"

// Info — Class=mutating: creating a skill changes the agent's prompt
// capabilities and always routes through human approval.
func (t *CreateSkillTool) Info(_ context.Context) (*basetool.ToolInfo, error) {
	return &basetool.ToolInfo{
		Name:         ToolNameCreateSkill,
		Description:  "Create a custom skill (SKILL.md) from the assistant's draft; queued for human approval before it is saved.",
		WhenToUse:    createSkillWhenToUse,
		Parameters:   CreateSkillSchema,
		Class:        "mutating",
		Confirmation: basetool.ConfirmationSelfManaged,
	}, nil
}

type createSkillArgs struct {
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	WhenToUse          string   `json:"when_to_use"`
	Body               string   `json:"body"`
	ActivationMode     string   `json:"activation_mode"`
	ActivationKeywords []string `json:"activation_keywords"`
	Content            string   `json:"content"`
}

// InvokableRun queues a creation proposal; it never writes the skill itself.
func (t *CreateSkillTool) InvokableRun(ctx context.Context, argsJSON string, opts ...basetool.InvokeOption) (string, error) {
	if t.proposer == nil {
		return "", fmt.Errorf("create_skill: approval inbox not wired")
	}
	var in createSkillArgs
	if err := json.Unmarshal([]byte(argsJSON), &in); err != nil {
		return "", fmt.Errorf("create_skill: bad args: %w", err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", fmt.Errorf("create_skill: name is required")
	}
	content := strings.TrimSpace(in.Content)
	if content == "" && (strings.TrimSpace(in.Description) == "" || strings.TrimSpace(in.Body) == "") {
		return "", fmt.Errorf("create_skill: description and body are required when content is omitted")
	}
	cfg := basetool.ResolveOptions(opts)
	proposal := CreateSkillProposal{
		Name:               name,
		Description:        strings.TrimSpace(in.Description),
		WhenToUse:          strings.TrimSpace(in.WhenToUse),
		Body:               in.Body,
		Content:            in.Content,
		ActivationMode:     strings.TrimSpace(in.ActivationMode),
		ActivationKeywords: in.ActivationKeywords,
	}
	id, err := t.proposer.ProposeCreate(ctx, proposal, basetool.SessionIDFromContext(ctx), cfg.UserID)
	if err != nil {
		return "", fmt.Errorf("create_skill: propose: %w", err)
	}
	out := map[string]any{
		"status":      "pending_approval",
		"approval_id": id,
		"name":        name,
		"message":     "An interactive confirmation card is now shown inline in this conversation. Do NOT tell the user to open any page or menu; reply with one short sentence saying creating this skill needs the user's confirmation in this conversation.",
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}
