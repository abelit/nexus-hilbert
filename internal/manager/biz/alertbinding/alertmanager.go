package alertbinding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/promauth"
)

const (
	defaultAlertmanagerTimeout   = 15 * time.Second
	maxAlertmanagerResponseBytes = 8 << 20
)

// AlertmanagerAlert is the subset of Alertmanager v2 /api/v2/alerts fields
// needed to build an Alertmanager webhook-shaped sample payload.
type AlertmanagerAlert struct {
	Labels       map[string]string       `json:"labels"`
	Annotations  map[string]string       `json:"annotations"`
	StartsAt     string                  `json:"startsAt"`
	EndsAt       string                  `json:"endsAt"`
	GeneratorURL string                  `json:"generatorURL"`
	Fingerprint  string                  `json:"fingerprint"`
	Status       AlertmanagerAlertStatus `json:"status"`
}

type AlertmanagerAlertStatus struct {
	State       string   `json:"state"`
	SilencedBy  []string `json:"silencedBy,omitempty"`
	InhibitedBy []string `json:"inhibitedBy,omitempty"`
}

// AlertmanagerClient calls Alertmanager's v2 alerts API. Empty baseURL leaves
// the client unconfigured (Alerts returns ErrSampleSourceNotConfigured).
type AlertmanagerClient struct {
	baseURL       string
	bearerToken   string
	basicUser     string
	basicPassword string
	client        *http.Client
}

func NewAlertmanagerClient(
	baseURL, bearerToken, basicUser, basicPassword string,
	tlsInsecure bool,
	tlsCAPath string,
	client *http.Client,
) (*AlertmanagerClient, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if client == nil {
		hc, err := promauth.BuildClient(
			promauth.TLSConfig{Insecure: tlsInsecure, CAPath: strings.TrimSpace(tlsCAPath)},
			nil,
			defaultAlertmanagerTimeout,
		)
		if err != nil {
			return nil, fmt.Errorf("alertbinding: alertmanager client: %w", err)
		}
		client = hc
	}
	return &AlertmanagerClient{
		baseURL:       base,
		bearerToken:   strings.TrimSpace(bearerToken),
		basicUser:     strings.TrimSpace(basicUser),
		basicPassword: basicPassword,
		client:        client,
	}, nil
}

func (c *AlertmanagerClient) Configured() bool {
	return c != nil && c.baseURL != ""
}

func (c *AlertmanagerClient) Alerts(ctx context.Context) ([]AlertmanagerAlert, error) {
	if !c.Configured() {
		return nil, ErrSampleSourceNotConfigured
	}
	reqCtx, cancel := context.WithTimeout(ctx, defaultAlertmanagerTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/api/v2/alerts", nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrSampleSourceUpstream, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "nexus-hilbert-alertbinding/1")
	if c.bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearerToken)
	} else if c.basicUser != "" || c.basicPassword != "" {
		req.SetBasicAuth(c.basicUser, c.basicPassword)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		var netErr net.Error
		if errors.Is(err, context.DeadlineExceeded) ||
			errors.Is(reqCtx.Err(), context.DeadlineExceeded) ||
			(errors.As(err, &netErr) && netErr.Timeout()) {
			return nil, fmt.Errorf("%w: %v", ErrSampleSourceTimeout, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrSampleSourceUpstream, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAlertmanagerResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read response: %v", ErrSampleSourceUpstream, err)
	}
	if len(body) > maxAlertmanagerResponseBytes {
		return nil, fmt.Errorf("%w: response too large", ErrSampleSourceUpstream)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: alertmanager returned status %d", ErrSampleSourceUpstream, resp.StatusCode)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "null" {
		return []AlertmanagerAlert{}, nil
	}
	var alerts []AlertmanagerAlert
	if err := json.Unmarshal(body, &alerts); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON response: %v", ErrSampleSourceUpstream, err)
	}
	if alerts == nil {
		return []AlertmanagerAlert{}, nil
	}
	return alerts, nil
}
