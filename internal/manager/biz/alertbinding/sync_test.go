package alertbinding_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
)

func syncDef(app string) string {
	return fmt.Sprintf(`{
  "match": {"receiver": "prod", "labels": [{"path": "labels.severity", "op": "eq", "value": "critical"}]},
  "target": {"app": %q, "form_uuid": "FORM-1"},
  "fields": [{"field": "textField_title", "label": "Title", "type": "text", "path": "annotations.title"}],
  "events": {"fired": {"action": "start_instance"}, "resolved": {"action": "update_instance"}}
}`, app)
}

func syncDefWithDisplay(app string) string {
	return fmt.Sprintf(`{
  "match": {"receiver": "prod", "labels": [{"path": "labels.severity", "op": "eq", "value": "critical"}]},
  "target": {"app": %q, "form_uuid": "FORM-HIGH"},
  "fields": [{"field": "textField_title", "label": "Title", "type": "text", "path": "annotations.title"}],
  "events": {"fired": {"action": "start_instance"}, "resolved": {"action": "update_instance"}},
  "display": {
    "federation_kind": "external_alert",
    "columns": [{"column_key": "alert_title", "field": "textField_title", "label_zh": "告警标题", "label_en": "Alert title", "render": "text", "position": 10}]
  }
}`, app)
}

func TestSyncBeforeFirstPublishIsUninitialized(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "draft-only", syncDef("draft_only_app"), 10)

	before := time.Now().Add(-time.Minute)
	snap, err := uc.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if snap.Initialized {
		t.Fatal("Initialized = true before first publish")
	}
	if want := currentRevision(t, repo); snap.Revision != want {
		t.Fatalf("Revision = %d, want meta revision %d", snap.Revision, want)
	}
	if len(snap.Bindings) != 0 {
		t.Fatalf("Bindings = %+v, want no bindings before publish", snap.Bindings)
	}
	if snap.GeneratedAt.IsZero() || snap.GeneratedAt.Before(before) || snap.GeneratedAt.After(time.Now().Add(time.Minute)) {
		t.Fatalf("GeneratedAt = %v, want current time", snap.GeneratedAt)
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if !strings.Contains(string(raw), `"bindings":[]`) {
		t.Fatalf("empty snapshot must encode bindings as []: %s", raw)
	}
}

func TestSyncSnapshotIncludesPublishedAndDisabledAndExcludesDraftOnly(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()

	mustCreateBinding(t, uc, "draft-only", syncDef("draft_only_app"), 100)
	mustCreateBinding(t, uc, "low", syncDef("low_app"), 1)
	mustCreateBinding(t, uc, "high", syncDef("high_app_v1"), 10)
	mustCreateBinding(t, uc, "disabled", syncDef("disabled_app"), 5)
	mustCreateBinding(t, uc, "deleted", syncDef("deleted_app"), 20)

	for _, key := range []string{"low", "high", "disabled", "deleted"} {
		if _, err := uc.Publish(ctx, key, 7); err != nil {
			t.Fatalf("Publish(%q): %v", key, err)
		}
	}
	if _, err := uc.Update(ctx, "high", biz.UpdateInput{Draft: json.RawMessage(syncDefWithDisplay("high_app_v2"))}, 8); err != nil {
		t.Fatalf("Update high draft v2: %v", err)
	}
	if _, err := uc.Publish(ctx, "high", 8); err != nil {
		t.Fatalf("Publish high v2: %v", err)
	}
	// Unpublished draft after the active version must never reach the snapshot.
	if _, err := uc.Update(ctx, "high", biz.UpdateInput{Draft: json.RawMessage(syncDef("high_app_unpublished_draft"))}, 9); err != nil {
		t.Fatalf("Update high draft unpublished: %v", err)
	}
	if _, err := uc.Update(ctx, "disabled", biz.UpdateInput{Enabled: boolPtr(false)}, 9); err != nil {
		t.Fatalf("Disable binding: %v", err)
	}
	if err := uc.Delete(ctx, "deleted"); err != nil {
		t.Fatalf("Delete binding: %v", err)
	}

	snap, err := uc.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !snap.Initialized {
		t.Fatal("Initialized = false after publishes")
	}
	if want := currentRevision(t, repo); snap.Revision != want {
		t.Fatalf("Revision = %d, want meta revision %d", snap.Revision, want)
	}
	if len(snap.Bindings) != 3 {
		t.Fatalf("Bindings = %+v, want 3 published bindings", snap.Bindings)
	}

	wantOrder := []string{"high", "disabled", "low"}
	for i, want := range wantOrder {
		if snap.Bindings[i].Key != want {
			t.Fatalf("Bindings[%d].Key = %q, want %q (all=%+v)", i, snap.Bindings[i].Key, want, snap.Bindings)
		}
	}

	high := snap.Bindings[0]
	if high.Name != "high" || !high.Enabled || high.Priority != 10 || high.Version != 2 {
		t.Fatalf("high binding = %+v", high)
	}
	if !strings.Contains(string(high.Definition), `"high_app_v2"`) {
		t.Fatalf("high definition = %s, want active v2", high.Definition)
	}
	if strings.Contains(string(high.Definition), `"high_app_v1"`) || strings.Contains(string(high.Definition), "high_app_unpublished_draft") {
		t.Fatalf("high definition leaked old or draft content: %s", high.Definition)
	}

	disabled := snap.Bindings[1]
	if disabled.Key != "disabled" || disabled.Name != "disabled" || disabled.Enabled || disabled.Priority != 5 || disabled.Version != 1 {
		t.Fatalf("disabled binding = %+v", disabled)
	}
	if !strings.Contains(string(disabled.Definition), `"disabled_app"`) {
		t.Fatalf("disabled definition = %s", disabled.Definition)
	}

	low := snap.Bindings[2]
	if low.Name != "low" || !low.Enabled || low.Priority != 1 || low.Version != 1 {
		t.Fatalf("low binding = %+v", low)
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var decoded struct {
		Revision    int64                        `json:"revision"`
		Initialized bool                         `json:"initialized"`
		GeneratedAt time.Time                    `json:"generated_at"`
		Bindings    []map[string]json.RawMessage `json:"bindings"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal snapshot %s: %v", raw, err)
	}
	if decoded.Revision != snap.Revision || !decoded.Initialized || decoded.GeneratedAt.IsZero() {
		t.Fatalf("decoded snapshot header = %+v", decoded)
	}
	if len(decoded.Bindings) != 3 {
		t.Fatalf("decoded bindings = %+v", decoded.Bindings)
	}
	for i, binding := range decoded.Bindings {
		for _, field := range []string{"key", "name", "enabled", "priority", "version", "match", "target", "fields", "events"} {
			if _, ok := binding[field]; !ok {
				t.Fatalf("bindings[%d] missing %q: %v", i, field, binding)
			}
		}
		for _, forbidden := range []string{"definition", "draft"} {
			if _, ok := binding[forbidden]; ok {
				t.Fatalf("bindings[%d] must not expose %q", i, forbidden)
			}
		}
	}
	if _, ok := decoded.Bindings[0]["display"]; !ok {
		t.Fatalf("high binding missing display: %v", decoded.Bindings[0])
	}

	var roundTrip biz.SyncSnapshot
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal snapshot into SyncSnapshot: %v", err)
	}
	if len(roundTrip.Bindings) != 3 || roundTrip.Bindings[0].Key != "high" ||
		roundTrip.Bindings[0].Version != 2 {
		t.Fatalf("round-trip snapshot = %+v", roundTrip)
	}
	if !strings.Contains(string(roundTrip.Bindings[0].Definition), `"high_app_v2"`) {
		t.Fatalf("round-trip definition = %s", roundTrip.Bindings[0].Definition)
	}
}
