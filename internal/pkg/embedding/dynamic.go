package embedding

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
)

// ConfigResolver resolves the current embedding configuration. Resolvers may
// be backed by system_settings + environment defaults and are expected to be
// cheap/cached; Returning ErrNotConfigured means writes should remain gated.
type ConfigResolver interface {
	Resolve(ctx context.Context) (Config, error)
}

// Dynamic is an Embedder whose backing implementation can be reloaded when
// credentials, endpoint, or model settings change. It keeps the last built
// embedder for hot paths and rebuilds when the resolved config fingerprint
// differs or Invalidate is called.
type Dynamic struct {
	resolver    ConfigResolver
	fallbackDim int
	log         *slog.Logger

	mu          sync.Mutex
	inner       Embedder
	fingerprint string
	dim         int
}

// NewDynamic builds a reloadable embedder. fallbackDim sizes the vector
// collection before any provider has been configured or built.
func NewDynamic(resolver ConfigResolver, fallbackDim int, log *slog.Logger) *Dynamic {
	return &Dynamic{resolver: resolver, fallbackDim: fallbackDim, log: log}
}

// Current resolves config and returns a ready embedder, rebuilding if the
// configuration changed since the last call.
func (d *Dynamic) Current(ctx context.Context) (Embedder, error) {
	if d == nil || d.resolver == nil {
		return nil, ErrNotConfigured
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := d.resolver.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.Log == nil {
		cfg.Log = d.log
	}
	fingerprint := configFingerprint(cfg)
	if d.inner != nil && d.fingerprint == fingerprint {
		return d.inner, nil
	}
	inner, err := New(cfg)
	if err != nil {
		return nil, err
	}
	d.inner = inner
	d.fingerprint = fingerprint
	d.dim = inner.Dim()
	return inner, nil
}

// Invalidate drops the cached embedder so the next call re-reads settings.
func (d *Dynamic) Invalidate() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.inner = nil
	d.fingerprint = ""
	d.mu.Unlock()
}

// Dim returns the most recently resolved provider dimension, or the fallback
// configured at construction before any provider has been built.
func (d *Dynamic) Dim() int {
	if d == nil {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dim > 0 {
		return d.dim
	}
	return d.fallbackDim
}

// Embed implements Embedder using the currently resolved provider.
func (d *Dynamic) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	inner, err := d.Current(ctx)
	if err != nil {
		return nil, err
	}
	vecs, err := inner.Embed(ctx, texts)
	if err == nil {
		if dim := inner.Dim(); dim > 0 {
			d.mu.Lock()
			if d.inner == inner {
				d.dim = dim
			}
			d.mu.Unlock()
		}
	}
	return vecs, err
}

func configFingerprint(cfg Config) string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%t",
		cfg.Provider, cfg.Model, cfg.BaseURL, cfg.APIKey, cfg.Dim, cfg.TLSInsecure)
}
