package alertbinding_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
	federationmodel "github.com/abelit/nexus-hilbert/internal/manager/model/federation"
)

type stubMorseResolver struct {
	baseURL        string
	token          string
	timeoutSeconds int
	err            error
	calls          atomic.Int32
}

func (r *stubMorseResolver) ResolveMorse(context.Context) (string, string, int, error) {
	r.calls.Add(1)
	return r.baseURL, r.token, r.timeoutSeconds, r.err
}

type capturedMorseRequest struct {
	method      string
	path        string
	auth        string
	contentType string
	body        []byte
}

func jsonEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	var av, bv any
	if err := json.Unmarshal(a, &av); err != nil {
		t.Fatalf("unmarshal %q: %v", string(a), err)
	}
	if err := json.Unmarshal(b, &bv); err != nil {
		t.Fatalf("unmarshal %q: %v", string(b), err)
	}
	return reflect.DeepEqual(av, bv)
}

func TestHTTPForwarderPreviewForwardsRequestAndReturnsResponseUnchanged(t *testing.T) {
	const responseBody = "{\n  \"results\": [],\n  \"warnings\": [\"warn\"]\n}\n"
	requests := make(chan capturedMorseRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests <- capturedMorseRequest{
			method:      r.Method,
			path:        r.URL.Path,
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        raw,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	resolver := &stubMorseResolver{baseURL: server.URL + "/", token: "secret-token", timeoutSeconds: 5}
	forwarder := biz.NewHTTPForwarder(resolver, nil)
	definition := json.RawMessage(`{"target":{"app":"prod_app","form_uuid":"FORM-1"}}`)
	payload := json.RawMessage(`{"alerts":[{"labels":{"severity":"critical"}}]}`)

	out, err := forwarder.Preview(context.Background(), definition, payload)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if string(out) != responseBody {
		t.Fatalf("response body changed:\ngot  %q\nwant %q", string(out), responseBody)
	}

	req := <-requests
	if req.method != http.MethodPost {
		t.Errorf("method = %q, want POST", req.method)
	}
	if req.path != "/api/v1/webhook/dingtalk/yida/bindings/preview" {
		t.Errorf("path = %q", req.path)
	}
	if req.auth != "Bearer secret-token" {
		t.Errorf("Authorization = %q, want Bearer secret-token", req.auth)
	}
	if !strings.HasPrefix(req.contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", req.contentType)
	}
	var sent struct {
		Binding json.RawMessage `json:"binding"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(req.body, &sent); err != nil {
		t.Fatalf("decode forwarded body %q: %v", string(req.body), err)
	}
	if !jsonEqual(t, sent.Binding, definition) {
		t.Errorf("forwarded binding = %s, want %s", sent.Binding, definition)
	}
	if !jsonEqual(t, sent.Payload, payload) {
		t.Errorf("forwarded payload = %s, want %s", sent.Payload, payload)
	}
	if resolver.calls.Load() != 1 {
		t.Errorf("resolver calls = %d, want 1", resolver.calls.Load())
	}
}

func TestHTTPForwarderTestSendPostsPayloadToPinnedBinding(t *testing.T) {
	const responseBody = `{"status":"success","code":201,"message":"ok","data":[{"alert_id":"a","form_instance_id":"i","notify_status":"success","binding_key":"prod","binding_version":1}]}`
	requests := make(chan capturedMorseRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests <- capturedMorseRequest{
			method:      r.Method,
			path:        r.URL.Path,
			auth:        r.Header.Get("Authorization"),
			contentType: r.Header.Get("Content-Type"),
			body:        raw,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	forwarder := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: server.URL, token: "secret-token", timeoutSeconds: 5}, nil)
	payload := json.RawMessage(`{"status":"firing","alerts":[{"labels":{"alertname":"Test"}}]}`)
	out, err := forwarder.TestSend(context.Background(), "prod", payload)
	if err != nil {
		t.Fatalf("TestSend: %v", err)
	}
	if string(out) != responseBody {
		t.Fatalf("response body changed: %q", string(out))
	}
	req := <-requests
	if req.method != http.MethodPost {
		t.Errorf("method = %q, want POST", req.method)
	}
	if req.path != "/api/v1/webhook/dingtalk/yidaflow/instances/prod" {
		t.Errorf("path = %q", req.path)
	}
	if req.auth != "Bearer secret-token" {
		t.Errorf("Authorization = %q", req.auth)
	}
	if !strings.HasPrefix(req.contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", req.contentType)
	}
	if !jsonEqual(t, req.body, payload) {
		t.Errorf("forwarded payload = %s, want %s", req.body, payload)
	}
}

func TestHTTPForwarderCapabilitiesOmitsAuthHeaderWhenTokenEmpty(t *testing.T) {
	const responseBody = `{"apps":["prod_app"],"templates":[],"field_types":["text"],"timestamp_actions":["start_instance"]}`
	requests := make(chan capturedMorseRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- capturedMorseRequest{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	forwarder := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: server.URL, timeoutSeconds: 5}, nil)
	out, err := forwarder.Capabilities(context.Background())
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if string(out) != responseBody {
		t.Fatalf("response body changed: %q", string(out))
	}
	req := <-requests
	if req.method != http.MethodGet {
		t.Errorf("method = %q, want GET", req.method)
	}
	if req.path != "/api/v1/webhook/dingtalk/yida/bindings/capabilities" {
		t.Errorf("path = %q", req.path)
	}
	if req.auth != "" {
		t.Errorf("Authorization = %q, want empty", req.auth)
	}
}

func TestHTTPForwarderPreview400ReturnsUpstreamErrorWithBody(t *testing.T) {
	const responseBody = `{"error":"preview validation failed","errors":[{"field":"fields[0].path","reason":"unknown path"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, responseBody)
	}))
	defer server.Close()

	forwarder := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: server.URL, timeoutSeconds: 5}, nil)
	_, err := forwarder.Preview(context.Background(), json.RawMessage(`{}`), json.RawMessage(`{"alerts":[]}`))
	if err == nil {
		t.Fatal("Preview succeeded, want error")
	}
	var upErr *biz.MorseUpstreamError
	if !errors.As(err, &upErr) {
		t.Fatalf("error type = %T, want *MorseUpstreamError: %v", err, err)
	}
	if upErr.StatusCode != http.StatusBadRequest {
		t.Errorf("StatusCode = %d, want 400", upErr.StatusCode)
	}
	if string(upErr.Body) != responseBody {
		t.Errorf("Body = %q, want %q", string(upErr.Body), responseBody)
	}
	if !errors.Is(err, biz.ErrMorsePreviewInvalid) {
		t.Errorf("error must wrap ErrMorsePreviewInvalid: %v", err)
	}
	if strings.Contains(upErr.Message, "\n") {
		t.Errorf("Message should be sanitized, got %q", upErr.Message)
	}
}

func TestHTTPForwarderMapsResolverErrorsAndUpstreamFailures(t *testing.T) {
	notConfigured := biz.NewHTTPForwarder(&stubMorseResolver{err: biz.ErrMorseNotConfigured}, nil)
	if _, err := notConfigured.Capabilities(context.Background()); !errors.Is(err, biz.ErrMorseNotConfigured) {
		t.Fatalf("resolution error = %v, want ErrMorseNotConfigured", err)
	}

	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := dead.URL
	dead.Close()
	unreachable := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: deadURL, timeoutSeconds: 2}, nil)
	_, err := unreachable.Preview(context.Background(), json.RawMessage(`{}`), json.RawMessage(`{"alerts":[]}`))
	if !errors.Is(err, biz.ErrMorseUpstream) {
		t.Fatalf("unreachable error = %v, want ErrMorseUpstream", err)
	}
}

func TestHTTPForwarderSanitizesNon2xxUpstreamBody(t *testing.T) {
	longTail := strings.Repeat("x", 2000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "{\"error\":\"internal failure\\nwith newline "+longTail+"\"}")
	}))
	defer server.Close()

	forwarder := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: server.URL, timeoutSeconds: 5}, nil)
	_, err := forwarder.Preview(context.Background(), json.RawMessage(`{}`), json.RawMessage(`{"alerts":[]}`))
	if !errors.Is(err, biz.ErrMorseUpstream) {
		t.Fatalf("error = %v, want ErrMorseUpstream", err)
	}
	var upErr *biz.MorseUpstreamError
	if !errors.As(err, &upErr) {
		t.Fatalf("error type = %T, want *MorseUpstreamError", err)
	}
	if upErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("StatusCode = %d, want 500", upErr.StatusCode)
	}
	if strings.Contains(upErr.Message, "\n") {
		t.Errorf("message not sanitized: %q", upErr.Message)
	}
	if len(upErr.Message) > 600 {
		t.Errorf("message not truncated: %d bytes", len(upErr.Message))
	}
	if !strings.Contains(upErr.Message, "internal failure with newline") {
		t.Errorf("message lost upstream reason: %q", upErr.Message)
	}
}

func TestHTTPForwarderTimeoutReturnsErrMorseTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	forwarder := biz.NewHTTPForwarder(&stubMorseResolver{baseURL: server.URL, timeoutSeconds: 1}, nil)
	_, err := forwarder.Capabilities(context.Background())
	if !errors.Is(err, biz.ErrMorseTimeout) {
		t.Fatalf("error = %v, want ErrMorseTimeout", err)
	}
}

type fakeConnectionSource struct {
	rows    []federationmodel.Connection
	err     error
	gotKind string
}

func (s *fakeConnectionSource) ListConnections(_ context.Context, kind string) ([]federationmodel.Connection, error) {
	s.gotKind = kind
	return s.rows, s.err
}

type fakeCredentialCipher struct {
	plain string
	err   error
	got   string
}

func (c *fakeCredentialCipher) Decrypt(cipher string) (string, error) {
	c.got = cipher
	return c.plain, c.err
}

func TestMorseConnectionResolverPicksDefaultEnabledConnectionAndDecryptsToken(t *testing.T) {
	source := &fakeConnectionSource{rows: []federationmodel.Connection{
		{ID: 1, Kind: federationmodel.KindExternalAlert, Name: "disabled-default", Enabled: false, IsDefault: true, BaseURL: "http://disabled", TimeoutSeconds: 3},
		{ID: 2, Kind: federationmodel.KindExternalAlert, Name: "enabled-first", Enabled: true, BaseURL: "http://first", TimeoutSeconds: 4},
		{ID: 3, Kind: federationmodel.KindExternalAlert, Name: "enabled-default", Enabled: true, IsDefault: true, BaseURL: "http://default", TimeoutSeconds: 7, AuthType: "bearer", AuthCipher: "sealed"},
	}}
	cipher := &fakeCredentialCipher{plain: `{"token":"tok-123","username":"user","password":"pass"}`}
	resolver := biz.NewMorseConnectionResolver(source, cipher)

	baseURL, token, timeoutSeconds, err := resolver.ResolveMorse(context.Background())
	if err != nil {
		t.Fatalf("ResolveMorse: %v", err)
	}
	if baseURL != "http://default" {
		t.Errorf("baseURL = %q, want http://default", baseURL)
	}
	if token != "tok-123" {
		t.Errorf("token = %q, want tok-123", token)
	}
	if timeoutSeconds != 7 {
		t.Errorf("timeoutSeconds = %d, want 7", timeoutSeconds)
	}
	if source.gotKind != federationmodel.KindExternalAlert {
		t.Errorf("kind = %q, want %q", source.gotKind, federationmodel.KindExternalAlert)
	}
	if cipher.got != "sealed" {
		t.Errorf("cipher = %q, want sealed", cipher.got)
	}
}

func TestMorseConnectionResolverFallsBackToFirstEnabled(t *testing.T) {
	source := &fakeConnectionSource{rows: []federationmodel.Connection{
		{ID: 1, Kind: federationmodel.KindExternalAlert, Name: "disabled", Enabled: false, IsDefault: true, BaseURL: "http://disabled"},
		{ID: 2, Kind: federationmodel.KindExternalAlert, Name: "first", Enabled: true, BaseURL: "http://first", TimeoutSeconds: 4},
		{ID: 3, Kind: federationmodel.KindExternalAlert, Name: "second", Enabled: true, BaseURL: "http://second", TimeoutSeconds: 5},
	}}
	resolver := biz.NewMorseConnectionResolver(source, &fakeCredentialCipher{})
	baseURL, token, timeoutSeconds, err := resolver.ResolveMorse(context.Background())
	if err != nil {
		t.Fatalf("ResolveMorse: %v", err)
	}
	if baseURL != "http://first" || token != "" || timeoutSeconds != 4 {
		t.Fatalf("got (%q, %q, %d), want (http://first, empty, 4)", baseURL, token, timeoutSeconds)
	}
}

func TestMorseConnectionResolverReturnsNotConfiguredWhenNoEnabledConnection(t *testing.T) {
	source := &fakeConnectionSource{rows: []federationmodel.Connection{
		{ID: 1, Kind: federationmodel.KindExternalAlert, Name: "disabled", Enabled: false, BaseURL: "http://disabled"},
	}}
	resolver := biz.NewMorseConnectionResolver(source, &fakeCredentialCipher{})
	if _, _, _, err := resolver.ResolveMorse(context.Background()); !errors.Is(err, biz.ErrMorseNotConfigured) {
		t.Fatalf("error = %v, want ErrMorseNotConfigured", err)
	}

	empty := biz.NewMorseConnectionResolver(&fakeConnectionSource{}, &fakeCredentialCipher{})
	if _, _, _, err := empty.ResolveMorse(context.Background()); !errors.Is(err, biz.ErrMorseNotConfigured) {
		t.Fatalf("empty error = %v, want ErrMorseNotConfigured", err)
	}
}

func TestMorseConnectionResolverWrapsCredentialFailure(t *testing.T) {
	source := &fakeConnectionSource{rows: []federationmodel.Connection{
		{ID: 1, Kind: federationmodel.KindExternalAlert, Name: "primary", Enabled: true, IsDefault: true, BaseURL: "http://primary", AuthCipher: "sealed"},
	}}
	resolver := biz.NewMorseConnectionResolver(source, &fakeCredentialCipher{err: errors.New("wrong key")})
	if _, _, _, err := resolver.ResolveMorse(context.Background()); !errors.Is(err, biz.ErrMorseCredential) {
		t.Fatalf("error = %v, want ErrMorseCredential", err)
	}
}
