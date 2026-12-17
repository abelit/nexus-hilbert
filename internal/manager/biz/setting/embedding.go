package setting

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/embedding"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// EmbeddingEnvDefaults are the environment-seeded fallbacks used when the
// corresponding system_settings.embedding.* row is absent. Existing
// deployments keep working without saving settings first.
type EmbeddingEnvDefaults struct {
	Provider    string
	BaseURL     string
	APIKey      string
	Model       string
	Dim         int
	TLSInsecure bool
}

// EmbeddingResolver turns system_settings.embedding.* rows (falling back to
// env defaults) into an embedding.Config. It implements embedding.ConfigResolver
// so the knowledge service's dynamic embedder can reload without a restart.
type EmbeddingResolver struct {
	svc *Service
	env EmbeddingEnvDefaults
	log *slog.Logger
}

func NewEmbeddingResolver(svc *Service, defaults EmbeddingEnvDefaults) *EmbeddingResolver {
	return &EmbeddingResolver{
		svc: svc,
		env: defaults,
		log: slog.Default().With(slog.String("comp", "embedding")),
	}
}

func (r *EmbeddingResolver) get(ctx context.Context, key, fallback string) string {
	if r == nil || r.svc == nil {
		return strings.TrimSpace(fallback)
	}
	value, found, err := r.svc.Get(ctx, model.CategoryEmbedding, key)
	if err != nil || !found {
		return strings.TrimSpace(fallback)
	}
	return strings.TrimSpace(value)
}

// Resolve implements embedding.ConfigResolver.
func (r *EmbeddingResolver) Resolve(ctx context.Context) (embedding.Config, error) {
	if r == nil {
		return embedding.Config{}, embedding.ErrNotConfigured
	}
	provider := canonicalEmbeddingProvider(r.get(ctx, model.KeyEmbeddingProvider, r.env.Provider))
	if provider == "" {
		provider = model.EmbeddingProviderOpenAI
	}
	if provider != model.EmbeddingProviderOpenAI && provider != model.EmbeddingProviderLocal {
		return embedding.Config{}, fmt.Errorf("embedding: unsupported provider %q", provider)
	}
	modelName := r.get(ctx, model.KeyEmbeddingModel, r.env.Model)
	if modelName == "" {
		if provider == model.EmbeddingProviderLocal {
			modelName = "bge-small-zh-v1.5"
		} else {
			modelName = "text-embedding-3-small"
		}
	}
	cfg := embedding.Config{
		Provider: provider,
		Model:    modelName,
		Log:      r.log,
	}
	if provider == model.EmbeddingProviderOpenAI {
		cfg.BaseURL = r.get(ctx, model.KeyEmbeddingBaseURL, r.env.BaseURL)
		cfg.APIKey = r.get(ctx, model.KeyEmbeddingAPIKey, r.env.APIKey)
		if cfg.BaseURL != "" {
			if err := validateLLMBaseURL(cfg.BaseURL); err != nil {
				return embedding.Config{}, fmt.Errorf("embedding: invalid base url: %w", err)
			}
		}
		if cfg.APIKey == "" && requiresEmbeddingAPIKey(cfg.BaseURL) {
			return embedding.Config{}, fmt.Errorf("%w: embedding API key or custom base URL is required", embedding.ErrNotConfigured)
		}
		dimRaw := r.get(ctx, model.KeyEmbeddingDim, intString(r.env.Dim))
		switch n, err := strconv.Atoi(dimRaw); {
		case err == nil && n > 0:
			cfg.Dim = n
		case r.env.Dim > 0:
			cfg.Dim = r.env.Dim
		default:
			cfg.Dim = 1536
		}
		cfg.TLSInsecure = parseBool(r.get(ctx, model.KeyEmbeddingTLSInsecure, strconv.FormatBool(r.env.TLSInsecure)))
		return cfg, nil
	}
	// local provider: model + optional explicit dim; base URL / key ignored.
	if dimRaw := r.get(ctx, model.KeyEmbeddingDim, intString(r.env.Dim)); dimRaw != "" {
		if n, err := strconv.Atoi(dimRaw); err == nil && n > 0 {
			cfg.Dim = n
		}
	}
	return cfg, nil
}

func canonicalEmbeddingProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", model.EmbeddingProviderOpenAI:
		return model.EmbeddingProviderOpenAI
	case model.EmbeddingProviderLocal, "fastembed", "onnx":
		return model.EmbeddingProviderLocal
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func requiresEmbeddingAPIKey(baseURL string) bool {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		return true
	}
	lower := strings.ToLower(base)
	return lower == "https://api.openai.com" || strings.HasPrefix(lower, "https://api.openai.com/")
}

func parseBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on":
		return true
	default:
		return false
	}
}

func intString(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func validateEmbeddingSetting(key, value string) error {
	switch key {
	case model.KeyEmbeddingProvider:
		if value == "" {
			return nil
		}
		switch canonicalEmbeddingProvider(value) {
		case model.EmbeddingProviderOpenAI, model.EmbeddingProviderLocal:
			return nil
		default:
			return fmt.Errorf("%w: unsupported embedding provider", errs.ErrInvalid)
		}
	case model.KeyEmbeddingBaseURL:
		if value != "" {
			if err := validateLLMBaseURL(value); err != nil {
				return fmt.Errorf("%w: embedding base url: %v", errs.ErrInvalid, err)
			}
		}
	case model.KeyEmbeddingDim:
		if value == "" {
			return nil
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 16384 {
			return fmt.Errorf("%w: embedding dim must be 1..16384", errs.ErrInvalid)
		}
	case model.KeyEmbeddingTLSInsecure:
		if value != "" && value != "true" && value != "false" {
			return fmt.Errorf("%w: embedding tls_insecure must be true or false", errs.ErrInvalid)
		}
	case model.KeyEmbeddingModel:
		if len(value) > 256 {
			return fmt.Errorf("%w: embedding model name too long", errs.ErrInvalid)
		}
	}
	return nil
}
