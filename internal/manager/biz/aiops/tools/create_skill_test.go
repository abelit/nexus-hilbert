package tools

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/basetool"
)

type recCreateProposer struct {
	in      CreateSkillProposal
	session string
	userID  uint64
	calls   int
}

func (r *recCreateProposer) ProposeCreate(_ context.Context, in CreateSkillProposal, sessionID string, userID uint64) (string, error) {
	r.in = in
	r.session = sessionID
	r.userID = userID
	r.calls++
	return "approval-create-1", nil
}

func TestCreateSkillTool_StructuredPropose(t *testing.T) {
	p := &recCreateProposer{}
	tool := NewCreateSkillTool(p, slog.Default())
	ctx := basetool.WithSessionID(context.Background(), "sess-7")
	out, err := tool.InvokableRun(ctx, `{"name":"my_skill","description":"desc","when_to_use":"when","body":"# Body","activation_mode":"keyword","activation_keywords":["a","b"]}`, basetool.WithUserID(42))
	if err != nil {
		t.Fatalf("InvokableRun: %v", err)
	}
	if !strings.Contains(out, `"status":"pending_approval"`) || !strings.Contains(out, `"approval_id":"approval-create-1"`) {
		t.Fatalf("output = %s", out)
	}
	if p.calls != 1 || p.session != "sess-7" || p.userID != 42 {
		t.Fatalf("calls=%d session=%q user=%d", p.calls, p.session, p.userID)
	}
	if p.in.Name != "my_skill" || p.in.Description != "desc" || p.in.WhenToUse != "when" || p.in.Body != "# Body" || p.in.ActivationMode != "keyword" || len(p.in.ActivationKeywords) != 2 {
		t.Fatalf("proposal = %+v", p.in)
	}
}

func TestCreateSkillTool_ContentTakesPrecedenceAndValidation(t *testing.T) {
	p := &recCreateProposer{}
	tool := NewCreateSkillTool(p, slog.Default())
	raw := "---\nname: raw_skill\ndescription: raw\n---\n\n# Raw\n"
	out, err := tool.InvokableRun(context.Background(), `{"name":"raw_skill","content":`+quoteJSON(raw)+`}`)
	if err != nil {
		t.Fatalf("content-only invoke: %v", err)
	}
	if !strings.Contains(out, "pending_approval") || p.in.Content != raw {
		t.Fatalf("out=%s proposal=%+v", out, p.in)
	}
	if _, err := tool.InvokableRun(context.Background(), `{"description":"d","body":"b"}`); err == nil {
		t.Fatal("missing name should error")
	}
	if _, err := tool.InvokableRun(context.Background(), `{"name":"only_name"}`); err == nil {
		t.Fatal("missing content and description/body should error")
	}
	if _, err := tool.InvokableRun(context.Background(), `{"name":"only_desc","description":"d"}`); err == nil {
		t.Fatal("missing body without content should error")
	}
	if p.calls != 1 {
		t.Fatalf("invalid calls reached proposer: %d", p.calls)
	}
}

func TestCreateSkillTool_Info(t *testing.T) {
	tool := NewCreateSkillTool(&recCreateProposer{}, slog.Default())
	info, err := tool.Info(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != ToolNameCreateSkill || info.Class != "mutating" || info.Confirmation != basetool.ConfirmationSelfManaged {
		t.Fatalf("info = %+v", info)
	}
	if !strings.Contains(string(info.Parameters), `"content"`) || !strings.Contains(string(info.Parameters), `"activation_mode"`) {
		t.Fatalf("schema = %s", string(info.Parameters))
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
