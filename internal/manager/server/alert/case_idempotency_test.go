package alert

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

type fakeCaseIdemStore struct {
	records map[string]*model.CaseIdempotencyKey
	nextID  uint64
	deletes int
}

func newFakeCaseIdemStore() *fakeCaseIdemStore {
	return &fakeCaseIdemStore{records: map[string]*model.CaseIdempotencyKey{}}
}

func idemMapKey(owner, operation, key string) string { return owner + "|" + operation + "|" + key }

func (s *fakeCaseIdemStore) BeginCaseIdempotency(_ context.Context, owner, operation, key, requestHash string, now, expires time.Time) (*model.CaseIdempotencyKey, bool, error) {
	k := idemMapKey(owner, operation, key)
	if rec, ok := s.records[k]; ok && now.Before(rec.ExpiresAt) {
		cp := *rec
		return &cp, false, nil
	}
	s.nextID++
	rec := &model.CaseIdempotencyKey{ID: s.nextID, Owner: owner, Operation: operation, Key: key, RequestHash: requestHash, Status: model.CaseIdempotencyInProgress, ExpiresAt: expires}
	s.records[k] = rec
	cp := *rec
	return &cp, true, nil
}

func (s *fakeCaseIdemStore) CompleteCaseIdempotency(_ context.Context, id uint64, status int, body []byte, _ time.Time) error {
	for _, rec := range s.records {
		if rec.ID == id {
			rec.Status = model.CaseIdempotencyCompleted
			rec.ResponseStatus = status
			rec.ResponseBody = string(body)
			return nil
		}
	}
	return nil
}

func (s *fakeCaseIdemStore) DeleteCaseIdempotency(_ context.Context, id uint64) error {
	s.deletes++
	for k, rec := range s.records {
		if rec.ID == id {
			delete(s.records, k)
		}
	}
	return nil
}

func idemRequest(method, path, body, role, key string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if role != "" {
		req = req.WithContext(tenantctx.With(req.Context(), tenantctx.Tenant{UserID: 7, Role: role}))
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return req
}

func TestCaseHTTPIdempotencyReplayConflictAndRoleCleanup(t *testing.T) {
	fake := &fakeCaseService{}
	store := newFakeCaseIdemStore()
	h := NewHandler(nil, nil, nil).WithCases(fake).WithCaseIdempotency(store)
	r := chi.NewRouter()
	h.Register(r)

	missing := httptest.NewRecorder()
	r.ServeHTTP(missing, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "user", ""))
	require.Equal(t, 400, missing.Code, missing.Body.String())
	require.Equal(t, 0, fake.claimCalls)

	first := httptest.NewRecorder()
	r.ServeHTTP(first, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{"expected_version":1}`, "user", "key-1"))
	require.Equal(t, 200, first.Code, first.Body.String())
	require.Equal(t, 1, fake.claimCalls)

	replay := httptest.NewRecorder()
	r.ServeHTTP(replay, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{ "expected_version" : 1 }`, "user", "key-1"))
	require.Equal(t, 200, replay.Code, replay.Body.String())
	require.Equal(t, first.Body.String(), replay.Body.String())
	require.Equal(t, "true", replay.Header().Get("Idempotency-Replayed"))
	require.Equal(t, 1, fake.claimCalls, "same key and same content must replay without re-running mutation")

	conflict := httptest.NewRecorder()
	r.ServeHTTP(conflict, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{"expected_version":2}`, "user", "key-1"))
	require.Equal(t, 409, conflict.Code, conflict.Body.String())
	require.Equal(t, 1, fake.claimCalls)

	// Failed authorization must release the key instead of caching a denial.
	denied := httptest.NewRecorder()
	r.ServeHTTP(denied, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "viewer", "key-viewer"))
	require.Equal(t, 403, denied.Code)
	for _, rec := range store.records {
		require.NotEqual(t, "key-viewer", rec.Key, "non-2xx responses must not retain an idempotency reservation")
	}
	require.Positive(t, store.deletes)

	second := httptest.NewRecorder()
	r.ServeHTTP(second, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "user", "key-2"))
	require.Equal(t, 200, second.Code)
	require.Equal(t, 2, fake.claimCalls)
}

func TestCaseHTTPIdempotencyInProgressConflict(t *testing.T) {
	fake := &fakeCaseService{}
	store := newFakeCaseIdemStore()
	now := time.Now().UTC()
	store.records[idemMapKey("user:7", "POST /v1/alert-cases/1/claim", "inflight")] = &model.CaseIdempotencyKey{
		ID: 9, Owner: "user:7", Operation: "POST /v1/alert-cases/1/claim", Key: "inflight",
		RequestHash: "pending", Status: model.CaseIdempotencyInProgress, ExpiresAt: now.Add(time.Hour),
	}
	h := NewHandler(nil, nil, nil).WithCases(fake).WithCaseIdempotency(store)
	r := chi.NewRouter()
	h.Register(r)
	rec := httptest.NewRecorder()
	// Hash mismatch with the in-flight reservation returns 409.
	r.ServeHTTP(rec, idemRequest(http.MethodPost, "/v1/alert-cases/1/claim", `{}`, "user", "inflight"))
	require.Equal(t, 409, rec.Code, rec.Body.String())
	require.Equal(t, 0, fake.claimCalls)
}
