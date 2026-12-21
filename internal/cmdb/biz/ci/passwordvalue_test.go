package ci

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestPasswordValueReturnsTheStoredSecretByAnyReference(t *testing.T) {
	repo, res, _ := readFixture(t)
	uc := NewUsecase(repo, res, nil)

	for _, ref := range []string{"root_password", "密码", "2"} {
		got, err := uc.PasswordValue(context.Background(), 42, ref)
		if err != nil {
			t.Fatalf("PasswordValue(%q) error = %v", ref, err)
		}
		if got != "hunter2" {
			t.Fatalf("PasswordValue(%q) = %q, want the stored secret", ref, got)
		}
	}
}

func TestPasswordValueRefusesNonPasswordAndUnknownAttributes(t *testing.T) {
	repo, res, _ := readFixture(t)
	uc := NewUsecase(repo, res, nil)

	if _, err := uc.PasswordValue(context.Background(), 42, "hostname"); !errors.Is(err, ErrNotPasswordAttribute) {
		t.Fatalf("error = %v, want ErrNotPasswordAttribute", err)
	}
	for _, ref := range []string{"missing", "不存在"} {
		if _, err := uc.PasswordValue(context.Background(), 42, ref); !errors.Is(err, ErrUnknownAttribute) || !errors.Is(err, errs.ErrInvalid) {
			t.Fatalf("PasswordValue(%q) error = %v, want ErrUnknownAttribute wrapping ErrInvalid", ref, err)
		}
	}
}

func TestPasswordValueReturnsEmptyWhenUnset(t *testing.T) {
	repo, res, _ := readFixture(t)
	repo.rows = nil
	uc := NewUsecase(repo, res, nil)

	got, err := uc.PasswordValue(context.Background(), 42, "root_password")
	if err != nil {
		t.Fatalf("PasswordValue() error = %v", err)
	}
	if got != "" {
		t.Fatalf("PasswordValue() = %q, want empty when unset", got)
	}
}

func TestPasswordValueRejectsMissingInstance(t *testing.T) {
	repo, res, _ := readFixture(t)
	repo.ci = nil
	uc := NewUsecase(repo, res, nil)

	if _, err := uc.PasswordValue(context.Background(), 42, "root_password"); !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("error = %v, want ErrInstanceNotFound", err)
	}
}
