package setting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/embedding"
)

type fakeDimensionGuard struct {
	dim int
	err error
}
type fakeRuntimeInvalidator struct{ calls atomic.Int32 }

type staticEmbedder struct{ dim int }

func (s staticEmbedder) Dim() int { return s.dim }
func (s staticEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = make([]float32, s.dim)
	}
	return out, nil
}

func (f *fakeDimensionGuard) EnsureEmbeddingDimension(_ context.Context, dim int) error {
	f.dim = dim
	return f.err
}
func (f *fakeRuntimeInvalidator) Invalidate() { f.calls.Add(1) }

func TestEmbeddingResolverEnvFallbackAndDBOverride(t *testing.T) {
	svc := New(newFakeRepo(), nil)
	resolver := NewEmbeddingResolver(svc, EmbeddingEnvDefaults{
		Provider: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		APIKey: "env-key", Model: "qwen3.7-text-embedding", Dim: 1024,
	})
	cfg, err := resolver.Resolve(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "openai" || cfg.BaseURL != "https://dashscope.aliyuncs.com/compatible-mode/v1" ||
		cfg.APIKey != "env-key" || cfg.Model != "qwen3.7-text-embedding" || cfg.Dim != 1024 {
		t.Fatalf("env resolved config=%+v", cfg)
	}

	for key, value := range map[string]string{
		model.KeyEmbeddingProvider:    "local",
		model.KeyEmbeddingModel:       "bge-small-zh-v1.5",
		model.KeyEmbeddingDim:         "512",
		model.KeyEmbeddingBaseURL:     "",
		model.KeyEmbeddingAPIKey:      "",
		model.KeyEmbeddingTLSInsecure: "true",
	} {
		if err := svc.Set(t.Context(), model.CategoryEmbedding, key, value, false); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	cfg, err = resolver.Resolve(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Provider != "local" || cfg.Model != "bge-small-zh-v1.5" || cfg.Dim != 512 ||
		cfg.BaseURL != "" || cfg.APIKey != "" {
		t.Fatalf("db resolved config=%+v", cfg)
	}
}

func TestEmbeddingResolverRequiresConfigurationForDefaultOpenAI(t *testing.T) {
	resolver := NewEmbeddingResolver(New(newFakeRepo(), nil), EmbeddingEnvDefaults{Provider: "openai"})
	if _, err := resolver.Resolve(t.Context()); !errors.Is(err, embedding.ErrNotConfigured) {
		t.Fatalf("err=%v, want ErrNotConfigured", err)
	}

	// Custom self-hosted endpoint without a key is a valid keyless setup.
	svc := New(newFakeRepo(), nil)
	resolver = NewEmbeddingResolver(svc, EmbeddingEnvDefaults{
		Provider: "openai", BaseURL: "http://tei:8080/v1", Model: "bge-m3", Dim: 1024,
	})
	cfg, err := resolver.Resolve(t.Context())
	if err != nil || cfg.BaseURL != "http://tei:8080/v1" || cfg.APIKey != "" {
		t.Fatalf("keyless config=%+v err=%v", cfg, err)
	}
}

func TestEmbeddingConfigurationProbeAndAtomicSave(t *testing.T) {
	var captured map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Fatalf("path=%q", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"index": 0, "embedding": []float32{0.1, 0.2, 0.3, 0.4}},
		}})
	}))
	defer srv.Close()

	svc := New(newFakeRepo(), nil)
	cfgSvc := NewEmbeddingConfigurationService(svc)
	guard := &fakeDimensionGuard{}
	invalidator := &fakeRuntimeInvalidator{}
	cfgSvc.SetEmbeddingRuntime(guard, invalidator)
	in := EmbeddingProbeInput{
		Provider: "openai", BaseURL: srv.URL, APIKey: "ds-key",
		Model: "qwen3.7-text-embedding", TLSInsecure: false,
	}
	result, err := cfgSvc.Probe(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Valid || result.Code != "ok" || result.Dim != 4 || result.Model != in.Model {
		t.Fatalf("probe result=%+v", result)
	}
	if auth != "Bearer ds-key" || captured["model"] != in.Model {
		t.Fatalf("auth=%q body=%v", auth, captured)
	}
	if rows, _ := svc.List(t.Context(), model.CategoryEmbedding); len(rows) != 0 {
		t.Fatal("probe persisted settings")
	}

	result, err = cfgSvc.Save(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Valid || !result.Saved || result.Dim != 4 {
		t.Fatalf("save result=%+v", result)
	}
	if guard.dim != 4 || invalidator.calls.Load() != 1 {
		t.Fatalf("guard dim=%d invalidations=%d", guard.dim, invalidator.calls.Load())
	}
	rows, err := svc.List(t.Context(), model.CategoryEmbedding)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SettingDTO{}
	for _, row := range rows {
		got[row.Key] = row
	}
	if got[model.KeyEmbeddingProvider].Value != "openai" || got[model.KeyEmbeddingModel].Value != in.Model ||
		got[model.KeyEmbeddingBaseURL].Value != srv.URL || got[model.KeyEmbeddingDim].Value != "4" ||
		!got[model.KeyEmbeddingAPIKey].Sensitive {
		t.Fatalf("saved rows=%+v", got)
	}
	if apiKey, found, err := svc.Get(t.Context(), model.CategoryEmbedding, model.KeyEmbeddingAPIKey); err != nil || !found || apiKey != "ds-key" {
		t.Fatalf("stored api key=%q found=%v err=%v", apiKey, found, err)
	}
}

func TestEmbeddingConfigurationSaveRejectsGuardFailureWithoutPartialWrite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"index": 0, "embedding": []float32{1, 2, 3}},
		}})
	}))
	defer srv.Close()
	svc := New(newFakeRepo(), nil)
	cfgSvc := NewEmbeddingConfigurationService(svc)
	guard := &fakeDimensionGuard{err: fmt.Errorf("collection has 2 points with dim 1024")}
	invalidator := &fakeRuntimeInvalidator{}
	cfgSvc.SetEmbeddingRuntime(guard, invalidator)

	result, err := cfgSvc.Save(t.Context(), EmbeddingProbeInput{
		Provider: "openai", BaseURL: srv.URL, APIKey: "k", Model: "m",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Valid || result.Saved || result.Code != EmbeddingProbeCodeVectorStoreIncompatible ||
		!strings.Contains(result.Detail, "dim 1024") {
		t.Fatalf("result=%+v", result)
	}
	if rows, _ := svc.List(t.Context(), model.CategoryEmbedding); len(rows) != 0 {
		t.Fatal("failed save wrote rows")
	}
	if invalidator.calls.Load() != 0 {
		t.Fatal("failed save invalidated runtime")
	}
}

func TestEmbeddingConfigurationValidationAndLocalProvider(t *testing.T) {
	svc := New(newFakeRepo(), nil)
	cfgSvc := NewEmbeddingConfigurationService(svc)
	// Seam: avoid loading the ONNX runtime in a unit test.
	cfgSvc.newEmbedder = func(cfg embedding.Config) (embedding.Embedder, error) {
		if cfg.Provider != "local" {
			t.Fatalf("provider=%q", cfg.Provider)
		}
		return staticEmbedder{dim: 512}, nil
	}
	cfgSvc.SetEmbeddingRuntime(nil, nil)

	for _, tc := range []struct {
		name string
		in   EmbeddingProbeInput
		code string
	}{
		{"unsupported provider", EmbeddingProbeInput{Provider: "bogus", Model: "m"}, EmbeddingProbeCodeUnsupportedProvider},
		{"missing model", EmbeddingProbeInput{Provider: "openai", APIKey: "k"}, EmbeddingProbeCodeMissingModel},
		{"missing key default openai", EmbeddingProbeInput{Provider: "openai", Model: "m"}, EmbeddingProbeCodeMissingAPIKey},
		{"invalid base url", EmbeddingProbeInput{Provider: "openai", BaseURL: "ftp://bad", Model: "m"}, EmbeddingProbeCodeInvalidBaseURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := cfgSvc.Probe(t.Context(), tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if res.Valid || res.Code != tc.code {
				t.Fatalf("result=%+v want code %s", res, tc.code)
			}
		})
	}

	res, err := cfgSvc.Save(t.Context(), EmbeddingProbeInput{Provider: "local", Model: "bge-small-zh-v1.5"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || !res.Saved || res.Dim != 512 || res.Provider != "local" {
		t.Fatalf("local save=%+v", res)
	}
	rows, _ := svc.List(t.Context(), model.CategoryEmbedding)
	values := map[string]string{}
	for _, row := range rows {
		values[row.Key] = row.Value
	}
	if values[model.KeyEmbeddingProvider] != "local" || values[model.KeyEmbeddingDim] != "512" ||
		values[model.KeyEmbeddingBaseURL] != "" || values[model.KeyEmbeddingAPIKey] != "" {
		t.Fatalf("saved local=%v", values)
	}
}
