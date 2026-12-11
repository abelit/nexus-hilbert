package server_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	biz "github.com/abelit/nexus-hilbert/internal/iam/biz/integrationtoken"
	store "github.com/abelit/nexus-hilbert/internal/iam/data/integrationtoken"
	users "github.com/abelit/nexus-hilbert/internal/iam/data/user/sqlite"
	"github.com/abelit/nexus-hilbert/internal/iam/model"
	iamserver "github.com/abelit/nexus-hilbert/internal/iam/server"
	"github.com/abelit/nexus-hilbert/internal/pkg/apiscope"
	"github.com/abelit/nexus-hilbert/internal/pkg/auditctx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/integrationauth"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type auditRecorder struct {
	fail   bool
	events []auditctx.Event
}

func (a *auditRecorder) Record(_ context.Context, event auditctx.Event) error {
	if a.fail {
		return errors.New("audit unavailable")
	}
	a.events = append(a.events, event)
	return nil
}

type accessKeyFixture struct {
	ctx     context.Context
	db      *gorm.DB
	repo    *store.Store
	uc      *biz.Usecase
	audit   *auditRecorder
	user    *model.User
	handler http.Handler
}

func newAccessKeyFixture(t *testing.T, role string) *accessKeyFixture {
	t.Helper()
	ctx := context.Background()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "iam.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, store.Migrate(db))
	user := &model.User{Email: "admin@example.test", Role: role, Status: model.StatusActive}
	require.NoError(t, db.Create(user).Error)

	audit := &auditRecorder{}
	repo := store.New(db)
	uc := biz.New(repo, users.NewRepo(db), audit)
	router := chi.NewRouter()
	tenant := tenantctx.Tenant{UserID: user.ID, Email: user.Email, Role: user.Role, IsSuperuser: role == model.RoleAdmin}
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(tenantctx.With(r.Context(), tenant)))
		})
	})
	iamserver.NewAccessKeyHandler(uc).Register(router)
	return &accessKeyFixture{ctx: ctx, db: db, repo: repo, uc: uc, audit: audit, user: user, handler: router}
}

func (f *accessKeyFixture) do(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return body
}

func (f *accessKeyFixture) create(t *testing.T, body map[string]any) (map[string]any, string, string) {
	t.Helper()
	rec := f.do(t, http.MethodPost, "/v1/iam/access-keys", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	out := decodeMap(t, rec)
	item, ok := out["item"].(map[string]any)
	require.True(t, ok, "body: %s", rec.Body.String())
	publicID, ok := item["public_id"].(string)
	require.True(t, ok)
	secret, ok := out["secret_key"].(string)
	require.True(t, ok)
	return out, publicID, secret
}

func TestAccessKeysCreateReturnsOneTimeSecret(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)
	out, publicID, secret := f.create(t, map[string]any{
		"name":   "CI sync",
		"scopes": []string{"devices:read", "cmdb:read", "cmdb:read"},
	})
	require.Equal(t, "ak_"+publicID, out["access_key"])
	require.Len(t, secret, 64)
	_, err := hex.DecodeString(secret)
	require.NoError(t, err)

	item := out["item"].(map[string]any)
	require.Len(t, item, 6, "only AccessKeyDTO fields may be returned: %v", item)
	for _, key := range []string{"public_id", "name", "scopes", "created_at", "expires_at", "last_used_at"} {
		_, ok := item[key]
		require.True(t, ok, "missing %q: %v", key, item)
	}
	require.NotContains(t, item, "secret_key")
	require.NotContains(t, item, "secret_hash")
	require.Equal(t, "CI sync", item["name"])
	require.Equal(t, []any{"cmdb:read", "devices:read"}, item["scopes"])
	require.Nil(t, item["expires_at"])
	require.Nil(t, item["last_used_at"])

	row, err := f.repo.Get(f.ctx, publicID)
	require.NoError(t, err)
	require.Equal(t, integrationauth.AudienceAPI, row.Audience)
	require.Len(t, row.SecretHash, 32)
	require.NotEqual(t, secret, string(row.SecretHash))
}

func TestAccessKeysListOmitsSecretAndReturnsScopes(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)
	_, publicID, _ := f.create(t, map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read"}})

	rec := f.do(t, http.MethodGet, "/v1/iam/access-keys", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret_key")
	require.NotContains(t, rec.Body.String(), "secret_hash")

	var list struct {
		Items  []map[string]any `json:"items"`
		Total  int64            `json:"total"`
		Scopes []string         `json:"scopes"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Items, 1)
	require.EqualValues(t, 1, list.Total)
	require.Equal(t, apiscope.MachineScopes(), list.Scopes)
	require.Equal(t, publicID, list.Items[0]["public_id"])
}

func TestAccessKeysUpdateKeepsSecret(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)
	_, publicID, secret := f.create(t, map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read", "devices:read"}})

	expires := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	rec := f.do(t, http.MethodPut, "/v1/iam/access-keys/"+publicID, map[string]any{
		"name":       "Renamed",
		"scopes":     []string{"devices:read"},
		"expires_at": expires,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "secret_key")
	out := decodeMap(t, rec)
	item := out["item"].(map[string]any)
	require.Equal(t, "Renamed", item["name"])
	require.Equal(t, []any{"devices:read"}, item["scopes"])
	require.NotNil(t, item["expires_at"])

	identity, err := f.uc.AuthenticateKey(f.ctx, "ak_"+publicID, secret, integrationauth.AudienceAPI)
	require.NoError(t, err)
	require.True(t, identity.Allows("devices:read"))
	require.False(t, identity.Allows("cmdb:read"))
}

func TestAccessKeysDelete(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)
	_, publicID, _ := f.create(t, map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read"}})

	rec := f.do(t, http.MethodDelete, "/v1/iam/access-keys/"+publicID, nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	rec = f.do(t, http.MethodGet, "/v1/iam/access-keys", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct {
		Items []map[string]any `json:"items"`
		Total int64            `json:"total"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Empty(t, list.Items)
	require.Zero(t, list.Total)
}

func TestAccessKeysRequireAdmin(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleUser)
	rec := f.do(t, http.MethodGet, "/v1/iam/access-keys", nil)
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	rec = f.do(t, http.MethodPost, "/v1/iam/access-keys", map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read"}})
	require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
}

func TestAccessKeysRejectScopesOutsideMachineSurface(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)
	// devices:read + devices:write is a valid API credential pair (the write
	// scope's read prerequisite is present), so only the handler's
	// MachineScopes() narrowing can reject it: devices:write grants no
	// machine-callable manager operation.
	rec := f.do(t, http.MethodPost, "/v1/iam/access-keys", map[string]any{"name": "CI sync", "scopes": []string{"devices:read", "devices:write"}})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	_, publicID, _ := f.create(t, map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read"}})
	rec = f.do(t, http.MethodPut, "/v1/iam/access-keys/"+publicID, map[string]any{"name": "CI sync", "scopes": []string{"devices:read", "devices:write"}})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

func TestAccessKeysAudienceGuardAndAuditActions(t *testing.T) {
	f := newAccessKeyFixture(t, model.RoleAdmin)

	_, _, err := f.uc.Create(f.ctx, f.user.ID, "unknown-audience", biz.CreateInput{Name: "dead", Scopes: []string{"cmdb:read"}})
	require.ErrorIs(t, err, errs.ErrInvalid)
	var count int64
	require.NoError(t, f.db.Model(&model.IntegrationToken{}).Count(&count).Error)
	require.Zero(t, count)

	_, publicID, _ := f.create(t, map[string]any{"name": "CI sync", "scopes": []string{"cmdb:read"}})
	rec := f.do(t, http.MethodPut, "/v1/iam/access-keys/"+publicID, map[string]any{"name": "Renamed", "scopes": []string{"cmdb:read"}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(t, http.MethodDelete, "/v1/iam/access-keys/"+publicID, nil)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	_, _, err = f.uc.Create(f.ctx, f.user.ID, integrationauth.Audience, biz.CreateInput{Name: "MCP", Scopes: []string{"devices:read"}})
	require.NoError(t, err)

	actions := make([]string, 0, len(f.audit.events))
	for _, event := range f.audit.events {
		actions = append(actions, event.Action)
	}
	require.Equal(t, []string{
		auditctx.ActionAccessKeyCreate,
		auditctx.ActionAccessKeyUpdate,
		auditctx.ActionAccessKeyDelete,
		auditctx.ActionMCPTokenCreate,
	}, actions)
}
