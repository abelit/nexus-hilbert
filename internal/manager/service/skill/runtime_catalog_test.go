package skill

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	chatruntime "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/runtime/v3/chatruntime"
)

func TestRuntimeCatalog_CustomSkillSourceAndEditable(t *testing.T) {
	reg := chatruntime.NewSkillRegistry()
	reg.Add(&chatruntime.Skill{Name: "my_custom", Description: "custom"})
	reg.Add(&chatruntime.Skill{Name: "other_skill", Description: "other"})

	catalog := RuntimeCatalog(reg, func(context.Context) map[string]string {
		return map[string]string{"my_custom": "manual"}
	})
	items := catalog(context.Background())
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	byKey := map[string]int{}
	for i, it := range items {
		byKey[it.Key] = i
	}
	custom := items[byKey["my_custom"]]
	if !custom.Editable || custom.Source != "manual" {
		t.Fatalf("custom item = %+v, want editable manual", custom)
	}
	other := items[byKey["other_skill"]]
	if other.Editable || other.Source != "builtin" {
		t.Fatalf("other item = %+v, want non-editable builtin", other)
	}
}

func TestRuntimeCatalog_NilSourceResolverFallsBackToBuiltin(t *testing.T) {
	reg := chatruntime.NewSkillRegistry()
	reg.Add(&chatruntime.Skill{Name: "plain", Description: "d"})
	items := RuntimeCatalog(reg, nil)(context.Background())
	if len(items) != 1 || items[0].Editable || items[0].Source != "builtin" {
		t.Fatalf("items = %+v", items)
	}
}

func TestRuntimeCatalog_ParamsMarshalAsEmptyArray(t *testing.T) {
	reg := chatruntime.NewSkillRegistry()
	reg.Add(&chatruntime.Skill{Name: "plain", Description: "d"})
	items := RuntimeCatalog(reg, nil)(context.Background())
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	if items[0].Params == nil {
		t.Fatalf("Params is nil; detail modal expects an array")
	}
	b, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"params":[]`) {
		t.Fatalf("marshaled item = %s, want params []", string(b))
	}
}
