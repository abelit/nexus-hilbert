package alertbinding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	federationbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/federation"
	federationmodel "github.com/abelit/nexus-hilbert/internal/manager/model/federation"
)

const (
	defaultMorseTimeout              = 10 * time.Second
	maxMorseResponseBytes            = 4 << 20
	morsePreviewPath                 = "/api/v1/webhook/dingtalk/yida/bindings/preview"
	morseCapabilitiesPath            = "/api/v1/webhook/dingtalk/yida/bindings/capabilities"
	morseYidaFlowInstancesPathPrefix = "/api/v1/webhook/dingtalk/yidaflow/instances/"
	maxUpstreamMessageLength         = 512
)

var (
	// ErrMorseNotConfigured means no enabled external_alert federation
	// connection exists to forward preview/capabilities requests to.
	ErrMorseNotConfigured = errors.New("alertbinding: morse external_alert connection is not configured")
	// ErrMorsePreviewInvalid marks an upstream 400 from Morse preview. The
	// caller passes the field-error body through to the administrator.
	ErrMorsePreviewInvalid = errors.New("alertbinding: morse preview rejected the request")
	// ErrMorseUpstream marks a transport failure or a non-400/2xx response.
	ErrMorseUpstream = errors.New("alertbinding: morse upstream request failed")
	// ErrMorseTimeout marks a Morse request that exceeded the connection timeout.
	ErrMorseTimeout = errors.New("alertbinding: morse request timed out")
	// ErrMorseCredential means the stored connection credential could not be
	// decrypted or decoded; an administrator must re-save the connection.
	ErrMorseCredential = errors.New("alertbinding: stored morse credential cannot be decrypted")
)

// MorseResolver resolves the target Morse endpoint and credential. Production
// wiring reads federation_connections; tests inject a fake.
type MorseResolver interface {
	ResolveMorse(ctx context.Context) (baseURL, token string, timeoutSeconds int, err error)
}

// MorseUpstreamError describes a non-2xx Morse response. Body is preserved
// only for 400 preview responses so field-level validation errors survive.
type MorseUpstreamError struct {
	StatusCode int
	Body       json.RawMessage
	Message    string
}

func (e *MorseUpstreamError) Error() string {
	return fmt.Sprintf("alertbinding: morse returned status %d: %s", e.StatusCode, e.Message)
}

func (e *MorseUpstreamError) Unwrap() error {
	if e.StatusCode == http.StatusBadRequest {
		return ErrMorsePreviewInvalid
	}
	return ErrMorseUpstream
}

// HTTPForwarder forwards preview and capabilities calls to nexus-morse over
// HTTP. It never persists anything.
type HTTPForwarder struct {
	resolver MorseResolver
	client   *http.Client
}

func NewHTTPForwarder(resolver MorseResolver, client *http.Client) *HTTPForwarder {
	if client == nil {
		client = &http.Client{}
	}
	return &HTTPForwarder{resolver: resolver, client: client}
}

func (f *HTTPForwarder) Preview(ctx context.Context, definition, payload json.RawMessage) (json.RawMessage, error) {
	body, err := json.Marshal(struct {
		Binding json.RawMessage `json:"binding"`
		Payload json.RawMessage `json:"payload"`
	}{
		Binding: definition,
		Payload: payload,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: encode preview request: %v", ErrMorseUpstream, err)
	}
	return f.doJSON(ctx, http.MethodPost, morsePreviewPath, body)
}

func (f *HTTPForwarder) Capabilities(ctx context.Context) (json.RawMessage, error) {
	return f.doJSON(ctx, http.MethodGet, morseCapabilitiesPath, nil)
}

// TestSend posts the marked Alertmanager test payload to Morse's pinned
// binding create endpoint. The caller validates the published binding first.
func (f *HTTPForwarder) TestSend(ctx context.Context, key string, payload json.RawMessage) (json.RawMessage, error) {
	path := morseYidaFlowInstancesPathPrefix + url.PathEscape(strings.TrimSpace(key))
	return f.doJSON(ctx, http.MethodPost, path, payload)
}

func (f *HTTPForwarder) doJSON(ctx context.Context, method, path string, body []byte) (json.RawMessage, error) {
	if f == nil || f.resolver == nil {
		return nil, ErrMorseNotConfigured
	}
	baseURL, token, timeoutSeconds, err := f.resolver.ResolveMorse(ctx)
	if err != nil {
		return nil, fmt.Errorf("alertbinding: resolve morse connection: %w", err)
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("%w: connection has no base_url", ErrMorseNotConfigured)
	}
	timeout := defaultMorseTimeout
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrMorseUpstream, err)
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		if isTimeoutError(err, reqCtx) {
			return nil, fmt.Errorf("%w: %v", ErrMorseTimeout, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrMorseUpstream, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMorseResponseBytes+1))
	if err != nil {
		if isTimeoutError(err, reqCtx) {
			return nil, fmt.Errorf("%w: %v", ErrMorseTimeout, err)
		}
		return nil, fmt.Errorf("%w: read response: %v", ErrMorseUpstream, err)
	}
	if int64(len(raw)) > maxMorseResponseBytes {
		return nil, fmt.Errorf("%w: response exceeds %d bytes", ErrMorseUpstream, maxMorseResponseBytes)
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && !json.Valid(trimmed) {
			return nil, fmt.Errorf("%w: response is not valid JSON", ErrMorseUpstream)
		}
		return json.RawMessage(raw), nil
	}

	upErr := &MorseUpstreamError{
		StatusCode: resp.StatusCode,
		Message:    sanitizeUpstreamMessage(resp.StatusCode, raw),
	}
	if resp.StatusCode == http.StatusBadRequest && json.Valid(bytes.TrimSpace(raw)) {
		upErr.Body = append(json.RawMessage(nil), raw...)
	}
	return nil, upErr
}

func isTimeoutError(err error, ctx context.Context) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func sanitizeUpstreamMessage(status int, body []byte) string {
	msg := extractUpstreamMessage(body)
	msg = sanitizeText(msg)
	if msg == "" {
		msg = http.StatusText(status)
	}
	if msg == "" {
		msg = "upstream error"
	}
	return msg
}

func extractUpstreamMessage(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(trimmed, &envelope) == nil {
		for _, key := range []string{"error", "message", "detail"} {
			raw, ok := envelope[key]
			if !ok {
				continue
			}
			var text string
			if json.Unmarshal(raw, &text) == nil && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return string(trimmed)
}

func sanitizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || unicode.IsSpace(r):
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		case r < 0x20 || r == 0x7f:
			// Drop other control characters.
		default:
			b.WriteRune(r)
			prevSpace = false
		}
	}
	out := strings.TrimSpace(b.String())
	if len(out) > maxUpstreamMessageLength {
		cut := maxUpstreamMessageLength
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = strings.TrimSpace(out[:cut]) + "..."
	}
	return out
}

// ConnectionSource lists persisted federation connections. The production
// implementation is internal/manager/data/federation/store.Repo.
type ConnectionSource interface {
	ListConnections(ctx context.Context, kind string) ([]federationmodel.Connection, error)
}

// MorseConnectionResolver resolves the default enabled external_alert
// connection (or the first enabled one) and decrypts its stored token.
type MorseConnectionResolver struct {
	source ConnectionSource
	crypto federationbiz.CredentialCipher
}

func NewMorseConnectionResolver(source ConnectionSource, crypto federationbiz.CredentialCipher) *MorseConnectionResolver {
	return &MorseConnectionResolver{source: source, crypto: crypto}
}

func (r *MorseConnectionResolver) ResolveMorse(ctx context.Context) (string, string, int, error) {
	if r == nil || r.source == nil {
		return "", "", 0, ErrMorseNotConfigured
	}
	rows, err := r.source.ListConnections(ctx, federationmodel.KindExternalAlert)
	if err != nil {
		return "", "", 0, fmt.Errorf("alertbinding: list morse connections: %w", err)
	}
	var picked *federationmodel.Connection
	for i := range rows {
		if !rows[i].Enabled {
			continue
		}
		if rows[i].IsDefault {
			picked = &rows[i]
			break
		}
		if picked == nil {
			picked = &rows[i]
		}
	}
	if picked == nil {
		return "", "", 0, ErrMorseNotConfigured
	}
	baseURL := strings.TrimSpace(picked.BaseURL)
	if baseURL == "" {
		return "", "", 0, fmt.Errorf("%w: connection %q has no base_url", ErrMorseNotConfigured, picked.Name)
	}
	creds, err := federationbiz.OpenCredentials(picked.AuthCipher, r.crypto)
	if err != nil {
		return "", "", 0, fmt.Errorf("%w: connection %q: %v", ErrMorseCredential, picked.Name, err)
	}
	return baseURL, creds.Token, picked.TimeoutSeconds, nil
}
