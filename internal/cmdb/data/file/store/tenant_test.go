package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	filemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/file"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestFileMetadataIsTenantIsolated(t *testing.T) {
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "files.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db)
	ctxA := tenantctx.With(context.Background(), tenantctx.Tenant{TenantID: "tenant-a"})
	ctxB := tenantctx.With(context.Background(), tenantctx.Tenant{TenantID: "tenant-b"})
	row := &filemodel.File{
		FileID: "file-1", StoredPath: "2026/12/24/file-1_a.txt",
		StorageBackend: "local", OriginalName: "a.txt", MimeType: "text/plain",
		Size: 1, SHA256: "abc", UploadedBy: 7,
	}
	if err := repo.CreateFile(ctxA, row); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.GetFile(ctxA, "file-1"); err != nil || got == nil || got.TenantID != "tenant-a" {
		t.Fatalf("own file = %+v, err=%v", got, err)
	}
	if got, err := repo.GetFile(ctxB, "file-1"); !errors.Is(err, errs.ErrNotFound) || got != nil {
		t.Fatalf("other-tenant file = %+v, err=%v", got, err)
	}
	if err := repo.DeleteFile(ctxB, "file-1"); err != nil && !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("other-tenant delete error = %v", err)
	}
	if got, err := repo.GetFile(ctxA, "file-1"); err != nil || got == nil {
		t.Fatalf("file after denied delete = %+v, err=%v", got, err)
	}
}
