package infraconnector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

// Wire paths on the manager and CMDB services.
const (
	tokenPath                  = "/api/v1/auth/aksk/token"
	devicesSnapshotPath        = "/api/v1/infra-sync/v1/devices"
	networkDevicesSnapshotPath = "/api/v1/infra-sync/v1/network-devices"
	clustersSnapshotPath       = "/api/v1/infra-sync/v1/k8s/clusters"
	nodesSnapshotPath          = "/api/v1/infra-sync/v1/k8s/nodes"
	projectionBatchesPath      = "/api/v1/cmdb/projection/v1/batches"

	syncConfigPath     = "/api/v1/infra-sync/v1/config"
	claimRequestPath   = "/api/v1/infra-sync/v1/requests/claim"
	completeRequestFmt = "/api/v1/infra-sync/v1/requests/%d/result"
)

const (
	// snapshotPageLimit is the page size requested from the manager snapshot
	// API (its default and widely supported value).
	snapshotPageLimit = 100
	// maxSnapshotPages bounds cursor pagination so a misbehaving server cannot
	// keep a sync loop alive forever.
	maxSnapshotPages = 10000
	// maxResponseBodyBytes bounds any single response body read by the clients.
	maxResponseBodyBytes = 16 << 20
	// maxErrorBodyBytes bounds the response snippet copied into an error.
	maxErrorBodyBytes = 2 << 10
	// tokenExpirySkew refreshes the cached machine JWT this long before expiry.
	tokenExpirySkew = 60 * time.Second
	// maxExpiresInSeconds is a defensive upper bound for an exchanged token.
	maxExpiresInSeconds = int64(365 * 24 * 60 * 60)
)

// SnapshotItem is one entity in a manager snapshot page. Values only carries
// the static fields the manager exposes; runtime fields are excluded by the
// manager read model.
type SnapshotItem struct {
	SourceID   string            `json:"source_id"`
	Revision   string            `json:"revision"`
	ObservedAt time.Time         `json:"observed_at"`
	Deleted    bool              `json:"deleted"`
	DeletedAt  *time.Time        `json:"deleted_at,omitempty"`
	Values     map[string]any    `json:"values"`
	References map[string]string `json:"references,omitempty"`
}

// Snapshot is the fully paginated result of one manager snapshot endpoint.
type Snapshot struct {
	Entity     string
	SnapshotAt time.Time
	Items      []SnapshotItem
	Total      int64
	TotalSeen  int
}

// BatchItem is one entity in a CMDB projection batch.
type BatchItem struct {
	ItemKey    string            `json:"item_key"`
	EntityType string            `json:"entity_type"`
	SourceID   string            `json:"source_id"`
	Model      string            `json:"model"`
	Values     map[string]any    `json:"values"`
	References map[string]string `json:"references,omitempty"`
}

// BatchRequest is one projection batch submitted to the CMDB.
type BatchRequest struct {
	BatchID        string      `json:"batch_id"`
	SourceSystem   string      `json:"source_system"`
	SourceRevision string      `json:"source_revision"`
	ObservedAt     time.Time   `json:"observed_at"`
	DryRun         bool        `json:"dry_run"`
	AllowRecreate  bool        `json:"allow_recreate,omitempty"`
	Items          []BatchItem `json:"items"`
}

// BatchCounts mirrors the aggregate counts returned by the projection API.
type BatchCounts struct {
	Total     int `json:"total"`
	Applied   int `json:"applied"`
	Unchanged int `json:"unchanged"`
	Conflict  int `json:"conflict"`
	Rejected  int `json:"rejected"`
}

// BatchItemResult is the per-item outcome returned by the projection API.
type BatchItemResult struct {
	ItemKey    string `json:"item_key"`
	EntityType string `json:"entity_type"`
	SourceID   string `json:"source_id"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	CIID       *int64 `json:"ci_id,omitempty"`
}

// BatchResult is the CMDB response for one projection batch.
type BatchResult struct {
	BatchID        string            `json:"batch_id"`
	SourceSystem   string            `json:"source_system"`
	SourceRevision string            `json:"source_revision"`
	DryRun         bool              `json:"dry_run"`
	Items          []BatchItemResult `json:"items"`
	Counts         BatchCounts       `json:"counts"`
}

// RemoteConfig is the admin-editable configuration returned by the manager.
// Zero values mean "not supplied" and keep the connector's startup config.
type RemoteConfig struct {
	Enabled         bool                          `json:"enabled"`
	IntervalSeconds int                           `json:"interval_seconds"`
	DryRun          bool                          `json:"dry_run"`
	DeviceModel     string                        `json:"device_model"`
	K8sClusterModel string                        `json:"k8s_cluster_model"`
	K8sNodeModel    string                        `json:"k8s_node_model"`
	Sources         []infrasyncspec.SourceMapping `json:"sources,omitempty"`
}

// SyncRequest is one claimed manual sync request.
type SyncRequest struct {
	ID         uint64 `json:"id"`
	TargetType string `json:"target_type"`
	TargetID   uint64 `json:"target_id"`
	SourceID   string `json:"source_id"`
	TargetName string `json:"target_name"`
}

// RequestResult reports the terminal outcome of a manual request.
type RequestResult struct {
	ConnectorID string  `json:"connector_id"`
	Status      string  `json:"status"`
	Message     string  `json:"message"`
	BatchID     string  `json:"batch_id,omitempty"`
	CIID        *uint64 `json:"ci_id,omitempty"`
}

type exchangeRequest struct {
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
}

type exchangeResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

// TokenSource exchanges the configured AK/SK for a cached machine JWT. It is
// safe for concurrent use: a single exchange serves concurrent callers.
type TokenSource struct {
	managerURL string
	accessKey  string
	secretKey  string
	httpClient *http.Client
	now        func() time.Time

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

// NewTokenSource builds a TokenSource for cfg using its own HTTP client.
func NewTokenSource(cfg Config) *TokenSource {
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	managerURL := strings.TrimRight(strings.TrimSpace(cfg.ManagerURL), "/")
	return newTokenSource(managerURL, cfg.AccessKey, cfg.SecretKey, &http.Client{Timeout: timeout}, time.Now)
}

func newTokenSource(managerURL, accessKey, secretKey string, httpClient *http.Client, now func() time.Time) *TokenSource {
	if now == nil {
		now = time.Now
	}
	return &TokenSource{
		managerURL: managerURL,
		accessKey:  accessKey,
		secretKey:  secretKey,
		httpClient: httpClient,
		now:        now,
	}
}

// Token returns a cached access token, exchanging the AK/SK pair when the
// cache is empty or within the expiry skew.
func (s *TokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && s.now().Before(s.expiresAt) {
		return s.token, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	token, lifetime, err := s.exchange(ctx)
	if err != nil {
		return "", err
	}
	s.token = token
	s.expiresAt = s.now().Add(lifetime)
	return token, nil
}

func (s *TokenSource) invalidate(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token == token {
		s.token = ""
		s.expiresAt = time.Time{}
	}
}

func (s *TokenSource) exchange(ctx context.Context) (string, time.Duration, error) {
	payload, err := json.Marshal(exchangeRequest{AccessKey: s.accessKey, SecretKey: s.secretKey})
	if err != nil {
		return "", 0, fmt.Errorf("token exchange: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.managerURL+tokenPath, bytes.NewReader(payload))
	if err != nil {
		return "", 0, fmt.Errorf("token exchange: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("token exchange: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", 0, statusError("token exchange", resp.StatusCode, readErrorSnippet(resp.Body))
	}
	body, err := readBoundedBody(resp.Body)
	if err != nil {
		return "", 0, fmt.Errorf("token exchange: %w", err)
	}
	var out exchangeResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return "", 0, fmt.Errorf("token exchange: decode response: %w", err)
	}
	out.AccessToken = strings.TrimSpace(out.AccessToken)
	if out.AccessToken == "" {
		return "", 0, fmt.Errorf("token exchange: response has no access_token")
	}
	if out.ExpiresIn <= 0 || out.ExpiresIn > maxExpiresInSeconds {
		return "", 0, fmt.Errorf("token exchange: response expires_in is out of range")
	}
	ttl := time.Duration(out.ExpiresIn) * time.Second
	lifetime := ttl - tokenExpirySkew
	if lifetime <= 0 {
		// Short-lived tokens (mostly tests) cannot afford the full skew;
		// cache for half their lifetime instead of expiring immediately.
		lifetime = ttl / 2
		if lifetime <= 0 {
			lifetime = ttl
		}
	}
	return out.AccessToken, lifetime, nil
}

// Client calls the manager snapshot API and the CMDB projection API with a
// machine token obtained from TokenSource.
type Client struct {
	cfg        Config
	managerURL string
	cmdbURL    string
	httpClient *http.Client
	tokens     *TokenSource
}

// NewClient builds a client from cfg. All requests honor the configured
// HTTPTimeout and the caller's context.
func NewClient(cfg Config) *Client {
	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = DefaultHTTPTimeout
	}
	httpClient := &http.Client{Timeout: timeout}
	managerURL := strings.TrimRight(strings.TrimSpace(cfg.ManagerURL), "/")
	cmdbURL := strings.TrimRight(strings.TrimSpace(cfg.CMDBURL), "/")
	return &Client{
		cfg:        cfg,
		managerURL: managerURL,
		cmdbURL:    cmdbURL,
		httpClient: httpClient,
		tokens:     newTokenSource(managerURL, cfg.AccessKey, cfg.SecretKey, httpClient, time.Now),
	}
}

// SnapshotDevices reads the full paginated device snapshot from the manager.
func (c *Client) SnapshotDevices(ctx context.Context) (Snapshot, error) {
	return c.fetchSnapshot(ctx, devicesSnapshotPath, "manager devices snapshot")
}

// SnapshotNetworkDevices reads the full paginated network-device snapshot.
func (c *Client) SnapshotNetworkDevices(ctx context.Context) (Snapshot, error) {
	return c.fetchSnapshot(ctx, networkDevicesSnapshotPath, "manager network devices snapshot")
}

// SnapshotK8sClusters reads the full paginated K8s cluster snapshot.
func (c *Client) SnapshotK8sClusters(ctx context.Context) (Snapshot, error) {
	return c.fetchSnapshot(ctx, clustersSnapshotPath, "manager k8s clusters snapshot")
}

// SnapshotK8sNodes reads the full paginated K8s node snapshot.
func (c *Client) SnapshotK8sNodes(ctx context.Context) (Snapshot, error) {
	return c.fetchSnapshot(ctx, nodesSnapshotPath, "manager k8s nodes snapshot")
}

type snapshotPageResponse struct {
	Entity     string         `json:"entity"`
	SnapshotAt time.Time      `json:"snapshot_at"`
	Items      []SnapshotItem `json:"items"`
	NextCursor string         `json:"next_cursor"`
	Total      int64          `json:"total"`
}

func (c *Client) fetchSnapshot(ctx context.Context, path, op string) (Snapshot, error) {
	var (
		snap   Snapshot
		cursor string
		first  = true
	)
	for pageIndex := 0; ; pageIndex++ {
		if err := ctx.Err(); err != nil {
			return Snapshot{}, fmt.Errorf("%s: %w", op, err)
		}
		if pageIndex >= maxSnapshotPages {
			return Snapshot{}, fmt.Errorf("%s: exceeded %d pages", op, maxSnapshotPages)
		}
		query := url.Values{}
		query.Set("limit", strconv.Itoa(snapshotPageLimit))
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		endpoint := c.managerURL + path + "?" + query.Encode()
		body, err := c.doAuthed(ctx, http.MethodGet, endpoint, nil, op)
		if err != nil {
			return Snapshot{}, err
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		// Keep numeric values (cpu_count, memory bytes) exact when they are
		// copied into projection values.
		dec.UseNumber()
		var page snapshotPageResponse
		if err := dec.Decode(&page); err != nil {
			return Snapshot{}, fmt.Errorf("%s: decode response: %w", op, err)
		}
		if first {
			if page.SnapshotAt.IsZero() {
				return Snapshot{}, fmt.Errorf("%s: response has no snapshot_at", op)
			}
			snap.Entity = page.Entity
			snap.SnapshotAt = page.SnapshotAt.UTC()
			snap.Total = page.Total
			first = false
		} else if page.Total != 0 {
			snap.Total = page.Total
		}
		snap.Items = append(snap.Items, page.Items...)

		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			return Snapshot{}, fmt.Errorf("%s: next_cursor repeated %q", op, page.NextCursor)
		}
		cursor = page.NextCursor
	}
	snap.TotalSeen = len(snap.Items)
	return snap, nil
}

// ApplyProjectionBatch submits one projection batch and decodes the per-item
// outcomes and aggregate counts.
func (c *Client) ApplyProjectionBatch(ctx context.Context, req BatchRequest) (*BatchResult, error) {
	if req.Items == nil {
		req.Items = []BatchItem{}
	}
	if !req.ObservedAt.IsZero() {
		req.ObservedAt = req.ObservedAt.UTC()
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("cmdb projection: encode batch: %w", err)
	}
	body, err := c.doAuthed(ctx, http.MethodPost, c.cmdbURL+projectionBatchesPath, payload, "cmdb projection")
	if err != nil {
		return nil, err
	}
	var result BatchResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("cmdb projection: decode response: %w", err)
	}
	return &result, nil
}

// doAuthed sends one authenticated request, refreshing the cached token and
// retrying once when the server answers 401.
func (c *Client) doAuthed(ctx context.Context, method, endpoint string, body []byte, op string) ([]byte, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	status, data, snippet, err := c.send(ctx, method, endpoint, body, token)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	if status == http.StatusUnauthorized {
		c.tokens.invalidate(token)
		token, err = c.tokens.Token(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		status, data, snippet, err = c.send(ctx, method, endpoint, body, token)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
	}
	if status < 200 || status >= 300 {
		return nil, statusError(op, status, snippet)
	}
	return data, nil
}

func (c *Client) send(ctx context.Context, method, endpoint string, body []byte, token string) (int, []byte, string, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		data, err := readBoundedBody(resp.Body)
		if err != nil {
			return resp.StatusCode, nil, "", err
		}
		return resp.StatusCode, data, "", nil
	}
	return resp.StatusCode, nil, readErrorSnippet(resp.Body), nil
}

func readBoundedBody(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxResponseBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if len(data) > maxResponseBodyBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes", maxResponseBodyBytes)
	}
	return data, nil
}

func readErrorSnippet(r io.Reader) string {
	data, _ := io.ReadAll(io.LimitReader(r, maxErrorBodyBytes+1))
	if len(data) > maxErrorBodyBytes {
		data = data[:maxErrorBodyBytes]
	}
	return strings.TrimSpace(string(data))
}

func statusError(op string, status int, snippet string) error {
	if snippet == "" {
		return fmt.Errorf("%s: unexpected status %d", op, status)
	}
	return fmt.Errorf("%s: unexpected status %d: %s", op, status, snippet)
}

// FetchConfig reads the admin-editable sync configuration from the manager.
func (c *Client) FetchConfig(ctx context.Context) (RemoteConfig, error) {
	body, err := c.doAuthed(ctx, http.MethodGet, c.managerURL+syncConfigPath, nil, "infra sync config")
	if err != nil {
		return RemoteConfig{}, err
	}
	var cfg RemoteConfig
	if err := json.Unmarshal(body, &cfg); err != nil {
		return RemoteConfig{}, fmt.Errorf("infra sync config: decode response: %w", err)
	}
	return cfg, nil
}

// ClaimSyncRequest asks the manager for the next pending manual request. It
// returns (nil, nil) when no request is pending.
func (c *Client) ClaimSyncRequest(ctx context.Context, connectorID string) (*SyncRequest, error) {
	payload, err := json.Marshal(struct {
		ConnectorID string `json:"connector_id"`
	}{ConnectorID: connectorID})
	if err != nil {
		return nil, fmt.Errorf("infra sync claim: encode request: %w", err)
	}
	body, err := c.doAuthed(ctx, http.MethodPost, c.managerURL+claimRequestPath, payload, "infra sync claim")
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil
	}
	var req SyncRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("infra sync claim: decode response: %w", err)
	}
	if req.ID == 0 || req.TargetType == "" || req.SourceID == "" {
		return nil, fmt.Errorf("infra sync claim: incomplete request")
	}
	return &req, nil
}

// CompleteSyncRequest reports a claimed request's terminal result.
func (c *Client) CompleteSyncRequest(ctx context.Context, id uint64, result RequestResult) error {
	payload, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("infra sync result: encode request: %w", err)
	}
	endpoint := fmt.Sprintf(c.managerURL+completeRequestFmt, id)
	if _, err := c.doAuthed(ctx, http.MethodPost, endpoint, payload, "infra sync result"); err != nil {
		return err
	}
	return nil
}
