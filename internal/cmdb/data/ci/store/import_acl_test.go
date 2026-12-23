package store

import (
	"context"
	"errors"
	"fmt"
	"testing"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestImportAuthorizedEnforcesModelAndRowACL(t *testing.T) {
	uc, repo := newImportFixture(t)
	ctx := context.Background()
	uc.WithACLMode(cibiz.ACLModeEnforce)
	audit := cibiz.AccessAuditEvent{ActorUserID: 7}
	user := cibiz.ACLSubject{UserID: 8, Role: "user", TenantID: "default"}
	viewer := cibiz.ACLSubject{UserID: 9, Role: "viewer", TenantID: "default"}

	parent, err := uc.Create(ctx, cibiz.WriteRequest{TypeRef: "rack", Values: map[string]any{"rack_code": "R-A01"}})
	if err != nil {
		t.Fatalf("create rack: %v", err)
	}
	existing, err := uc.Create(ctx, cibiz.WriteRequest{TypeRef: "host", Values: map[string]any{"hostname": "web-01", "cpu": "8"}})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	newReq := cibiz.ImportRequest{
		TypeRef: "host", Headers: []string{"hostname", "cpu"},
		Rows: [][]any{{"web-02", "4"}},
	}
	replaceReq := cibiz.ImportRequest{
		TypeRef: "host", Headers: []string{"hostname", "cpu"},
		Rows: [][]any{{"web-01", "16"}}, ExistPolicy: cibiz.ExistReplace,
	}
	relReq := cibiz.ImportRequest{
		TypeRef: "host", Headers: []string{"hostname", "$rack.rack_code"},
		Rows: [][]any{{"web-03", "R-A01"}},
	}

	// viewer has read but no write: preview may proceed, commit is refused.
	if preview, err := uc.PreviewImportAuthorized(ctx, viewer, newReq); err != nil || preview.Valid != 1 {
		t.Fatalf("viewer preview = %+v, err = %v", preview, err)
	}
	if _, err := uc.CommitImportAuthorized(ctx, viewer, newReq); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("viewer commit error = %v, want ErrForbidden", err)
	}
	// user has default write; preview and commit succeed.
	if preview, err := uc.PreviewImportAuthorized(ctx, user, newReq); err != nil || preview.Valid != 1 {
		t.Fatalf("user preview = %+v, err = %v", preview, err)
	}
	if done, err := uc.CommitImportAuthorized(ctx, user, newReq); err != nil || done.Written != 1 {
		t.Fatalf("user commit = %+v, err = %v", done, err)
	}

	// An explicit CI write deny blocks an update before the transaction runs.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: existing.CIID,
		Action: cibiz.ACLActionWrite, Effect: cibiz.ACLEffectDeny,
	}, audit); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.CommitImportAuthorized(ctx, user, replaceReq); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("denied update error = %v, want ErrForbidden", err)
	}
	got, err := uc.Get(ctx, existing.CIID, []string{"cpu"}, cibiz.RetKeyName)
	if err != nil {
		t.Fatalf("get host: %v", err)
	}
	if fmt.Sprint(got.Values["cpu"]) != "8" {
		t.Fatalf("denied import changed cpu to %v", got.Values["cpu"])
	}

	// A CI read deny also blocks preview of a sheet that would mention the instance.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: existing.CIID,
		Action: cibiz.ACLActionRead, Effect: cibiz.ACLEffectDeny,
	}, audit); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.PreviewImportAuthorized(ctx, user, replaceReq); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("denied preview error = %v, want ErrForbidden", err)
	}

	// A denied parent endpoint blocks a relation-bearing import and leaves no row behind.
	if _, _, err := uc.UpsertACLPolicy(ctx, cibiz.ACLPolicy{
		SubjectType: cibiz.ACLSubjectUser, SubjectID: "8",
		ResourceType: cibiz.ACLResourceCI, ResourceID: parent.CIID,
		Action: cibiz.ACLActionWrite, Effect: cibiz.ACLEffectDeny,
	}, audit); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.CommitImportAuthorized(ctx, user, relReq); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("denied parent commit error = %v, want ErrForbidden", err)
	}
	preview, err := uc.PreviewImport(ctx, cibiz.ImportRequest{
		TypeRef: "host", Headers: []string{"hostname"},
		Rows: [][]any{{"web-03"}},
	})
	if err != nil || preview.Valid != 1 || preview.Updates != 0 {
		t.Fatalf("denied import left a row behind: preview = %+v, err = %v", preview, err)
	}

	// Shadow mode preserves pre-ACL behavior even with the same policies.
	shadow := cibiz.NewUsecase(repo, hostResolver{}, nil).WithACLMode(cibiz.ACLModeShadow)
	shadowReq := cibiz.ImportRequest{
		TypeRef: "host", Headers: []string{"hostname"},
		Rows: [][]any{{"web-04"}},
	}
	if done, err := shadow.CommitImportAuthorized(ctx, viewer, shadowReq); err != nil || done.Written != 1 {
		t.Fatalf("shadow commit = %+v, err = %v", done, err)
	}
}
