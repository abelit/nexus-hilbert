package service

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestValidateTenantAllowsDefaultSuperuserAndValidatedMembership(t *testing.T) {
	s := &Service{}
	ctx := context.Background()
	if err := s.validateTenant(ctx, &model.User{Role: model.RoleUser}, "default"); err != nil {
		t.Fatalf("default tenant: %v", err)
	}
	if err := s.validateTenant(ctx, &model.User{Role: model.RoleAdmin}, "org:9"); err != nil {
		t.Fatalf("superuser org tenant: %v", err)
	}
	if err := s.validateTenant(ctx, &model.User{Role: model.RoleUser}, "org:9"); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("non-superuser org without membership service = %v, want ErrNotWiredYet", err)
	}
	if err := s.validateTenant(ctx, &model.User{Role: model.RoleUser}, "workspace-x"); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("unsupported tenant error = %v, want ErrInvalid", err)
	}
	if err := s.validateTenant(ctx, &model.User{Role: model.RoleUser}, "bad tenant!"); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("invalid tenant error = %v, want ErrInvalid", err)
	}
}
