package alertbinding_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/alertbinding"
)

func TestYidaFormsClientFetchesFields(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","code":200,"message":"ok","data":{"form_uuid":"FORM-X","fields":[{"field":"textField_a","label":"标题","type":"text"}]}}`))
	}))
	defer srv.Close()

	client := biz.NewYidaFormsClient(srv.URL, "sk-secret", srv.Client())
	raw, err := client.FormFields(context.Background(), "FORM-X")
	if err != nil {
		t.Fatalf("FormFields: %v", err)
	}
	if gotPath != "/api/v1/webhook/dingtalk/yida/forms/FORM-X/fields" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-secret" {
		t.Fatalf("auth header not forwarded")
	}
	if string(raw) == "" {
		t.Fatal("empty data")
	}
}

func TestYidaFormsClientErrorsOnUpstreamFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	client := biz.NewYidaFormsClient(srv.URL, "sk-secret", srv.Client())
	if _, err := client.FormFields(context.Background(), "FORM-X"); !errors.Is(err, biz.ErrYidaFormsUpstream) {
		t.Fatalf("err = %v, want ErrYidaFormsUpstream", err)
	}
}

func TestYidaFormsClientNotConfigured(t *testing.T) {
	client := biz.NewYidaFormsClient("", "", nil)
	if _, err := client.FormFields(context.Background(), "FORM-X"); !errors.Is(err, biz.ErrYidaFormsNotConfigured) {
		t.Fatalf("err = %v, want ErrYidaFormsNotConfigured", err)
	}
}

func TestYidaFormsClientRejectsMissingFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200,"data":{"form_uuid":"FORM-X"}}`))
	}))
	defer srv.Close()
	client := biz.NewYidaFormsClient(srv.URL, "sk-secret", srv.Client())
	if _, err := client.FormFields(context.Background(), "FORM-X"); !errors.Is(err, biz.ErrYidaFormsUpstream) {
		t.Fatalf("err = %v, want ErrYidaFormsUpstream", err)
	}
}
