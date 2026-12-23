package ci

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type accessAuditFakeRepo struct {
	readRepoStub
	recorded []AccessAuditEvent
	list     []AccessAuditEvent
	total    int64
	err      error
	filter   AccessAuditFilter
}

func (r *accessAuditFakeRepo) RecordAccessAudit(_ context.Context, event AccessAuditEvent) (*AccessAuditEvent, error) {
	if r.err != nil {
		return nil, r.err
	}
	r.recorded = append(r.recorded, event)
	event.ID = model.ID(len(r.recorded))
	return &event, nil
}

func (r *accessAuditFakeRepo) ListAccessAudits(_ context.Context, filter AccessAuditFilter) ([]AccessAuditEvent, int64, error) {
	r.filter = filter
	if r.err != nil {
		return nil, 0, r.err
	}
	return r.list, r.total, nil
}

func TestRecordAccessAuditNormalizesAndValidates(t *testing.T) {
	repo := &accessAuditFakeRepo{}
	uc := NewUsecase(repo, nil, nil)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	uc.Now = func() time.Time { return now }
	got, err := uc.RecordAccessAudit(context.Background(), AccessAuditEvent{
		Action: AccessAuditActionPasswordRead, ResourceType: "ci", ResourceID: 42,
		Sensitivity: "secret", Result: AccessAuditResultAllow,
		Detail: map[string]any{"attribute": "root_password"},
	})
	if err != nil {
		t.Fatalf("RecordAccessAudit: %v", err)
	}
	if got.ID != 1 || got.TenantID != DefaultAccessAuditTenantID || !got.OccurredAt.Equal(now) {
		t.Fatalf("recorded = %+v", got)
	}
	if len(repo.recorded) != 1 || repo.recorded[0].Action != AccessAuditActionPasswordRead {
		t.Fatalf("forwarded = %+v", repo.recorded)
	}

	for _, event := range []AccessAuditEvent{
		{ResourceType: "ci", Result: AccessAuditResultAllow},
		{Action: "read", ResourceType: "ci", Result: "maybe"},
		{Action: "read", ResourceType: "ci", Result: AccessAuditResultAllow, Detail: map[string]any{"blob": strings.Repeat("x", maxAccessAuditDetail+1)}},
	} {
		if _, err := uc.RecordAccessAudit(context.Background(), event); !errors.Is(err, errs.ErrInvalid) {
			t.Fatalf("event %+v error = %v, want ErrInvalid", event, err)
		}
	}

	repo.err = errors.New("audit unavailable")
	if _, err := uc.RecordAccessAudit(context.Background(), AccessAuditEvent{
		Action: "read", ResourceType: "ci", Result: AccessAuditResultAllow,
	}); err == nil {
		t.Fatal("repository error was swallowed")
	}
}

func TestListAccessAuditsClampsAndValidates(t *testing.T) {
	repo := &accessAuditFakeRepo{list: []AccessAuditEvent{{ID: 1}}, total: 1}
	uc := NewUsecase(repo, nil, nil)
	page, err := uc.ListAccessAudits(context.Background(), AccessAuditFilter{Limit: 999})
	if err != nil {
		t.Fatalf("ListAccessAudits: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || repo.filter.Limit != MaxAccessAuditLimit {
		t.Fatalf("page=%+v filter=%+v", page, repo.filter)
	}
	from, to := time.Unix(10, 0), time.Unix(5, 0)
	if _, err := uc.ListAccessAudits(context.Background(), AccessAuditFilter{From: &from, To: &to}); !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("inverted range error = %v", err)
	}
	empty, err := NewUsecase(&accessAuditFakeRepo{}, nil, nil).ListAccessAudits(context.Background(), AccessAuditFilter{})
	if err != nil || empty.Items == nil || empty.Total != 0 {
		t.Fatalf("empty page = %+v, err = %v", empty, err)
	}
	if _, err := NewUsecase(&readRepoStub{}, nil, nil).ListAccessAudits(context.Background(), AccessAuditFilter{}); !errors.Is(err, errs.ErrNotWiredYet) {
		t.Fatalf("unwired list error = %v, want ErrNotWiredYet", err)
	}
}

func TestPasswordValueWithMetaReturnsAttributeMetadata(t *testing.T) {
	repo, res, _ := readFixture(t)
	uc := NewUsecase(repo, res, nil)
	result, err := uc.PasswordValueWithMeta(context.Background(), 42, "root_password")
	if err != nil {
		t.Fatalf("PasswordValueWithMeta: %v", err)
	}
	if result.Value != "hunter2" || result.AttributeID != 2 || result.AttributeName != "root_password" {
		t.Fatalf("result = %+v", result)
	}
}
