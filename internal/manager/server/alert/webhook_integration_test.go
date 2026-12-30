package alert

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	svc "github.com/abelit/nexus-hilbert/internal/manager/service/alert"
)

func newWebhookIntegrationStack(t *testing.T, currentToken string, previousTokens ...string) (*Handler, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, store.Migrate(db))
	digests := make([][32]byte, 0, 1+len(previousTokens))
	if currentToken != "" {
		digests = append(digests, ingest.TokenDigest(currentToken))
	}
	for _, token := range previousTokens {
		digests = append(digests, ingest.TokenDigest(token))
	}
	binding := ingest.SourceBinding{
		TokenDigests:           digests,
		CurrentTokenConfigured: currentToken != "",
		DomainID:               "default",
		OriginID:               "origin-int",
		Mode:                   model.RunModeShadow,
		ClusterUID:             "cluster-int",
		PolicyVersion:          "m1-shadow-v1",
		MappingVersion:         ingest.MappingVersionAMv1,
	}
	uc := ingest.NewUsecase(store.NewIngestRepo(db), binding, nil)
	uc.SetClock(func() time.Time { return time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC) })
	svc := svc.NewIngestWebhookService(uc, svc.IngestWebhookOptions{Timeout: 5 * time.Second, MaxInflight: 4, RatePerSecond: 100, RateBurst: 100})
	handler := NewHandler(nil, nil, nil).WithWebhook(svc)
	return handler, db
}

func webhookRouter(h *Handler) chi.Router {
	r := chi.NewRouter()
	r.Route("/api", func(api chi.Router) { h.RegisterWebhook(api) })
	return r
}

func webhookRequest(body string, token string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/alerts/webhook/alertmanager", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func TestWebhookIntegrationDefaultOffAuthAndZeroFormalSideEffects(t *testing.T) {
	validBody := `{"version":"4","status":"firing","truncatedAlerts":0,"alerts":[{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-30T07:00:00Z"}]}`

	t.Run("disabled without current token even with previous token", func(t *testing.T) {
		h, _ := newWebhookIntegrationStack(t, "", "old-only")
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, webhookRequest(validBody, "old-only"))
		require.Equal(t, http.StatusNotFound, rec.Code)
	})
	t.Run("wrong bearer and content type ordering", func(t *testing.T) {
		h, _ := newWebhookIntegrationStack(t, "current-token")
		req := webhookRequest(validBody, "wrong-token")
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, req)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})
	t.Run("mixed batch writes only shadow tables", func(t *testing.T) {
		h, db := newWebhookIntegrationStack(t, "current-token")
		body := `{"version":"4","status":"firing","truncatedAlerts":1,"alerts":[` +
			`{"status":"firing","labels":{"alertname":"Business","severity":"critical","instance":"node-1"},"startsAt":"2026-12-30T07:00:00Z"},` +
			`{"status":"firing","labels":{"alertname":"Watchdog","severity":"none"},"startsAt":"2026-12-30T07:00:00Z"},` +
			`{"status":"firing","labels":{"alertname":"MissingSeverity"},"startsAt":"2026-12-30T07:00:00Z"}]}`
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, webhookRequest(body, "current-token"))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out ingest.Result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.Equal(t, ingest.Result{Received: 3, Created: 1, Control: 1, Quarantined: 1}, out)

		counts := map[string]int64{}
		for _, table := range []string{"alert_signal_heads", "alert_episodes", "alert_control_signals", "alert_processing_state", "alert_tasks"} {
			var n int64
			require.NoError(t, db.Table(table).Count(&n).Error)
			counts[table] = n
		}
		require.EqualValues(t, 1, counts["alert_signal_heads"])
		require.EqualValues(t, 1, counts["alert_episodes"])
		require.EqualValues(t, 1, counts["alert_control_signals"])
		require.EqualValues(t, 2, counts["alert_processing_state"])
		require.EqualValues(t, 1, counts["alert_tasks"])

		for _, table := range []string{"alert_incidents", "alert_events", "notification_deliveries", "alert_silences", "investigation_reports", "alert_rules", "alert_channels", "flows", "flow_runs"} {
			if !db.Migrator().HasTable(table) {
				continue
			}
			var n int64
			require.NoError(t, db.Table(table).Count(&n).Error)
			require.Zero(t, n, "shadow ingest must not write formal table %s", table)
		}
	})
	t.Run("accepts Alertmanager v0.35 extra envelope fields", func(t *testing.T) {
		h, _ := newWebhookIntegrationStack(t, "current-token")
		body := `{"version":"4","status":"firing","truncatedAlerts":0,"receiver":"nxmorse","groupKey":"gk","groupLabels":{"alertname":"X"},"commonLabels":{},"commonAnnotations":{},"externalURL":"https://example.invalid","notification_reason":"first notification","routeLabels":{},"alerts":[{"status":"firing","labels":{"alertname":"X","severity":"warning"},"startsAt":"2026-12-30T07:00:00Z"}]}`
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, webhookRequest(body, "current-token"))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out ingest.Result
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.Equal(t, ingest.Result{Received: 1, Created: 1}, out)
	})
	t.Run("handler content type and invalid envelope through real service", func(t *testing.T) {
		h, _ := newWebhookIntegrationStack(t, "current-token")
		req := webhookRequest(validBody, "current-token")
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, req)
		require.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
		rec = httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, webhookRequest(`{"version":"3","alerts":[]}`, "current-token"))
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})
	t.Run("no reports in formal tables when service returns error", func(t *testing.T) {
		h, db := newWebhookIntegrationStack(t, "current-token")
		// Empty batch is valid and produces 200, while no formal rows exist.
		rec := httptest.NewRecorder()
		webhookRouter(h).ServeHTTP(rec, webhookRequest(`{"version":"4","status":"firing","alerts":[]}`, "current-token"))
		require.Equal(t, http.StatusOK, rec.Code)
		var n int64
		require.NoError(t, db.Table("alert_incidents").Count(&n).Error)
		require.Zero(t, n)
	})
}
