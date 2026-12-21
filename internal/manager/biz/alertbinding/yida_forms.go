package alertbinding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultYidaFormsTimeout   = 15 * time.Second
	maxYidaFormsResponseBytes = 2 << 20
	yidaFormFieldsPathPrefix  = "/api/v1/webhook/dingtalk/yida/forms/"
)

var (
	// ErrYidaFormsNotConfigured means NEXUS_HILBERT_YIDA_FORMS_BASE_URL or
	// NEXUS_HILBERT_YIDA_FORMS_TOKEN is missing.
	ErrYidaFormsNotConfigured = errors.New("alertbinding: yida form metadata source is not configured")
	// ErrYidaFormsUpstream marks a transport failure or bad response from the
	// nexus-laplace-dingtalk form metadata endpoint.
	ErrYidaFormsUpstream = errors.New("alertbinding: yida form metadata upstream failed")
	// ErrYidaFormsTimeout marks a form metadata request that exceeded its timeout.
	ErrYidaFormsTimeout = errors.New("alertbinding: yida form metadata request timed out")
)

// YidaFormFieldsProvider looks up the selectable fields of one Yida form.
type YidaFormFieldsProvider interface {
	FormFields(ctx context.Context, formUUID string) (json.RawMessage, error)
}

// YidaFormsClient calls nexus-laplace-dingtalk's form component metadata
// endpoint. Credentials and URLs come from manager env config, not the DB.
type YidaFormsClient struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewYidaFormsClient constructs a client. Empty baseURL/token leaves the
// provider unconfigured (FormFields returns ErrYidaFormsNotConfigured).
func NewYidaFormsClient(baseURL, token string, client *http.Client) *YidaFormsClient {
	if client == nil {
		client = &http.Client{}
	}
	return &YidaFormsClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		client:  client,
	}
}

func (c *YidaFormsClient) FormFields(ctx context.Context, formUUID string) (json.RawMessage, error) {
	if c == nil || c.baseURL == "" || c.token == "" {
		return nil, ErrYidaFormsNotConfigured
	}
	formUUID = strings.TrimSpace(formUUID)
	if formUUID == "" {
		return nil, fmt.Errorf("%w: form_uuid is required", errors.New("invalid form uuid"))
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultYidaFormsTimeout)
	defer cancel()

	endpoint := c.baseURL + yidaFormFieldsPathPrefix + url.PathEscape(formUUID) + "/fields"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrYidaFormsUpstream, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.client.Do(req)
	if err != nil {
		if isTimeoutError(err, reqCtx) {
			return nil, fmt.Errorf("%w: %v", ErrYidaFormsTimeout, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrYidaFormsUpstream, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxYidaFormsResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %v", ErrYidaFormsUpstream, err)
	}
	if len(body) > maxYidaFormsResponseBytes {
		return nil, fmt.Errorf("%w: response too large", ErrYidaFormsUpstream)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: status %d", ErrYidaFormsUpstream, resp.StatusCode)
	}
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON response", ErrYidaFormsUpstream)
	}
	if env.Code != 0 && env.Code != http.StatusOK {
		return nil, fmt.Errorf("%w: upstream code %d: %s", ErrYidaFormsUpstream, env.Code, strings.TrimSpace(env.Message))
	}
	if !presentJSON(env.Data) {
		return nil, fmt.Errorf("%w: missing data", ErrYidaFormsUpstream)
	}
	var shaped struct {
		Fields []json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(env.Data, &shaped); err != nil || shaped.Fields == nil {
		return nil, fmt.Errorf("%w: response data has no fields array", ErrYidaFormsUpstream)
	}
	return env.Data, nil
}
