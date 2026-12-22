package alertbinding_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
)

func publishSeedBinding(t *testing.T, repo interface {
	CreateBinding(context.Context, *model.Binding) error
	PublishBinding(context.Context, string, string, uint64) (int, error)
}, key string) {
	t.Helper()
	ctx := context.Background()
	definition := definitionJSON("existing_app")
	if err := repo.CreateBinding(ctx, &model.Binding{
		Key: key, Name: key, DraftJSON: definition, CreatedBy: 1, UpdatedBy: 1,
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := repo.PublishBinding(ctx, key, definition, 1); err != nil {
		t.Fatalf("publish binding: %v", err)
	}
}

func TestTestSendForwardsMarkedPayloadAndReturnsResults(t *testing.T) {
	const morseResponse = `{"status":"success","code":201,"message":"流程实例创建/更新成功","data":[{"alert_id":"alert-1","form_instance_id":"inst-1","notify_status":"success","binding_key":"existing","binding_version":1}]}`
	type captured struct {
		method string
		path   string
		body   []byte
	}
	requests := make(chan captured, 1)
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests <- captured{method: r.Method, path: r.URL.Path, body: raw}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, morseResponse)
	}))
	defer morse.Close()

	router, repo, _ := newProxyRouter(t, "admin", &proxyMorseResolver{
		baseURL: morse.URL, token: "morse-token", timeoutSeconds: 5,
	})
	publishSeedBinding(t, repo, "existing")

	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/existing/test-send", map[string]any{
		"payload": json.RawMessage(samplePayload),
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("test-send status = %d body=%s", rec.Code, rec.Body)
	}
	out := decodeBody[biz.TestSendOutput](t, rec)
	if out.BindingKey != "existing" || out.BindingVersion != 1 || len(out.Results) != 1 {
		t.Fatalf("output = %+v", out)
	}
	if out.Results[0].FormInstanceID != "inst-1" || out.Results[0].NotifyStatus != "success" {
		t.Fatalf("result = %+v", out.Results[0])
	}
	req := <-requests
	if req.method != http.MethodPost {
		t.Errorf("morse method = %q, want POST", req.method)
	}
	if req.path != "/api/v1/webhook/dingtalk/yidaflow/instances/existing" {
		t.Errorf("morse path = %q", req.path)
	}
	var sent struct {
		Status string `json:"status"`
		Alerts []struct {
			Status      string            `json:"status"`
			Fingerprint string            `json:"fingerprint"`
			Annotations map[string]string `json:"annotations"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(req.body, &sent); err != nil {
		t.Fatalf("decode forwarded body: %v\n%s", err, req.body)
	}
	if sent.Status != "firing" || len(sent.Alerts) != 1 || sent.Alerts[0].Status != "firing" {
		t.Fatalf("forwarded envelope = %+v", sent)
	}
	if sent.Alerts[0].Annotations["title"] != "[测试] CPU high" || len(sent.Alerts[0].Fingerprint) != 16 {
		t.Fatalf("forwarded alert = %+v", sent.Alerts[0])
	}
}

func TestTestSendRejectsUnpublishedAndSurfacesMorseErrors(t *testing.T) {
	morse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"morse exploded"}`)
	}))
	defer morse.Close()

	router, repo, _ := newProxyRouter(t, "admin", &proxyMorseResolver{
		baseURL: morse.URL, token: "morse-token", timeoutSeconds: 5,
	})
	ctx := context.Background()
	if err := repo.CreateBinding(ctx, &model.Binding{
		Key: "draft-only", Name: "draft-only", DraftJSON: definitionJSON("existing_app"), CreatedBy: 1, UpdatedBy: 1,
	}); err != nil {
		t.Fatalf("seed draft binding: %v", err)
	}
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/draft-only/test-send", map[string]any{
		"payload": json.RawMessage(samplePayload),
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("unpublished status = %d body=%s, want 409", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "no published version") {
		t.Fatalf("unpublished body = %s", rec.Body)
	}

	publishSeedBinding(t, repo, "existing")
	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/existing/test-send", map[string]any{
		"payload": json.RawMessage(samplePayload),
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("upstream status = %d body=%s, want 502", rec.Code, rec.Body)
	}
	if body := decodeBody[struct {
		Code string `json:"code"`
	}](t, rec); body.Code != "morse_upstream_error" {
		t.Fatalf("upstream code = %q", body.Code)
	}

	rec = do(t, router, http.MethodPost, "/v1/alert-bindings/existing/test-send", map[string]any{
		"payload": json.RawMessage(`{"alerts":[]}`),
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty alerts status = %d body=%s, want 400", rec.Code, rec.Body)
	}
}

func TestTestSendRequiresAdmin(t *testing.T) {
	router, _, _ := newProxyRouter(t, "user", &proxyMorseResolver{baseURL: "http://morse.invalid"})
	rec := do(t, router, http.MethodPost, "/v1/alert-bindings/existing/test-send", map[string]any{
		"payload": json.RawMessage(samplePayload),
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d body=%s, want 403", rec.Code, rec.Body)
	}
}
