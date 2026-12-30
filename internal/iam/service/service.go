// Package service is the iam BC's HTTP/gRPC handler layer. It validates
// requests, maps errors and delegates to biz/ usecases. It must never
// import internal/iam/data/** (gospec red line, enforced by go-arch-lint).
package service

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/iam/biz/authz"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/captcha"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/membership"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/org"
	"github.com/abelit/nexus-hilbert/internal/iam/biz/totp"
	biz "github.com/abelit/nexus-hilbert/internal/iam/biz/user"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/loginpolicy"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// Service wraps the iam/user biz usecase plus (Phase-1 additions) the
// org / membership / authz biz services. The HTTP router in
// internal/iam/server is the only consumer.
type Service struct {
	user        *biz.Usecase
	orgs        *org.Service
	memberships *membership.Service
	authz       *authz.Enforcer
	log         *slog.Logger

	policy  func(context.Context) loginpolicy.Config
	captcha *captcha.Usecase
	totp    *totp.Usecase
}

// New builds a Service. The post-Phase-1 services (orgs / memberships /
// authz) are optional — when nil the corresponding HTTP routes return
// 503 NotWiredYet so older deployments stay green.
func New(user *biz.Usecase, log *slog.Logger) *Service {
	return &Service{user: user, log: log}
}

// SetOrgs wires the Org biz service post-construction.
func (s *Service) SetOrgs(o *org.Service) { s.orgs = o }

// SetMemberships wires the Membership biz service post-construction.
func (s *Service) SetMemberships(m *membership.Service) { s.memberships = m }

// SetAuthz wires the casbin Enforcer post-construction.
func (s *Service) SetAuthz(a *authz.Enforcer) { s.authz = a }

// SetLoginSecurity wires the login policy reader and the captcha/TOTP
// usecases. policy may be nil, in which case built-in defaults apply.
func (s *Service) SetLoginSecurity(policy func(context.Context) loginpolicy.Config, captchaUC *captcha.Usecase, totpUC *totp.Usecase) {
	s.policy = policy
	s.captcha = captchaUC
	s.totp = totpUC
}

// Orgs returns the Org service (may be nil).
func (s *Service) Orgs() *org.Service { return s.orgs }

// Memberships returns the Membership service (may be nil).
func (s *Service) Memberships() *membership.Service { return s.memberships }

// Authz returns the casbin Enforcer (may be nil).
func (s *Service) Authz() *authz.Enforcer { return s.authz }

// User returns the user biz usecase — exposed so the HTTP layer can
// reach the new profile / superuser / pass-hash mutations without
// adding a thin pass-through here for each.
func (s *Service) User() *biz.Usecase { return s.user }

// Register creates a new user (admin-only; caller enforces).
func (s *Service) Register(ctx context.Context, email, password, role string) (*model.User, error) {
	return s.user.Register(ctx, email, password, role)
}

// Login verifies credentials and returns a token pair bound to the default
// tenant.
func (s *Service) Login(ctx context.Context, email, password string) (*biz.TokenPair, error) {
	return s.LoginWithTenant(ctx, email, password, tenantctx.DefaultTenantID)
}

// LoginWithTenant verifies credentials and binds the token pair to tenantID.
// The reserved default is always allowed; org:<id> requires a current
// membership in that org.
func (s *Service) LoginWithTenant(ctx context.Context, email, password, tenantID string) (*biz.TokenPair, error) {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		tenantID = tenantctx.DefaultTenantID
	}
	return s.user.LoginWithTenant(ctx, email, password, tenantID, s.validateTenant)
}

// Refresh rotates a token pair, preserving and revalidating its tenant.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*biz.TokenPair, error) {
	return s.user.RefreshWithTenant(ctx, refreshToken, s.validateTenant)
}

func (s *Service) validateTenant(ctx context.Context, user *model.User, tenantID string) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == tenantctx.DefaultTenantID {
		return nil
	}
	if tenantctx.NormalizeID(tenantID) == "" {
		return fmt.Errorf("%w: invalid tenant", errs.ErrInvalid)
	}
	if !strings.HasPrefix(tenantID, "org:") {
		return fmt.Errorf("%w: unsupported tenant %q", errs.ErrInvalid, tenantID)
	}
	// A superuser (or legacy admin promoted to superuser) may explicitly select
	// any org tenant for cross-tenant administration; the claim and subsequent
	// CMDB audit rows carry the selected tenant.
	if user.IsSuperuser || user.Role == model.RoleAdmin {
		return nil
	}
	rawID := strings.TrimPrefix(tenantID, "org:")
	orgID, err := strconv.ParseUint(rawID, 10, 64)
	if err != nil || orgID == 0 {
		return fmt.Errorf("%w: invalid org tenant %q", errs.ErrInvalid, tenantID)
	}
	if s.memberships == nil {
		return errs.ErrNotWiredYet
	}
	rows, err := s.memberships.ListByUser(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("validate tenant membership: %w", err)
	}
	for _, row := range rows {
		if row.OrgID == orgID {
			return nil
		}
	}
	return fmt.Errorf("%w: user %d is not a member of org %d", errs.ErrForbidden, user.ID, orgID)
}

// GetByIDForAuth returns the user with PassHash intact for self-service
// password re-verification.
func (s *Service) GetByIDForAuth(ctx context.Context, id uint64) (*model.User, error) {
	return s.user.GetByIDForAuth(ctx, id)
}

// GetByID returns the user with id.
func (s *Service) GetByID(ctx context.Context, id uint64) (*model.User, error) {
	return s.user.GetByID(ctx, id)
}

// List returns every user.
func (s *Service) List(ctx context.Context) ([]*model.User, error) {
	return s.user.List(ctx)
}

// Delete removes a user by id.
func (s *Service) Delete(ctx context.Context, id uint64) error {
	return s.user.Delete(ctx, id)
}

// SetRole updates a user's role.
func (s *Service) SetRole(ctx context.Context, id uint64, role string) error {
	return s.user.SetRole(ctx, id, role)
}

// MembershipsByUser returns the orgs a user is in (or nil when memberships
// service isn't wired).
func (s *Service) MembershipsByUser(ctx context.Context, userID uint64) ([]model.MembershipWithOrg, error) {
	if s.memberships == nil {
		return nil, nil
	}
	return s.memberships.ListByUser(ctx, userID)
}
