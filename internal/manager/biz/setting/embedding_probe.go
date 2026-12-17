package setting

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/embedding"
)

const (
	EmbeddingProbeCodeOK                      = LLMProbeCodeOK
	EmbeddingProbeCodeUnsupportedProvider     = LLMProbeCodeUnsupportedProvider
	EmbeddingProbeCodeMissingAPIKey           = LLMProbeCodeMissingAPIKey
	EmbeddingProbeCodeMissingModel            = LLMProbeCodeMissingModel
	EmbeddingProbeCodeMissingBaseURL          = LLMProbeCodeMissingBaseURL
	EmbeddingProbeCodeInvalidBaseURL          = LLMProbeCodeInvalidBaseURL
	EmbeddingProbeCodeAuthentication          = LLMProbeCodeAuthentication
	EmbeddingProbeCodePermission              = LLMProbeCodePermission
	EmbeddingProbeCodeModelNotFound           = LLMProbeCodeModelNotFound
	EmbeddingProbeCodeQuotaExceeded           = LLMProbeCodeQuotaExceeded
	EmbeddingProbeCodeRateLimited             = LLMProbeCodeRateLimited
	EmbeddingProbeCodeTimeout                 = LLMProbeCodeTimeout
	EmbeddingProbeCodeCanceled                = LLMProbeCodeCanceled
	EmbeddingProbeCodeDNS                     = LLMProbeCodeDNS
	EmbeddingProbeCodeConnection              = LLMProbeCodeConnection
	EmbeddingProbeCodeTLS                     = LLMProbeCodeTLS
	EmbeddingProbeCodeEndpointNotFound        = LLMProbeCodeEndpointNotFound
	EmbeddingProbeCodeProviderUnavailable     = LLMProbeCodeProviderUnavailable
	EmbeddingProbeCodeInvalidRequest          = LLMProbeCodeInvalidRequest
	EmbeddingProbeCodeInvalidResponse         = LLMProbeCodeInvalidResponse
	EmbeddingProbeCodeUpstream                = LLMProbeCodeUpstream
	EmbeddingProbeCodeDimensionMismatch       = "dimension-mismatch"
	EmbeddingProbeCodeVectorStoreIncompatible = "vector-store-incompatible"
)

const (
	defaultEmbeddingProbeTimeout = 20 * time.Second
	maxEmbeddingModelBytes       = 256
	maxEmbeddingAPIKeyBytes      = 16 << 10
	maxEmbeddingDetailRunes      = 240
)

// EmbeddingProbeInput is an unsaved embedding-model draft supplied by an
// administrator. Dim is optional; when omitted the probe detects the actual
// vector dimension returned by the provider.
type EmbeddingProbeInput struct {
	Provider    string `json:"provider"`
	BaseURL     string `json:"base_url"`
	APIKey      string `json:"api_key"`
	Model       string `json:"model"`
	Dim         int    `json:"dim,omitempty"`
	TLSInsecure bool   `json:"tls_insecure"`
}

// EmbeddingProbeResult reports validation outcome without echoing secrets.
type EmbeddingProbeResult struct {
	Valid     bool   `json:"valid"`
	Code      string `json:"code"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Detail    string `json:"detail,omitempty"`
	Dim       int    `json:"dim"`
	LatencyMS int64  `json:"latency_ms"`
	Saved     bool   `json:"saved"`
}

// EmbeddingDimensionGuard makes the vector collection compatible with a new
// dimension before settings are persisted. *knowledge.Usecase implements it.
type EmbeddingDimensionGuard interface {
	EnsureEmbeddingDimension(ctx context.Context, dim int) error
}

// EmbeddingRuntimeInvalidator drops the cached runtime embedder so the next
// knowledge call reloads settings.
type EmbeddingRuntimeInvalidator interface {
	Invalidate()
}

// EmbeddingConfigurationService validates drafts against the provider and
// atomically persists the exact tuple that passed validation.
type EmbeddingConfigurationService struct {
	settings    *Service
	timeout     time.Duration
	newEmbedder func(embedding.Config) (embedding.Embedder, error)
	guard       EmbeddingDimensionGuard
	invalidator EmbeddingRuntimeInvalidator
}

func NewEmbeddingConfigurationService(settings *Service) *EmbeddingConfigurationService {
	return &EmbeddingConfigurationService{
		settings:    settings,
		timeout:     defaultEmbeddingProbeTimeout,
		newEmbedder: embedding.New,
	}
}

func (s *EmbeddingConfigurationService) SetEmbeddingRuntime(guard EmbeddingDimensionGuard, invalidator EmbeddingRuntimeInvalidator) {
	if s == nil {
		return
	}
	s.guard = guard
	s.invalidator = invalidator
}

func (s *EmbeddingConfigurationService) Probe(ctx context.Context, in EmbeddingProbeInput) (EmbeddingProbeResult, error) {
	if s == nil || s.newEmbedder == nil {
		return EmbeddingProbeResult{}, fmt.Errorf("embedding configuration probe not wired")
	}
	_, result, err := s.probe(ctx, in)
	return result, err
}

func (s *EmbeddingConfigurationService) Save(ctx context.Context, in EmbeddingProbeInput) (EmbeddingProbeResult, error) {
	if s == nil || s.newEmbedder == nil || s.settings == nil {
		return EmbeddingProbeResult{}, fmt.Errorf("embedding configuration service not wired")
	}
	cfg, result, err := s.probe(ctx, in)
	if err != nil || !result.Valid {
		return result, err
	}
	if s.guard != nil {
		if err := s.guard.EnsureEmbeddingDimension(ctx, result.Dim); err != nil {
			result.Valid = false
			result.Code = EmbeddingProbeCodeVectorStoreIncompatible
			result.Detail = sanitizeEmbeddingDetail(err.Error(), cfg.APIKey)
			return result, nil
		}
	}
	rows := []model.Setting{
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingProvider, Value: cfg.Provider},
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingBaseURL, Value: cfg.BaseURL},
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingAPIKey, Value: cfg.APIKey, Sensitive: true},
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingModel, Value: cfg.Model},
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingDim, Value: strconv.Itoa(result.Dim)},
		{Category: model.CategoryEmbedding, Key: model.KeyEmbeddingTLSInsecure, Value: strconv.FormatBool(cfg.TLSInsecure)},
	}
	if err := s.settings.SetBatch(ctx, rows); err != nil {
		return result, fmt.Errorf("save embedding configuration: %w", err)
	}
	if s.invalidator != nil {
		s.invalidator.Invalidate()
	}
	result.Saved = true
	return result, nil
}

func (s *EmbeddingConfigurationService) probe(ctx context.Context, in EmbeddingProbeInput) (embedding.Config, EmbeddingProbeResult, error) {
	cfg, result, ok := validateEmbeddingProbeInput(in)
	if !ok {
		return cfg, result, nil
	}
	started := time.Now()
	emb, err := s.newEmbedder(cfg)
	if err != nil {
		result.Code, result.Detail = classifyEmbeddingProbeError(err, cfg.APIKey)
		result.LatencyMS = time.Since(started).Milliseconds()
		return cfg, result, nil
	}
	pctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	vecs, err := emb.Embed(pctx, []string{"nexus-hilbert embedding probe"})
	result.LatencyMS = time.Since(started).Milliseconds()
	if err != nil {
		result.Code, result.Detail = classifyEmbeddingProbeError(err, cfg.APIKey)
		return cfg, result, nil
	}
	if len(vecs) != 1 || len(vecs[0]) == 0 {
		result.Code = EmbeddingProbeCodeInvalidResponse
		result.Detail = "provider returned no embedding vector"
		return cfg, result, nil
	}
	actualDim := len(vecs[0])
	if cfg.Dim > 0 && actualDim != cfg.Dim {
		result.Code = EmbeddingProbeCodeDimensionMismatch
		result.Detail = fmt.Sprintf("provider returned %d dimensions, expected %d", actualDim, cfg.Dim)
		result.Dim = actualDim
		return cfg, result, nil
	}
	cfg.Dim = actualDim
	result.Valid = true
	result.Code = EmbeddingProbeCodeOK
	result.Dim = actualDim
	return cfg, result, nil
}

func validateEmbeddingProbeInput(in EmbeddingProbeInput) (embedding.Config, EmbeddingProbeResult, bool) {
	provider := canonicalEmbeddingProvider(in.Provider)
	modelName := strings.TrimSpace(in.Model)
	result := EmbeddingProbeResult{Code: EmbeddingProbeCodeOK, Provider: provider, Model: modelName}
	cfg := embedding.Config{Provider: provider, Model: modelName, Dim: in.Dim}
	if provider != model.EmbeddingProviderOpenAI && provider != model.EmbeddingProviderLocal {
		result.Code = EmbeddingProbeCodeUnsupportedProvider
		return cfg, result, false
	}
	if modelName == "" {
		result.Code = EmbeddingProbeCodeMissingModel
		return cfg, result, false
	}
	if len(modelName) > maxEmbeddingModelBytes {
		result.Code = EmbeddingProbeCodeInvalidRequest
		result.Detail = "model name is too long"
		return cfg, result, false
	}
	if in.Dim < 0 || in.Dim > 16384 {
		result.Code = EmbeddingProbeCodeInvalidRequest
		result.Detail = "dim must be between 1 and 16384"
		return cfg, result, false
	}
	if provider == model.EmbeddingProviderLocal {
		if in.TLSInsecure {
			result.Code = EmbeddingProbeCodeInvalidRequest
			result.Detail = "TLS override is only allowed for API providers"
			return cfg, result, false
		}
		return cfg, result, true
	}
	baseURL := strings.TrimSpace(in.BaseURL)
	if len(baseURL) > 2048 {
		result.Code = EmbeddingProbeCodeInvalidBaseURL
		result.Detail = "base URL is too long"
		return cfg, result, false
	}
	if baseURL != "" {
		if err := validateLLMBaseURL(baseURL); err != nil {
			result.Code = EmbeddingProbeCodeInvalidBaseURL
			result.Detail = err.Error()
			return cfg, result, false
		}
	}
	apiKey := strings.TrimSpace(in.APIKey)
	if len(apiKey) > maxEmbeddingAPIKeyBytes {
		result.Code = EmbeddingProbeCodeInvalidRequest
		result.Detail = "api key is too long"
		return cfg, result, false
	}
	if apiKey == "" && requiresEmbeddingAPIKey(baseURL) {
		result.Code = EmbeddingProbeCodeMissingAPIKey
		return cfg, result, false
	}
	cfg.BaseURL = baseURL
	cfg.APIKey = apiKey
	cfg.TLSInsecure = in.TLSInsecure
	return cfg, result, true
}

func classifyEmbeddingProbeError(err error, apiKey string) (string, string) {
	if errors.Is(err, context.DeadlineExceeded) {
		return EmbeddingProbeCodeTimeout, "provider did not respond before the probe deadline"
	}
	if errors.Is(err, context.Canceled) {
		return EmbeddingProbeCodeCanceled, "probe request was canceled"
	}
	var httpErr *embedding.HTTPError
	if errors.As(err, &httpErr) {
		detail := sanitizeEmbeddingDetail(httpErr.Body, apiKey)
		switch httpErr.StatusCode {
		case 400:
			return EmbeddingProbeCodeInvalidRequest, detail
		case 401:
			return EmbeddingProbeCodeAuthentication, detail
		case 403:
			return EmbeddingProbeCodePermission, detail
		case 402:
			return EmbeddingProbeCodeQuotaExceeded, detail
		case 404:
			if strings.Contains(strings.ToLower(httpErr.Body), "model") {
				return EmbeddingProbeCodeModelNotFound, detail
			}
			return EmbeddingProbeCodeEndpointNotFound, detail
		case 408, 504:
			return EmbeddingProbeCodeTimeout, detail
		case 429:
			return EmbeddingProbeCodeRateLimited, detail
		default:
			if httpErr.StatusCode >= 500 {
				return EmbeddingProbeCodeProviderUnavailable, detail
			}
			return EmbeddingProbeCodeUpstream, detail
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return EmbeddingProbeCodeDNS, sanitizeEmbeddingDetail(dnsErr.Error(), apiKey)
	}
	var certErr x509.UnknownAuthorityError
	if errors.As(err, &certErr) {
		return EmbeddingProbeCodeTLS, "TLS certificate validation failed"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return EmbeddingProbeCodeTimeout, "provider did not respond before the probe deadline"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return EmbeddingProbeCodeConnection, sanitizeEmbeddingDetail(opErr.Error(), apiKey)
	}
	return EmbeddingProbeCodeUpstream, sanitizeEmbeddingDetail(err.Error(), apiKey)
}

func sanitizeEmbeddingDetail(detail, apiKey string) string {
	if apiKey != "" {
		detail = strings.ReplaceAll(detail, apiKey, "***")
	}
	detail = strings.TrimSpace(detail)
	if utf8.RuneCountInString(detail) > maxEmbeddingDetailRunes {
		runes := []rune(detail)
		detail = string(runes[:maxEmbeddingDetailRunes]) + "…"
	}
	return detail
}
