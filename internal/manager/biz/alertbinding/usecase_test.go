package alertbinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alertbinding/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

const validDraft = `{
  "match": {"receiver": "prod", "labels": [{"path": "labels.severity", "op": "eq", "value": "critical"}]},
  "target": {"app": "prod_app", "form_uuid": "FORM-1"},
  "fields": [{"field": "textField_title", "label": "Title", "type": "text", "path": "annotations.title"}],
  "events": {"fired": {"action": "start_instance"}, "resolved": {"action": "update_instance"}}
}`

func newTestUsecase(t *testing.T) (*biz.Usecase, *store.Repo) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	repo := store.NewRepo(db)
	uc := biz.NewUsecase(repo, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return uc, repo
}

func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }
func intPtr(v int) *int       { return &v }

func currentRevision(t *testing.T, repo *store.Repo) int64 {
	t.Helper()
	meta, _, _, err := repo.SyncRows(context.Background())
	if err != nil {
		t.Fatalf("SyncRows: %v", err)
	}
	return meta.Revision
}

func mustCreateBinding(t *testing.T, uc *biz.Usecase, key, draft string, priority int) *biz.BindingView {
	t.Helper()
	view, err := uc.Create(context.Background(), biz.CreateInput{
		Key: key, Name: key, Enabled: true, Priority: priority, Draft: json.RawMessage(draft),
	}, 7)
	if err != nil {
		t.Fatalf("Create(%q): %v", key, err)
	}
	return view
}

func TestCreateValidatesKeyAndDraft(t *testing.T) {
	uc, _ := newTestUsecase(t)
	ctx := context.Background()

	// Draft validation on create is structural only, so an incomplete draft is
	// accepted even though it could not be published.
	view, err := uc.Create(ctx, biz.CreateInput{
		Key:      "prod-alerts",
		Name:     "Production alerts",
		Enabled:  true,
		Priority: 10,
		Draft:    json.RawMessage(`{"match":{}}`),
	}, 7)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if view.Key != "prod-alerts" || view.Name != "Production alerts" || !view.Enabled || view.Priority != 10 {
		t.Fatalf("view = %+v", view)
	}
	if view.ActiveVersion != 0 {
		t.Fatalf("active_version = %d, want 0", view.ActiveVersion)
	}
	if view.UpdatedAt.IsZero() {
		t.Fatal("updated_at not populated")
	}

	maxKey := strings.Repeat("a", 64)
	if _, err := uc.Create(ctx, biz.CreateInput{Key: maxKey, Draft: json.RawMessage(`{"match":{}}`)}, 7); err != nil {
		t.Fatalf("Create 64-char key: %v", err)
	}

	badKeys := []string{"", "Bad", "-lead", "under_score", "has space", "dot.key", "slash/key", strings.Repeat("a", 65)}
	for _, key := range badKeys {
		_, err := uc.Create(ctx, biz.CreateInput{Key: key, Draft: json.RawMessage(`{"match":{}}`)}, 7)
		if !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("Create key %q err = %v, want ErrInvalid", key, err)
		}
	}

	badDrafts := []string{
		``,
		`{`,
		`[]`,
		`{"unknown":true}`,
		`{"match":{"labels":[{"path":"labels.severity","op":"eq","values":["x"]}]}}`,
	}
	for i, draft := range badDrafts {
		_, err := uc.Create(ctx, biz.CreateInput{Key: fmt.Sprintf("bad-draft-%d", i), Draft: json.RawMessage(draft)}, 7)
		var verr *model.ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) == 0 {
			t.Errorf("Create draft %q err = %v, want ValidationError", draft, err)
		}
		if !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("Create draft %q err = %v, want ErrInvalid", draft, err)
		}
	}

	if _, err := uc.Create(ctx, biz.CreateInput{Key: "prod-alerts", Draft: json.RawMessage(`{"match":{}}`)}, 7); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}
}

func TestCreateRejectsReservedKeys(t *testing.T) {
	uc, _ := newTestUsecase(t)
	ctx := context.Background()

	for _, key := range []string{"sync", "preview", "capabilities", "fired", "resolved"} {
		_, err := uc.Create(ctx, biz.CreateInput{Key: key, Draft: json.RawMessage(`{"match":{}}`)}, 7)
		if !errors.Is(err, errs.ErrInvalid) {
			t.Errorf("Create reserved key %q err = %v, want ErrInvalid", key, err)
			continue
		}
		if !strings.Contains(err.Error(), "reserved") {
			t.Errorf("Create reserved key %q err = %v, want reserved message", key, err)
		}
	}

	// A key that merely starts with a reserved word remains allowed.
	for _, key := range []string{"sync-prod", "fired-prod", "resolved-prod"} {
		if _, err := uc.Create(ctx, biz.CreateInput{Key: key, Draft: json.RawMessage(`{"match":{}}`)}, 7); err != nil {
			t.Fatalf("Create %s: %v", key, err)
		}
	}
}

func TestUpdateUnchangedMetaWithDraftDoesNotBumpRevision(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "prod-alerts", `{"match":{}}`, 10)

	before := currentRevision(t, repo)
	newDraft := `{"match":{"receiver":"ui-save"}}`
	updated, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{
		Name:     strPtr("prod-alerts"),
		Enabled:  boolPtr(true),
		Priority: intPtr(10),
		Draft:    json.RawMessage(newDraft),
	}, 8)
	if err != nil {
		t.Fatalf("Update identical meta: %v", err)
	}
	if updated.Name != "prod-alerts" || !updated.Enabled || updated.Priority != 10 {
		t.Fatalf("updated = %+v", updated)
	}
	if got := currentRevision(t, repo); got != before {
		t.Fatalf("revision after identical meta + changed draft = %d, want %d", got, before)
	}
	detail, err := uc.Get(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(detail.Draft) != newDraft {
		t.Fatalf("draft = %s, want %s", detail.Draft, newDraft)
	}

	updated, err = uc.Update(ctx, "prod-alerts", biz.UpdateInput{
		Name:     strPtr("Renamed"),
		Enabled:  boolPtr(true),
		Priority: intPtr(10),
		Draft:    json.RawMessage(newDraft),
	}, 9)
	if err != nil {
		t.Fatalf("Update changed meta: %v", err)
	}
	if updated.Name != "Renamed" {
		t.Fatalf("updated = %+v", updated)
	}
	if got := currentRevision(t, repo); got != before+1 {
		t.Fatalf("revision after changed meta = %d, want %d", got, before+1)
	}
}

func TestUpdateDraftOnlyDoesNotChangeRevision(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "prod-alerts", `{"match":{}}`, 10)

	before := currentRevision(t, repo)
	newDraft := `{"match":{"receiver":"draft-only"}}`
	updated, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{Draft: json.RawMessage(newDraft)}, 8)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Name != "prod-alerts" || !updated.Enabled || updated.Priority != 10 {
		t.Fatalf("omitted meta fields changed: %+v", updated)
	}
	if got := currentRevision(t, repo); got != before {
		t.Fatalf("revision after draft-only update = %d, want %d", got, before)
	}
	detail, err := uc.Get(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(detail.Draft) != newDraft {
		t.Fatalf("draft = %s, want %s", detail.Draft, newDraft)
	}
}

func TestUpdateEnabledAndPriorityBumpRevision(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "prod-alerts", `{"match":{}}`, 10)

	before := currentRevision(t, repo)
	updated, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{Enabled: boolPtr(false)}, 8)
	if err != nil {
		t.Fatalf("Update enabled: %v", err)
	}
	if updated.Enabled {
		t.Fatalf("enabled = %v, want false", updated.Enabled)
	}
	if got := currentRevision(t, repo); got != before+1 {
		t.Fatalf("revision after enabled update = %d, want %d", got, before+1)
	}

	before = currentRevision(t, repo)
	updated, err = uc.Update(ctx, "prod-alerts", biz.UpdateInput{Priority: intPtr(99)}, 9)
	if err != nil {
		t.Fatalf("Update priority: %v", err)
	}
	if updated.Priority != 99 || updated.Name != "prod-alerts" || updated.Enabled {
		t.Fatalf("updated = %+v", updated)
	}
	if got := currentRevision(t, repo); got != before+1 {
		t.Fatalf("revision after priority update = %d, want %d", got, before+1)
	}

	before = currentRevision(t, repo)
	updated, err = uc.Update(ctx, "prod-alerts", biz.UpdateInput{Name: strPtr("Renamed")}, 10)
	if err != nil {
		t.Fatalf("Update name: %v", err)
	}
	if updated.Name != "Renamed" || updated.Priority != 99 || updated.Enabled {
		t.Fatalf("updated = %+v", updated)
	}
	if got := currentRevision(t, repo); got != before+1 {
		t.Fatalf("revision after name update = %d, want %d", got, before+1)
	}
}

func TestUpdateRejectsInvalidDraftWithoutMutating(t *testing.T) {
	uc, repo := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "prod-alerts", `{"match":{}}`, 10)
	before := currentRevision(t, repo)

	_, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{
		Enabled: boolPtr(false),
		Draft:   json.RawMessage(`{"unknown":true}`),
	}, 8)
	var verr *model.ValidationError
	if !errors.As(err, &verr) || len(verr.Errors) == 0 {
		t.Fatalf("Update invalid draft err = %v, want ValidationError", err)
	}
	detail, err := uc.Get(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !detail.Enabled || string(detail.Draft) != `{"match":{}}` {
		t.Fatalf("binding mutated after rejected update: %+v", detail)
	}
	if got := currentRevision(t, repo); got != before {
		t.Fatalf("revision after rejected update = %d, want %d", got, before)
	}

	if _, err := uc.Update(ctx, "missing", biz.UpdateInput{Enabled: boolPtr(false)}, 8); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Update missing err = %v, want ErrNotFound", err)
	}
}

func TestPublishValidatesFullAndIncrementsVersion(t *testing.T) {
	uc, _ := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "prod-alerts", `{"match":{}}`, 10)

	_, err := uc.Publish(ctx, "prod-alerts", 9)
	var verr *model.ValidationError
	if !errors.As(err, &verr) || len(verr.Errors) == 0 {
		t.Fatalf("Publish incomplete draft err = %v, want ValidationError", err)
	}
	if !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("Publish incomplete draft err = %v, want ErrInvalid", err)
	}
	fields := map[string]bool{}
	for _, fe := range verr.Errors {
		fields[fe.Field] = true
	}
	if !fields["target.app"] || !fields["fields"] {
		t.Fatalf("validation errors = %+v, want target.app and fields", verr.Errors)
	}
	if _, err := uc.GetVersion(ctx, "prod-alerts", 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetVersion after failed publish err = %v, want ErrNotFound", err)
	}
	detail, err := uc.Get(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.ActiveVersion != 0 || len(detail.Versions) != 0 {
		t.Fatalf("failed publish created version: %+v", detail)
	}

	if _, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{Draft: json.RawMessage(validDraft)}, 8); err != nil {
		t.Fatalf("Update valid draft: %v", err)
	}
	version, err := uc.Publish(ctx, "prod-alerts", 9)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if version != 1 {
		t.Fatalf("first version = %d, want 1", version)
	}

	detail, err = uc.Get(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.ActiveVersion != 1 {
		t.Fatalf("active_version = %d, want 1", detail.ActiveVersion)
	}
	if strings.TrimSpace(string(detail.Definition)) != strings.TrimSpace(validDraft) {
		t.Fatalf("definition = %s, want %s", detail.Definition, validDraft)
	}
	if len(detail.Versions) != 1 || detail.Versions[0].Version != 1 || detail.Versions[0].PublishedBy != 9 {
		t.Fatalf("versions summary = %+v", detail.Versions)
	}
	if detail.Versions[0].PublishedAt.IsZero() {
		t.Fatalf("published_at not set: %+v", detail.Versions[0])
	}
	if len(detail.Versions[0].Definition) != 0 {
		t.Fatalf("versions summary should omit definition: %s", detail.Versions[0].Definition)
	}

	secondDraft := strings.Replace(validDraft, `"app": "prod_app"`, `"app": "prod_app_v2"`, 1)
	if _, err := uc.Update(ctx, "prod-alerts", biz.UpdateInput{Draft: json.RawMessage(secondDraft)}, 10); err != nil {
		t.Fatalf("Update second draft: %v", err)
	}
	version, err = uc.Publish(ctx, "prod-alerts", 10)
	if err != nil {
		t.Fatalf("Publish #2: %v", err)
	}
	if version != 2 {
		t.Fatalf("second version = %d, want 2", version)
	}

	versions, err := uc.ListVersions(ctx, "prod-alerts")
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(versions) != 2 || versions[0].Version != 1 || versions[1].Version != 2 {
		t.Fatalf("versions = %+v", versions)
	}
	v2, err := uc.GetVersion(ctx, "prod-alerts", 2)
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if !strings.Contains(string(v2.Definition), `"prod_app_v2"`) {
		t.Fatalf("version 2 definition = %s", v2.Definition)
	}
	if v2.PublishedBy != 10 {
		t.Fatalf("published_by = %d, want 10", v2.PublishedBy)
	}

	if _, err := uc.GetVersion(ctx, "other", 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetVersion other key err = %v, want ErrNotFound", err)
	}
	if _, err := uc.ListVersions(ctx, "other"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("ListVersions other key err = %v, want ErrNotFound", err)
	}
}

func TestRollbackValidatesVersionBelongsToKey(t *testing.T) {
	uc, _ := newTestUsecase(t)
	ctx := context.Background()
	mustCreateBinding(t, uc, "a", validDraft, 10)
	mustCreateBinding(t, uc, "b", validDraft, 5)

	for want := 1; want <= 2; want++ {
		got, err := uc.Publish(ctx, "a", 1)
		if err != nil {
			t.Fatalf("Publish a #%d: %v", want, err)
		}
		if got != want {
			t.Fatalf("Publish a #%d version = %d", want, got)
		}
	}
	if _, err := uc.Publish(ctx, "b", 1); err != nil {
		t.Fatalf("Publish b: %v", err)
	}

	if err := uc.Rollback(ctx, "a", 3, 5); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Rollback a missing version err = %v, want ErrNotFound", err)
	}
	if err := uc.Rollback(ctx, "a", 0, 5); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("Rollback a version 0 err = %v, want ErrInvalid", err)
	}
	if err := uc.Rollback(ctx, "missing", 1, 5); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Rollback missing key err = %v, want ErrNotFound", err)
	}
	// Version 2 exists only on binding "a"; rolling "b" to it must fail.
	if err := uc.Rollback(ctx, "b", 2, 5); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Rollback b to a's version err = %v, want ErrNotFound", err)
	}

	if err := uc.Rollback(ctx, "a", 1, 5); err != nil {
		t.Fatalf("Rollback a to 1: %v", err)
	}
	detailA, err := uc.Get(ctx, "a")
	if err != nil {
		t.Fatalf("Get a: %v", err)
	}
	if detailA.ActiveVersion != 1 {
		t.Fatalf("a active_version = %d, want 1", detailA.ActiveVersion)
	}
	versions, err := uc.ListVersions(ctx, "a")
	if err != nil {
		t.Fatalf("ListVersions a: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("rollback changed history: %+v", versions)
	}
	detailB, err := uc.Get(ctx, "b")
	if err != nil {
		t.Fatalf("Get b: %v", err)
	}
	if detailB.ActiveVersion != 1 {
		t.Fatalf("b active_version = %d, want 1", detailB.ActiveVersion)
	}
}

func TestListGetDelete(t *testing.T) {
	uc, _ := newTestUsecase(t)
	ctx := context.Background()

	list, err := uc.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("initial list = %#v, want empty non-nil", list)
	}

	mustCreateBinding(t, uc, "low", `{"match":{}}`, 1)
	mustCreateBinding(t, uc, "high", `{"match":{}}`, 10)
	mustCreateBinding(t, uc, "mid", `{"match":{}}`, 10)

	list, err = uc.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("list len = %d, want 3", len(list))
	}
	wantOrder := []string{"high", "mid", "low"}
	for i, want := range wantOrder {
		if list[i].Key != want {
			t.Fatalf("list[%d].Key = %q, want %q", i, list[i].Key, want)
		}
	}

	detail, err := uc.Get(ctx, "high")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if detail.Key != "high" || string(detail.Draft) != `{"match":{}}` {
		t.Fatalf("detail = %+v", detail)
	}
	if len(detail.Definition) != 0 {
		t.Fatalf("unpublished definition = %s, want empty", detail.Definition)
	}
	if len(detail.Versions) != 0 {
		t.Fatalf("versions = %+v, want empty", detail.Versions)
	}
	if _, err := uc.Get(ctx, "missing"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}

	if err := uc.Delete(ctx, "high"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := uc.Get(ctx, "high"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("Get after delete err = %v, want ErrNotFound", err)
	}
	if err := uc.Delete(ctx, "high"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("second Delete err = %v, want ErrNotFound", err)
	}
	list, err = uc.List(ctx)
	if err != nil {
		t.Fatalf("List after delete: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list after delete len = %d, want 2", len(list))
	}
}
