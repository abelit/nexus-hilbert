package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/marketplace"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	skillcore "github.com/abelit/nexus-hilbert/internal/skill"
)

func testSha256Content(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestCreateCustomSkill_StructuredWritesFileAndReloads(t *testing.T) {
	uc, repo, sk, _, systemRoot, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, TenantID: 0, Role: "admin"}

	view, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{
		Name:        "my_skill",
		Description: "does things",
		WhenToUse:   "when testing",
		Activation:  CustomSkillActivation{Mode: "keyword", Keywords: []string{"test"}},
		Body:        "# My Skill\n\nDo it.\n",
	})
	if err != nil {
		t.Fatalf("CreateCustomSkill: %v", err)
	}
	if view.Name != "my_skill" || view.Source != SourceManual {
		t.Fatalf("view = %+v", view)
	}
	if !strings.Contains(view.Content, "name: my_skill") || !strings.Contains(view.Content, "Do it.") {
		t.Fatalf("content = %q", view.Content)
	}
	path := filepath.Join(systemRoot, "my_skill", "SKILL.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}
	if string(raw) != view.Content {
		t.Fatalf("file content != returned content")
	}
	row, err := repo.GetByPackID(ctx, 0, "my_skill")
	if err != nil {
		t.Fatalf("GetByPackID: %v", err)
	}
	if row.Source != SourceManual || row.InstallPath != filepath.Join(systemRoot, "my_skill") {
		t.Fatalf("row = %+v", row)
	}
	if row.ManifestSHA256 == "" || row.ManifestSHA256 != testSha256Content(view.Content) {
		t.Fatalf("manifest sha = %q, want %q", row.ManifestSHA256, testSha256Content(view.Content))
	}
	if len(sk.roots) == 0 {
		t.Fatalf("skill registry not reloaded")
	}
	found := false
	for _, s := range sk.skills {
		if s.Name == "my_skill" {
			found = true
		}
	}
	if !found {
		t.Fatalf("skill not loaded after reload: %+v", sk.skills)
	}
}

func TestCreateCustomSkill_RawContentVerbatim(t *testing.T) {
	uc, _, _, _, systemRoot, _ := newTestUC(t)
	caller := Caller{UserID: 1, Role: "admin"}
	raw := "---\nname: raw_skill\ndescription: raw desc\n---\n\n# Raw Skill\n\nExact body.\n"
	view, err := uc.CreateCustomSkill(context.Background(), caller, CustomSkillInput{
		Name:    "raw_skill",
		Content: raw,
	})
	if err != nil {
		t.Fatalf("CreateCustomSkill raw: %v", err)
	}
	if view.Content != raw {
		t.Fatalf("content changed: %q", view.Content)
	}
	onDisk, err := os.ReadFile(filepath.Join(systemRoot, "raw_skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(onDisk) != raw {
		t.Fatalf("on-disk content = %q, want verbatim %q", string(onDisk), raw)
	}
}

func TestCreateCustomSkill_RejectsBadNameCollisionAndRawNameMismatch(t *testing.T) {
	uc, _, _, _, systemRoot, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}

	for _, name := range []string{"Bad", "a-b", "../x", "a/b"} {
		if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: name, Description: "d", Body: "b"}); err == nil {
			t.Fatalf("name %q: expected error", name)
		}
	}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "dup", Description: "d", Body: "b"}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "dup", Description: "d", Body: "b"}); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("duplicate create error = %v, want ErrConflict", err)
	}
	raw := "---\nname: other_skill\ndescription: raw\n---\n\n# Other\n"
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "mismatch", Content: raw}); err == nil {
		t.Fatal("raw content name mismatch: expected error")
	}
	if _, err := os.Stat(filepath.Join(systemRoot, "mismatch")); !os.IsNotExist(err) {
		t.Fatalf("mismatch directory should not exist, stat err=%v", err)
	}
	// Non-admin rejected too.
	if _, err := uc.CreateCustomSkill(ctx, Caller{UserID: 2, Role: "user"}, CustomSkillInput{Name: "user_skill", Description: "d", Body: "b"}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("non-admin create error = %v, want ErrForbidden", err)
	}
}

func TestUpdateCustomSkill_PreservesUnknownFrontmatter(t *testing.T) {
	uc, repo, _, _, systemRoot, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}
	raw := `---
name: keep_fields
description: old desc
version: 1.2.3
tools:
  - name: probe
    impl: builtin:probe
    class: read
    description: Probe.
metadata:
  requires:
    bins: [jq]
    credentials:
      - slot: api
        env: API_KEY
---
old body
`
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "keep_fields", Content: raw}); err != nil {
		t.Fatalf("create raw: %v", err)
	}
	before, _ := repo.GetByPackID(ctx, 0, "keep_fields")
	view, err := uc.UpdateCustomSkill(ctx, caller, "keep_fields", CustomSkillInput{
		Description: "new desc",
		WhenToUse:   "when updating",
		Body:        "# New Body\n\nupdated text\n",
	})
	if err != nil {
		t.Fatalf("UpdateCustomSkill: %v", err)
	}
	for _, want := range []string{"version: 1.2.3", "tools:", "credentials:", "bins:", "slot: api", "env: API_KEY", "description: new desc", "when_to_use: when updating", "updated text"} {
		if !strings.Contains(view.Content, want) {
			t.Fatalf("updated content missing %q:\n%s", want, view.Content)
		}
	}
	if strings.Contains(view.Content, "old body") {
		t.Fatalf("old body not replaced:\n%s", view.Content)
	}
	onDisk, _ := os.ReadFile(filepath.Join(systemRoot, "keep_fields", "SKILL.md"))
	if string(onDisk) != view.Content {
		t.Fatalf("on-disk content != returned content")
	}
	after, _ := repo.GetByPackID(ctx, 0, "keep_fields")
	if after.ManifestSHA256 == before.ManifestSHA256 || after.ManifestSHA256 != testSha256Content(view.Content) {
		t.Fatalf("manifest sha not updated: before=%q after=%q want=%q", before.ManifestSHA256, after.ManifestSHA256, testSha256Content(view.Content))
	}
}

func TestUpdateAndDeleteCustomSkill_RejectThirdPartySource(t *testing.T) {
	uc, repo, _, _, systemRoot, _ := newTestUC(t)
	ctx := context.Background()
	dir := filepath.Join(systemRoot, "third_party")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: third_party\ndescription: d\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, &model.InstalledPack{
		TenantID: 0, PackID: "third_party", Source: "git", InstallPath: dir,
		ManifestSHA256: "abc", SignatureState: model.SigStateUnsigned,
	}); err != nil {
		t.Fatal(err)
	}
	caller := Caller{UserID: 1, Role: "admin"}
	if _, err := uc.UpdateCustomSkill(ctx, caller, "third_party", CustomSkillInput{Description: "x", Body: "y"}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("update third party error = %v, want ErrForbidden", err)
	}
	if err := uc.DeleteCustomSkill(ctx, caller, "third_party"); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("delete third party error = %v, want ErrForbidden", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		t.Fatalf("third-party file removed: %v", err)
	}
}

func TestDeleteCustomSkill_RemovesDirRowAndReloads(t *testing.T) {
	uc, repo, sk, _, systemRoot, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "temp_skill", Description: "d", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := uc.DeleteCustomSkill(ctx, caller, "temp_skill"); err != nil {
		t.Fatalf("DeleteCustomSkill: %v", err)
	}
	if _, err := os.Stat(filepath.Join(systemRoot, "temp_skill")); !os.IsNotExist(err) {
		t.Fatalf("dir still exists, stat err=%v", err)
	}
	if _, err := repo.GetByPackID(ctx, 0, "temp_skill"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("row still present: err=%v", err)
	}
	for _, s := range sk.skills {
		if s.Name == "temp_skill" {
			t.Fatalf("skill still in registry after delete")
		}
	}
	if err := uc.DeleteCustomSkill(ctx, caller, "temp_skill"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("second delete error = %v, want ErrNotFound", err)
	}
}

func TestGetCustomSkill_ReturnsRawAndFields(t *testing.T) {
	uc, _, _, _, _, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}
	raw := "---\nname: view_skill\ndescription: desc\nwhen_to_use: use\r\n  when needed\nactivation:\n  mode: keyword\n  keywords: [alpha, beta]\n---\n\n# Body\n\nContent.\n"
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "view_skill", Content: raw}); err != nil {
		t.Fatalf("create: %v", err)
	}
	view, err := uc.GetCustomSkill(ctx, caller, "view_skill")
	if err != nil {
		t.Fatalf("GetCustomSkill: %v", err)
	}
	if view.Content != raw || view.Name != "view_skill" || view.Description != "desc" {
		t.Fatalf("view = %+v", view)
	}
	if view.Activation.Mode != "keyword" || len(view.Activation.Keywords) != 2 {
		t.Fatalf("activation = %+v", view.Activation)
	}
	if !strings.Contains(view.Body, "# Body") || strings.Contains(view.Body, "---") {
		t.Fatalf("body = %q", view.Body)
	}
}

func TestCustomSkillSources_OnlyManualAndAI(t *testing.T) {
	uc, repo, _, _, _, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "manual_one", Description: "d", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "ai_one", Description: "d", Body: "b", Source: SourceAI}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, &model.InstalledPack{
		TenantID: 0, PackID: "third_party", Source: "git", InstallPath: "/tmp/x",
		ManifestSHA256: "abc", SignatureState: model.SigStateUnsigned, InstalledAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	sources, err := uc.CustomSkillSources(ctx)
	if err != nil {
		t.Fatalf("CustomSkillSources: %v", err)
	}
	if len(sources) != 2 || sources["manual_one"] != SourceManual || sources["ai_one"] != SourceAI {
		t.Fatalf("sources = %+v", sources)
	}
}

func TestCreateGetUpdateCustomSkill_RoundTripStable(t *testing.T) {
	uc, _, _, _, _, _ := newTestUC(t)
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}
	created, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{
		Name:        "round_trip",
		Description: "desc",
		WhenToUse:   "when needed",
		Activation:  CustomSkillActivation{Mode: "keyword", Keywords: []string{"alpha"}},
		Body:        "# Body\n\nHello.\n",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	view, err := uc.GetCustomSkill(ctx, caller, "round_trip")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.HasPrefix(view.Body, "\n") {
		t.Fatalf("body has leading newline: %q", view.Body)
	}
	updated, err := uc.UpdateCustomSkill(ctx, caller, "round_trip", CustomSkillInput{
		Description: view.Description,
		WhenToUse:   view.WhenToUse,
		Activation:  view.Activation,
		Body:        view.Body,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Content != created.Content {
		t.Fatalf("no-op update drifted content:\ncreated=%q\nupdated=%q", created.Content, updated.Content)
	}
}

type customTestSkillExecutor struct{ key string }

func (e customTestSkillExecutor) Metadata() skillcore.Metadata {
	return skillcore.Metadata{Key: e.key, Name: e.key, Description: "builtin", Class: skillcore.ClassSafe, Scope: skillcore.ScopeManager}
}
func (e customTestSkillExecutor) Execute(context.Context, json.RawMessage) (json.RawMessage, error) {
	return nil, nil
}

func TestCreateCustomSkill_RejectsBuiltinRegistryAndInstalledPackSkillNames(t *testing.T) {
	ctx := context.Background()
	caller := Caller{UserID: 1, Role: "admin"}

	// Installed pack shipping a skill whose name differs from pack_id.
	uc, _, _, _, _, tmp := newTestUC(t)
	src := filepath.Join(tmp, "src-pack")
	writeTestPack(t, src, "etcd-tools")
	if _, err := uc.Install(ctx, caller, Source{Type: SourceTypeLocal, Path: filepath.Join(src, "etcd-tools")}); err != nil {
		t.Fatalf("install pack: %v", err)
	}
	if _, err := uc.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: "test_skill", Description: "d", Body: "b"}); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("installed pack skill collision error = %v, want ErrConflict", err)
	}

	// Builtin skillcore collision.
	builtinKey := "builtin_collision_test_skill"
	skillcore.Register(customTestSkillExecutor{key: builtinKey})
	uc2, _, _, _, _, _ := newTestUC(t)
	if _, err := uc2.CreateCustomSkill(ctx, caller, CustomSkillInput{Name: builtinKey, Description: "d", Body: "b"}); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("builtin skill collision error = %v, want ErrConflict", err)
	}
}
