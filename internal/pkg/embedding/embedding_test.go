package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func newEmbeddingServer(t *testing.T, status int, dim int) (*httptest.Server, *[]map[string]any, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]any
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/embeddings" {
			t.Errorf("path=%q, want /v1/embeddings", r.URL.Path)
		}
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if status != http.StatusOK {
			http.Error(w, `{"error":{"message":"invalid api key"}}`, status)
			return
		}
		inputs, _ := body["input"].([]any)
		data := make([]map[string]any, 0, len(inputs))
		for i := range inputs {
			vec := make([]float32, dim)
			for j := range vec {
				vec[j] = float32(i + j + 1)
			}
			data = append(data, map[string]any{"index": i, "embedding": vec})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	return srv, &bodies, &auth
}

func TestOpenAIEmbedderAllowsKeylessSelfHostedAndDetectsDimension(t *testing.T) {
	srv, bodies, auth := newEmbeddingServer(t, http.StatusOK, 4)
	embedder, err := New(Config{Provider: "openai", BaseURL: srv.URL, Model: "qwen3.7-text-embedding"})
	if err != nil {
		t.Fatalf("new keyless embedder: %v", err)
	}
	if embedder.Dim() != 0 {
		t.Fatalf("Dim() = %d, want 0 when unknown before probe", embedder.Dim())
	}
	vecs, err := embedder.Embed(context.Background(), []string{"hello"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(vecs) != 1 || len(vecs[0]) != 4 {
		t.Fatalf("vectors=%v", vecs)
	}
	if len(*bodies) != 1 || (*bodies)[0]["model"] != "qwen3.7-text-embedding" {
		t.Fatalf("request body=%v", *bodies)
	}
	if (*auth)[0] != "" {
		t.Fatalf("keyless request sent Authorization=%q", (*auth)[0])
	}

	// A configured expectation still rejects a mismatched upstream vector.
	mismatch, err := New(Config{Provider: "openai", BaseURL: srv.URL, Model: "m", Dim: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mismatch.Embed(context.Background(), []string{"hello"}); err == nil {
		t.Fatal("accepted mismatched vector dimension")
	}
}

func TestOpenAIEmbedderSendsBearerAndSupportsTLSInsecure(t *testing.T) {
	srv, _, auth := newEmbeddingServer(t, http.StatusOK, 2)
	embedder, err := New(Config{Provider: "openai", BaseURL: srv.URL, APIKey: "secret", Model: "m", Dim: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := embedder.Embed(context.Background(), []string{"hello"}); err != nil {
		t.Fatal(err)
	}
	if (*auth)[0] != "Bearer secret" {
		t.Fatalf("Authorization=%q", (*auth)[0])
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"index": 0, "embedding": []float32{1, 2}}},
		})
	}))
	defer tlsSrv.Close()
	if _, err := New(Config{Provider: "openai", BaseURL: tlsSrv.URL, APIKey: "k", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	strict, _ := New(Config{Provider: "openai", BaseURL: tlsSrv.URL, APIKey: "k", Model: "m"})
	if _, err := strict.Embed(context.Background(), []string{"x"}); err == nil {
		t.Fatal("TLS verification unexpectedly skipped without opt-in")
	}
	insecure, err := New(Config{Provider: "openai", BaseURL: tlsSrv.URL, APIKey: "k", Model: "m", TLSInsecure: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := insecure.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatalf("insecure TLS embed: %v", err)
	}
}

type dynamicResolver struct {
	mu  sync.Mutex
	cfg Config
	err error
}

func (r *dynamicResolver) Resolve(context.Context) (Config, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg, r.err
}
func (r *dynamicResolver) set(cfg Config, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg, r.err = cfg, err
}

func TestDynamicEmbedderResolvesReloadsAndInvalidates(t *testing.T) {
	srv2, _, _ := newEmbeddingServer(t, http.StatusOK, 2)
	srv3, _, _ := newEmbeddingServer(t, http.StatusOK, 3)
	resolver := &dynamicResolver{cfg: Config{Provider: "openai", BaseURL: srv2.URL, Model: "two"}}
	d := NewDynamic(resolver, 7, nil)
	if d.Dim() != 7 {
		t.Fatalf("fallback Dim() = %d, want 7", d.Dim())
	}
	vecs, err := d.Embed(context.Background(), []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vecs[0]) != 2 || d.Dim() != 2 {
		t.Fatalf("initial dim=%d vec=%d", d.Dim(), len(vecs[0]))
	}

	resolver.set(Config{Provider: "openai", BaseURL: srv3.URL, Model: "three"}, nil)
	vecs, err = d.Embed(context.Background(), []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(vecs[0]) != 3 || d.Dim() != 3 {
		t.Fatalf("reloaded dim=%d vec=%d", d.Dim(), len(vecs[0]))
	}

	d.Invalidate()
	resolver.set(Config{}, ErrNotConfigured)
	if _, err := d.Current(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Current err=%v, want ErrNotConfigured", err)
	}
	if _, err := d.Embed(context.Background(), []string{"x"}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("Embed err=%v, want ErrNotConfigured", err)
	}

	// Same-looking config is rebuilt after Invalidate; this also ensures the
	// resolver's error does not poison later recovery.
	resolver.set(Config{Provider: "openai", BaseURL: srv2.URL, Model: "two"}, nil)
	if _, err := d.Embed(context.Background(), []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if d.Dim() != 2 {
		t.Fatalf("recovered Dim() = %d, want 2", d.Dim())
	}
	_ = fmt.Sprint()
}
