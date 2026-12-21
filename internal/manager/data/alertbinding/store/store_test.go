package store

import (
	"context"
	"errors"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func newTestRepo(t *testing.T) *Repo {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("gorm.Open sqlite :memory:: %v", err)
	}
	if err := Migrate(db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return NewRepo(db)
}

func newBinding(key string, priority int) *model.Binding {
	return &model.Binding{
		Key:       key,
		Name:      key,
		Enabled:   true,
		Priority:  priority,
		DraftJSON: `{"match":{},"target":{"app":"app","form_uuid":"form"},"fields":[]}`,
		CreatedBy: 1,
		UpdatedBy: 1,
	}
}

func mustCreate(t *testing.T, repo *Repo, key string, priority int) *model.Binding {
	t.Helper()
	b := newBinding(key, priority)
	if err := repo.CreateBinding(context.Background(), b); err != nil {
		t.Fatalf("CreateBinding(%q): %v", key, err)
	}
	return b
}

func mustSync(t *testing.T, repo *Repo) (model.Meta, []model.Binding, map[string]model.Version) {
	t.Helper()
	meta, bindings, versions, err := repo.SyncRows(context.Background())
	if err != nil {
		t.Fatalf("SyncRows: %v", err)
	}
	return meta, bindings, versions
}

func TestMigrateCreatesMetaRow(t *testing.T) {
	repo := newTestRepo(t)
	meta, bindings, versions := mustSync(t, repo)
	if meta.ID != 1 || meta.Revision != 0 || meta.Initialized {
		t.Fatalf("meta = %+v, want ID=1 Revision=0 Initialized=false", meta)
	}
	if len(bindings) != 0 || len(versions) != 0 {
		t.Fatalf("bindings = %+v, versions = %+v, want empty", bindings, versions)
	}

	// Migrate must be idempotent and keep the seeded meta row intact.
	if err := Migrate(repo.DB()); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.ID != 1 || meta.Revision != 0 || meta.Initialized {
		t.Fatalf("meta after re-migrate = %+v", meta)
	}
}

func TestCreateBindingAndGetBinding(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	b := mustCreate(t, repo, "default", 10)
	if b.ID == 0 {
		t.Fatal("id not assigned")
	}
	got, err := repo.GetBinding(ctx, "default")
	if err != nil {
		t.Fatalf("GetBinding: %v", err)
	}
	if got.Key != "default" || got.Name != "default" || !got.Enabled || got.Priority != 10 {
		t.Fatalf("got = %+v", got)
	}
	if got.ActiveVersion != 0 || got.CreatedBy != 1 || got.UpdatedBy != 1 {
		t.Fatalf("got = %+v, want active_version=0 created_by=1 updated_by=1", got)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not populated: %+v", got)
	}

	meta, _, _ := mustSync(t, repo)
	if meta.Revision != 1 {
		t.Fatalf("revision after create = %d, want 1", meta.Revision)
	}
	if meta.Initialized {
		t.Fatal("create must not initialize the snapshot")
	}

	if _, err := repo.GetBinding(ctx, "missing"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetBinding missing err = %v", err)
	}
	if err := repo.CreateBinding(ctx, newBinding("default", 10)); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("duplicate key err = %v", err)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != 1 {
		t.Fatalf("failed create bumped revision: %d", meta.Revision)
	}

	invalid := newBinding("", 1)
	if err := repo.CreateBinding(ctx, invalid); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("empty key err = %v", err)
	}
	if err := repo.CreateBinding(ctx, nil); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("nil binding err = %v", err)
	}
}

func TestPublishAssignsMonotonicVersion(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	mustCreate(t, repo, "default", 10)

	meta, _, _ := mustSync(t, repo)
	if meta.Revision != 1 {
		t.Fatalf("revision after create = %d, want 1", meta.Revision)
	}

	v1, err := repo.PublishBinding(ctx, "default", `{"v":1}`, 7)
	if err != nil {
		t.Fatalf("PublishBinding #1: %v", err)
	}
	if v1 != 1 {
		t.Fatalf("first version = %d, want 1", v1)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != 2 {
		t.Fatalf("revision after first publish = %d, want 2", meta.Revision)
	}
	if !meta.Initialized {
		t.Fatal("initialized must be true after first publish")
	}

	v2, err := repo.PublishBinding(ctx, "default", `{"v":2}`, 8)
	if err != nil {
		t.Fatalf("PublishBinding #2: %v", err)
	}
	if v2 != 2 {
		t.Fatalf("second version = %d, want 2", v2)
	}
	meta, bindings, versions := mustSync(t, repo)
	if meta.Revision != 3 {
		t.Fatalf("revision after second publish = %d, want 3", meta.Revision)
	}
	if !meta.Initialized {
		t.Fatal("initialized must stay true")
	}

	binding, err := repo.GetBinding(ctx, "default")
	if err != nil {
		t.Fatalf("GetBinding: %v", err)
	}
	if binding.ActiveVersion != 2 {
		t.Fatalf("active_version = %d, want 2", binding.ActiveVersion)
	}
	if binding.UpdatedBy != 8 {
		t.Fatalf("updated_by = %d, want 8", binding.UpdatedBy)
	}

	if len(bindings) != 1 || bindings[0].Key != "default" || bindings[0].ActiveVersion != 2 {
		t.Fatalf("SyncRows bindings = %+v", bindings)
	}
	active, ok := versions["default"]
	if !ok {
		t.Fatalf("SyncRows versions missing default: %+v", versions)
	}
	if active.Version != 2 || active.DefinitionJSON != `{"v":2}` || active.PublishedBy != 8 {
		t.Fatalf("active version = %+v", active)
	}

	list, err := repo.ListVersions(ctx, "default")
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(list) != 2 || list[0].Version != 1 || list[1].Version != 2 {
		t.Fatalf("versions = %+v", list)
	}
	if list[0].DefinitionJSON != `{"v":1}` || list[0].PublishedBy != 7 {
		t.Fatalf("version 1 = %+v", list[0])
	}
	if list[1].PublishedAt.IsZero() {
		t.Fatalf("published_at not set: %+v", list[1])
	}

	got, err := repo.GetVersion(ctx, "default", 1)
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if got.BindingKey != "default" || got.Version != 1 || got.DefinitionJSON != `{"v":1}` {
		t.Fatalf("GetVersion = %+v", got)
	}
	if _, err := repo.GetVersion(ctx, "default", 99); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetVersion missing err = %v", err)
	}
	if _, err := repo.GetVersion(ctx, "other", 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetVersion other key err = %v", err)
	}
}

func TestRollbackDoesNotReuseVersions(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	mustCreate(t, repo, "default", 10)

	for i, def := range []string{`{"v":1}`, `{"v":2}`, `{"v":3}`} {
		version, err := repo.PublishBinding(ctx, "default", def, uint64(i+1))
		if err != nil {
			t.Fatalf("PublishBinding #%d: %v", i+1, err)
		}
		if version != i+1 {
			t.Fatalf("publish #%d version = %d, want %d", i+1, version, i+1)
		}
	}

	meta, _, _ := mustSync(t, repo)
	revBeforeRollback := meta.Revision
	if err := repo.RollbackBinding(ctx, "default", 1, 9); err != nil {
		t.Fatalf("RollbackBinding: %v", err)
	}
	binding, err := repo.GetBinding(ctx, "default")
	if err != nil {
		t.Fatalf("GetBinding: %v", err)
	}
	if binding.ActiveVersion != 1 {
		t.Fatalf("active_version after rollback = %d, want 1", binding.ActiveVersion)
	}
	if binding.UpdatedBy != 9 {
		t.Fatalf("updated_by after rollback = %d, want 9", binding.UpdatedBy)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != revBeforeRollback+1 {
		t.Fatalf("revision after rollback = %d, want %d", meta.Revision, revBeforeRollback+1)
	}
	versions, err := repo.ListVersions(ctx, "default")
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(versions) != 3 {
		t.Fatalf("rollback changed history: %d versions", len(versions))
	}

	next, err := repo.PublishBinding(ctx, "default", `{"v":4}`, 10)
	if err != nil {
		t.Fatalf("PublishBinding after rollback: %v", err)
	}
	if next != 4 {
		t.Fatalf("version after rollback+publish = %d, want 4", next)
	}
	binding, _ = repo.GetBinding(ctx, "default")
	if binding.ActiveVersion != 4 {
		t.Fatalf("active_version = %d, want 4", binding.ActiveVersion)
	}
	versions, _ = repo.ListVersions(ctx, "default")
	if len(versions) != 4 || versions[3].Version != 4 {
		t.Fatalf("versions = %+v", versions)
	}
}

func TestDeleteKeepsVersionsAndBumpsRevision(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	mustCreate(t, repo, "default", 10)
	if _, err := repo.PublishBinding(ctx, "default", `{"v":1}`, 1); err != nil {
		t.Fatalf("PublishBinding: %v", err)
	}
	if _, err := repo.PublishBinding(ctx, "default", `{"v":2}`, 1); err != nil {
		t.Fatalf("PublishBinding: %v", err)
	}
	meta, _, _ := mustSync(t, repo)
	revBeforeDelete := meta.Revision

	if err := repo.DeleteBinding(ctx, "default"); err != nil {
		t.Fatalf("DeleteBinding: %v", err)
	}
	if _, err := repo.GetBinding(ctx, "default"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("binding still present: %v", err)
	}
	versions, err := repo.ListVersions(ctx, "default")
	if err != nil {
		t.Fatalf("ListVersions: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("versions after delete = %d, want 2 kept", len(versions))
	}
	meta, bindings, active := mustSync(t, repo)
	if meta.Revision != revBeforeDelete+1 {
		t.Fatalf("revision after delete = %d, want %d", meta.Revision, revBeforeDelete+1)
	}
	if !meta.Initialized {
		t.Fatal("initialized must remain true after delete")
	}
	if len(bindings) != 0 {
		t.Fatalf("SyncRows bindings after delete = %+v", bindings)
	}
	if _, ok := active["default"]; ok {
		t.Fatalf("SyncRows versions still has deleted binding: %+v", active)
	}

	if err := repo.DeleteBinding(ctx, "default"); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != revBeforeDelete+1 {
		t.Fatalf("failed delete bumped revision: %d", meta.Revision)
	}
}

func TestUpdateDraftDoesNotBumpRevision(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	mustCreate(t, repo, "default", 10)
	meta, _, _ := mustSync(t, repo)
	revBefore := meta.Revision

	if err := repo.UpdateDraft(ctx, "default", `{"draft":true}`, 42); err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != revBefore {
		t.Fatalf("revision after draft update = %d, want %d", meta.Revision, revBefore)
	}
	binding, err := repo.GetBinding(ctx, "default")
	if err != nil {
		t.Fatalf("GetBinding: %v", err)
	}
	if binding.DraftJSON != `{"draft":true}` || binding.UpdatedBy != 42 {
		t.Fatalf("binding = %+v", binding)
	}
	if binding.ActiveVersion != 0 {
		t.Fatalf("draft update changed active_version: %d", binding.ActiveVersion)
	}
	if err := repo.UpdateDraft(ctx, "missing", `{}`, 42); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("UpdateDraft missing err = %v", err)
	}
}

func TestUpdateMetaBumpsRevision(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()
	mustCreate(t, repo, "default", 10)
	meta, _, _ := mustSync(t, repo)
	revBefore := meta.Revision

	if err := repo.UpdateMeta(ctx, "default", "Renamed", false, 3, 43); err != nil {
		t.Fatalf("UpdateMeta: %v", err)
	}
	meta, _, _ = mustSync(t, repo)
	if meta.Revision != revBefore+1 {
		t.Fatalf("revision after meta update = %d, want %d", meta.Revision, revBefore+1)
	}
	binding, err := repo.GetBinding(ctx, "default")
	if err != nil {
		t.Fatalf("GetBinding: %v", err)
	}
	if binding.Name != "Renamed" || binding.Enabled || binding.Priority != 3 || binding.UpdatedBy != 43 {
		t.Fatalf("binding = %+v", binding)
	}
	if binding.DraftJSON != newBinding("default", 10).DraftJSON {
		t.Fatal("UpdateMeta changed draft")
	}
	if err := repo.UpdateMeta(ctx, "missing", "x", true, 1, 43); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("UpdateMeta missing err = %v", err)
	}
}

func TestPublishRollbackMissingKeyReturnsNotFound(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	if _, err := repo.PublishBinding(ctx, "missing", `{}`, 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("PublishBinding missing key err = %v", err)
	}
	if err := repo.RollbackBinding(ctx, "missing", 1, 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("RollbackBinding missing key err = %v", err)
	}

	mustCreate(t, repo, "default", 10)
	if err := repo.RollbackBinding(ctx, "default", 2, 1); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("RollbackBinding missing version err = %v", err)
	}
	if err := repo.RollbackBinding(ctx, "default", 0, 1); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("RollbackBinding invalid version err = %v", err)
	}
	meta, _, _ := mustSync(t, repo)
	if meta.Revision != 1 {
		t.Fatalf("failed publish/rollback bumped revision: %d", meta.Revision)
	}
	if meta.Initialized {
		t.Fatal("failed publish set initialized")
	}
	binding, _ := repo.GetBinding(ctx, "default")
	if binding.ActiveVersion != 0 {
		t.Fatalf("active_version = %d, want 0", binding.ActiveVersion)
	}
}

func TestSyncRowsIncludesDisabledPublishedAndExcludesDraftOnly(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	mustCreate(t, repo, "draft-only", 100)
	mustCreate(t, repo, "low", 1)
	mustCreate(t, repo, "high", 10)
	mustCreate(t, repo, "disabled", 5)

	if _, err := repo.PublishBinding(ctx, "low", `{"v":"low"}`, 1); err != nil {
		t.Fatalf("publish low: %v", err)
	}
	if _, err := repo.PublishBinding(ctx, "high", `{"v":"high"}`, 1); err != nil {
		t.Fatalf("publish high: %v", err)
	}
	if _, err := repo.PublishBinding(ctx, "disabled", `{"v":"disabled"}`, 1); err != nil {
		t.Fatalf("publish disabled: %v", err)
	}
	if err := repo.UpdateMeta(ctx, "disabled", "disabled", false, 5, 1); err != nil {
		t.Fatalf("disable binding: %v", err)
	}

	meta, bindings, active := mustSync(t, repo)
	if !meta.Initialized {
		t.Fatal("initialized = false after publishes")
	}
	if len(bindings) != 3 {
		t.Fatalf("bindings = %+v, want 3 published", bindings)
	}
	wantOrder := []string{"high", "disabled", "low"}
	for i, want := range wantOrder {
		if bindings[i].Key != want {
			t.Fatalf("bindings[%d].Key = %q, want %q", i, bindings[i].Key, want)
		}
	}
	if bindings[1].Enabled {
		t.Fatalf("disabled binding reported enabled: %+v", bindings[1])
	}
	for _, key := range wantOrder {
		if _, ok := active[key]; !ok {
			t.Fatalf("active versions missing %q: %+v", key, active)
		}
	}
	if _, ok := active["draft-only"]; ok {
		t.Fatalf("draft-only binding has active version: %+v", active)
	}
	if len(active) != 3 {
		t.Fatalf("active versions = %+v, want 3", active)
	}
}
