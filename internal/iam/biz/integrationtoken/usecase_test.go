package integrationtoken_test

import (
	"context"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/iam/biz/integrationtoken"
	store "github.com/abelit/nexus-hilbert/internal/iam/data/integrationtoken"
	users "github.com/abelit/nexus-hilbert/internal/iam/data/user/sqlite"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/integrationauth"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type auditor struct{ fail bool }

func (a *auditor) Record(context.Context, auditctx.Event) error {
	if a.fail {
		return errors.New("audit unavailable")
	}
	return nil
}

type fixture struct {
	ctx   context.Context
	db    *gorm.DB
	repo  *store.Store
	uc    *biz.Usecase
	audit *auditor
	user  *model.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "iam.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, store.Migrate(db))
	require.NoError(t, store.Migrate(db))
	user := &model.User{Email: "admin@example.test", Role: model.RoleAdmin, Status: model.StatusActive}
	require.NoError(t, db.Create(user).Error)
	audit := &auditor{}
	repo := store.New(db)
	return &fixture{ctx: ctx, db: db, repo: repo, uc: biz.New(repo, users.NewRepo(db), audit), audit: audit, user: user}
}

func mcpCredential(item biz.Token, secret string) string {
	return "ogmcp_" + item.PublicID + "." + secret
}

func TestLifecycleAndAuthority(t *testing.T) {
	f := newFixture(t)
	in := biz.CreateInput{Name: "WorkBuddy", Scopes: []string{"devices:read", "devices:write"}}
	token, secret, err := f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, in)
	require.NoError(t, err)
	require.Nil(t, token.ExpiresAt)
	require.Len(t, secret, 64)
	_, err = hex.DecodeString(secret)
	require.NoError(t, err)
	raw := mcpCredential(token, secret)
	require.Len(t, raw, 103)
	row, err := f.repo.Get(f.ctx, token.PublicID)
	require.NoError(t, err)
	require.Len(t, row.SecretHash, 32)
	require.NotContains(t, string(row.SecretHash), secret)
	identity, err := f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.NoError(t, err)
	require.True(t, identity.Allows("devices:read", "devices:write"))
	require.False(t, identity.Allows("devices:delete"))
	_, err = f.uc.Authenticate(f.ctx, raw[:len(raw)-1]+"!", integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, err = f.uc.Authenticate(f.ctx, "eyJ.login.jwt", integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, err = f.uc.Authenticate(f.ctx, "ogmcp_missing", integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, _, err = f.uc.List(f.ctx, f.user.ID, integrationauth.Audience, 20, 0)
	require.NoError(t, err)
	require.ErrorIs(t, f.uc.Delete(f.ctx, f.user.ID+1, integrationauth.Audience, token.PublicID), errs.ErrUnauthorized)
	other := &model.User{Email: "other@example.test", Role: model.RoleAdmin, Status: model.StatusActive}
	require.NoError(t, f.db.Create(other).Error)
	require.ErrorIs(t, f.uc.Delete(f.ctx, other.ID, integrationauth.Audience, token.PublicID), errs.ErrNotFound)
	_, err = f.uc.Update(f.ctx, other.ID, integrationauth.Audience, token.PublicID, in)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID, biz.CreateInput{Name: "invalid", Scopes: []string{"devices:delete"}})
	require.ErrorIs(t, err, errs.ErrInvalid)
	expiry := time.Now().Add(time.Hour)
	updated, err := f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID, biz.CreateInput{Name: "Edited client", Scopes: []string{"devices:read", "devices:delete"}, ExpiresAt: &expiry})
	require.NoError(t, err)
	require.Equal(t, "Edited client", updated.Name)
	require.Equal(t, token.PublicID, updated.PublicID)
	require.NotNil(t, updated.ExpiresAt)
	current, err := f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.NoError(t, err)
	require.True(t, current.Allows("devices:delete"))
	require.False(t, current.Allows("devices:write"))
	_, err = f.uc.Revalidate(f.ctx, identity)
	require.ErrorIs(t, err, errs.ErrForbidden)
	stored, err := f.repo.Get(f.ctx, token.PublicID)
	require.NoError(t, err)
	require.Equal(t, row.SecretHash, stored.SecretHash)
	_, err = f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID, in)
	require.NoError(t, err)
	stored, err = f.repo.Get(f.ctx, token.PublicID)
	require.NoError(t, err)
	require.Nil(t, stored.ExpiresAt)
	f.audit.fail = true
	_, err = f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID, biz.CreateInput{Name: "must roll back", Scopes: []string{"devices:read"}})
	require.Error(t, err)
	f.audit.fail = false
	stored, err = f.repo.Get(f.ctx, token.PublicID)
	require.NoError(t, err)
	require.Equal(t, in.Name, stored.Name)
	current, err = f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.NoError(t, err)
	require.True(t, current.Allows("devices:write"))
	legacy, legacySecret, err := f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, in)
	require.NoError(t, err)
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", legacy.PublicID).Update("revoked_at", time.Now()).Error)
	items, total, err := f.uc.List(f.ctx, f.user.ID, integrationauth.Audience, 20, 0)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.EqualValues(t, 1, total)
	_, err = f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, legacy.PublicID, in)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = f.uc.Authenticate(f.ctx, mcpCredential(legacy, legacySecret), integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	require.NoError(t, f.uc.Delete(f.ctx, f.user.ID, integrationauth.Audience, legacy.PublicID))
	require.NoError(t, f.db.Model(f.user).Update("role", model.RoleUser).Error)
	_, err = f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, err = f.uc.Revalidate(f.ctx, identity)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, f.db.Model(f.user).Update("role", model.RoleAdmin).Error)
	require.NoError(t, f.db.Model(f.user).Update("status", model.StatusDisabled).Error)
	_, err = f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrForbidden)
	require.NoError(t, f.db.Model(f.user).Update("status", model.StatusActive).Error)
	require.NoError(t, f.uc.Delete(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID))
	require.NoError(t, f.uc.Delete(f.ctx, f.user.ID, integrationauth.Audience, token.PublicID))
	_, err = f.repo.Get(f.ctx, token.PublicID)
	require.ErrorIs(t, err, errs.ErrNotFound)
	items, total, err = f.uc.List(f.ctx, f.user.ID, integrationauth.Audience, 20, 0)
	require.NoError(t, err)
	require.Empty(t, items)
	require.Zero(t, total)
	_, err = f.uc.Authenticate(f.ctx, raw, integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, err = f.uc.Revalidate(f.ctx, identity)
	require.ErrorIs(t, err, errs.ErrUnauthorized)

	for _, scope := range []string{"*", "devices:delete", "host:execute", "unknown:read"} {
		_, _, err := f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, biz.CreateInput{Name: "invalid", Scopes: []string{scope}})
		require.ErrorIs(t, err, errs.ErrInvalid)
	}
	past := time.Now().Add(-time.Hour)
	in.ExpiresAt = &past
	_, _, err = f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, in)
	require.ErrorIs(t, err, errs.ErrInvalid)
	future := time.Now().AddDate(2, 0, 0)
	in.ExpiresAt = &future
	token, secret, err = f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, in)
	require.NoError(t, err)
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", token.PublicID).Update("expires_at", past).Error)
	_, err = f.uc.Authenticate(f.ctx, mcpCredential(token, secret), integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	f.audit.fail = true
	_, secret, err = f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, in)
	require.Error(t, err)
	require.Empty(t, secret)
}

func TestAudienceIsolationAndLastUsed(t *testing.T) {
	f := newFixture(t)
	in := biz.CreateInput{Name: "API client", Scopes: []string{"cmdb:read", "devices:read"}}
	item, secret, err := f.uc.Create(f.ctx, f.user.ID, integrationauth.AudienceAPI, in)
	require.NoError(t, err)
	require.Len(t, secret, 64)
	_, err = hex.DecodeString(secret)
	require.NoError(t, err)
	require.NotContains(t, strings.ToLower(secret), strings.ToLower(item.PublicID))

	apiItems, apiTotal, err := f.uc.List(f.ctx, f.user.ID, integrationauth.AudienceAPI, 20, 0)
	require.NoError(t, err)
	require.Len(t, apiItems, 1)
	require.EqualValues(t, 1, apiTotal)
	require.Nil(t, apiItems[0].LastUsedAt)

	mcpItems, mcpTotal, err := f.uc.List(f.ctx, f.user.ID, integrationauth.Audience, 20, 0)
	require.NoError(t, err)
	require.Empty(t, mcpItems)
	require.Zero(t, mcpTotal)

	identity, err := f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.AudienceAPI)
	require.NoError(t, err)
	require.True(t, identity.Allows("cmdb:read", "devices:read"))
	require.False(t, identity.Allows("cmdb:write"))
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.Audience)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, "wrong-secret", integrationauth.AudienceAPI)
	require.ErrorIs(t, err, errs.ErrUnauthorized)

	at := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, f.uc.TouchLastUsed(f.ctx, item.PublicID, at))
	apiItems, _, err = f.uc.List(f.ctx, f.user.ID, integrationauth.AudienceAPI, 20, 0)
	require.NoError(t, err)
	require.NotNil(t, apiItems[0].LastUsedAt)
	require.True(t, apiItems[0].LastUsedAt.Equal(at))

	mcpItem, mcpSecret, err := f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, biz.CreateInput{Name: "MCP", Scopes: []string{"devices:read"}})
	require.NoError(t, err)
	_, err = f.uc.Authenticate(f.ctx, mcpCredential(mcpItem, mcpSecret), integrationauth.Audience)
	require.NoError(t, err)
	_, err = f.uc.Authenticate(f.ctx, mcpCredential(mcpItem, mcpSecret), integrationauth.AudienceAPI)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+mcpItem.PublicID, mcpSecret, integrationauth.AudienceAPI)
	require.ErrorIs(t, err, errs.ErrUnauthorized)

	// Cross-audience updates and deletes must not touch the row.
	_, err = f.uc.Update(f.ctx, f.user.ID, integrationauth.Audience, item.PublicID, in)
	require.ErrorIs(t, err, errs.ErrNotFound)
	require.ErrorIs(t, f.uc.Delete(f.ctx, f.user.ID, integrationauth.Audience, item.PublicID), errs.ErrNotFound)
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.AudienceAPI)
	require.NoError(t, err)

	// The API audience accepts CMDB scopes the MCP audience does not offer.
	_, _, err = f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, biz.CreateInput{Name: "MCP cmdb", Scopes: []string{"cmdb:read"}})
	require.ErrorIs(t, err, errs.ErrInvalid)

	// Expired and deleted credentials fail authentication.
	past := time.Now().Add(-time.Hour)
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", item.PublicID).Update("expires_at", past).Error)
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.AudienceAPI)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Where("public_id = ?", item.PublicID).Update("expires_at", nil).Error)
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.AudienceAPI)
	require.NoError(t, err)
	require.NoError(t, f.uc.Delete(f.ctx, f.user.ID, integrationauth.AudienceAPI, item.PublicID))
	_, err = f.uc.AuthenticateKey(f.ctx, "ak_"+item.PublicID, secret, integrationauth.AudienceAPI)
	require.ErrorIs(t, err, errs.ErrUnauthorized)
}

func TestTokenBindsCreatingTenant(t *testing.T) {
	f := newFixture(t)
	ctx := tenantctx.With(f.ctx, tenantctx.Tenant{UserID: f.user.ID, TenantID: "org:7"})
	token, secret, err := f.uc.Create(ctx, f.user.ID, integrationauth.AudienceAPI, biz.CreateInput{
		Name: "org key", Scopes: []string{"cmdb:read"},
	})
	require.NoError(t, err)
	row, err := f.repo.Get(f.ctx, token.PublicID)
	require.NoError(t, err)
	require.Equal(t, "org:7", row.TenantID)
	identity, err := f.uc.AuthenticateKey(f.ctx, "ak_"+token.PublicID, secret, integrationauth.AudienceAPI)
	require.NoError(t, err)
	require.Equal(t, "org:7", identity.Owner.TenantID)
}
