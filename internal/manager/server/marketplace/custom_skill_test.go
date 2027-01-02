package marketplace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	bizmp "github.com/abelit/nexus-hilbert/internal/manager/biz/marketplace"
)

func TestCustomSkillRoutes_AdminOnly(t *testing.T) {
	called := false
	svc := stubSvc{
		getCustom: func(context.Context, bizmp.Caller, string) (*bizmp.CustomSkillView, error) {
			called = true
			return &bizmp.CustomSkillView{Name: "x"}, nil
		},
		newCustom: func(context.Context, bizmp.Caller, bizmp.CustomSkillInput) (*bizmp.CustomSkillView, error) {
			called = true
			return &bizmp.CustomSkillView{Name: "x"}, nil
		},
		updCustom: func(context.Context, bizmp.Caller, string, bizmp.CustomSkillInput) (*bizmp.CustomSkillView, error) {
			called = true
			return &bizmp.CustomSkillView{Name: "x"}, nil
		},
		delCustom: func(context.Context, bizmp.Caller, string) error {
			called = true
			return nil
		},
	}
	router := newRouter(NewHandler(svc))
	methods := []struct{ method, path, body string }{
		{http.MethodGet, "/v1/skills/custom/x", ""},
		{http.MethodPost, "/v1/skills/custom", `{"name":"x","description":"d","body":"b"}`},
		{http.MethodPut, "/v1/skills/custom/x", `{"description":"d","body":"b"}`},
		{http.MethodDelete, "/v1/skills/custom/x", ""},
	}
	for _, m := range methods {
		req := httptest.NewRequest(m.method, m.path, strings.NewReader(m.body))
		req = req.WithContext(userCtx())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s user status = %d body=%s", m.method, m.path, rec.Code, rec.Body.String())
		}
		req2 := httptest.NewRequest(m.method, m.path, strings.NewReader(m.body))
		rec2 := httptest.NewRecorder()
		router.ServeHTTP(rec2, req2)
		if rec2.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s anon status = %d body=%s", m.method, m.path, rec2.Code, rec2.Body.String())
		}
	}
	if called {
		t.Fatal("stub service called for non-admin request")
	}
}

func TestCustomSkillRoutes_CRUD(t *testing.T) {
	var gotCreate bizmp.CustomSkillInput
	var gotCreateCaller bizmp.Caller
	var gotUpdateName string
	var gotUpdate bizmp.CustomSkillInput
	var gotDeleteName string
	var gotGetName string

	svc := stubSvc{
		newCustom: func(_ context.Context, c bizmp.Caller, in bizmp.CustomSkillInput) (*bizmp.CustomSkillView, error) {
			gotCreate, gotCreateCaller = in, c
			return &bizmp.CustomSkillView{Name: in.Name, Description: in.Description, Content: "---\nname: my_skill\n---", Source: bizmp.SourceManual}, nil
		},
		updCustom: func(_ context.Context, _ bizmp.Caller, name string, in bizmp.CustomSkillInput) (*bizmp.CustomSkillView, error) {
			gotUpdateName, gotUpdate = name, in
			return &bizmp.CustomSkillView{Name: name, Description: in.Description, Source: bizmp.SourceManual}, nil
		},
		delCustom: func(_ context.Context, _ bizmp.Caller, name string) error {
			gotDeleteName = name
			return nil
		},
		getCustom: func(_ context.Context, _ bizmp.Caller, name string) (*bizmp.CustomSkillView, error) {
			gotGetName = name
			return &bizmp.CustomSkillView{Name: name, Content: "raw", Source: bizmp.SourceManual}, nil
		},
	}
	router := newRouter(NewHandler(svc))

	createBody := `{"name":"my_skill","description":"desc","when_to_use":"when","activation":{"mode":"keyword","keywords":["a","b"]},"body":"# Body\n"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/skills/custom", strings.NewReader(createBody))
	req = req.WithContext(adminCtx())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	if gotCreate.Name != "my_skill" || gotCreate.Description != "desc" || gotCreate.WhenToUse != "when" || gotCreate.Activation.Mode != "keyword" || len(gotCreate.Activation.Keywords) != 2 || gotCreate.Body != "# Body\n" {
		t.Fatalf("create input = %+v", gotCreate)
	}
	if gotCreate.Source != bizmp.SourceManual {
		t.Fatalf("create source = %q, want manual", gotCreate.Source)
	}
	if gotCreateCaller.UserID != 1 || !gotCreateCaller.IsAdmin() {
		t.Fatalf("create caller = %+v", gotCreateCaller)
	}
	var createResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil || createResp["name"] != "my_skill" {
		t.Fatalf("create response = %s err=%v", rec.Body.String(), err)
	}

	putBody := `{"name":"ignored","description":"new","content":"---\nname: my_skill\n---"}`
	req = httptest.NewRequest(http.MethodPut, "/v1/skills/custom/my_skill", strings.NewReader(putBody))
	req = req.WithContext(adminCtx())
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", rec.Code, rec.Body.String())
	}
	if gotUpdateName != "my_skill" || gotUpdate.Name != "my_skill" || gotUpdate.Description != "new" || gotUpdate.Content == "" {
		t.Fatalf("update name=%q input=%+v", gotUpdateName, gotUpdate)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/skills/custom/my_skill", nil)
	req = req.WithContext(adminCtx())
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotGetName != "my_skill" {
		t.Fatalf("get status = %d name=%q body=%s", rec.Code, gotGetName, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"content":"raw"`) {
		t.Fatalf("get body = %s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/v1/skills/custom/my_skill", nil)
	req = req.WithContext(adminCtx())
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || gotDeleteName != "my_skill" {
		t.Fatalf("delete status = %d name=%q body=%s", rec.Code, gotDeleteName, rec.Body.String())
	}
}

func TestCustomSkillRoutes_BadJSONReturns400(t *testing.T) {
	svc := stubSvc{
		newCustom: func(context.Context, bizmp.Caller, bizmp.CustomSkillInput) (*bizmp.CustomSkillView, error) {
			t.Fatal("service called for bad JSON")
			return nil, nil
		},
	}
	router := newRouter(NewHandler(svc))
	req := httptest.NewRequest(http.MethodPost, "/v1/skills/custom", strings.NewReader(`{bad`))
	req = req.WithContext(adminCtx())
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json status = %d body=%s", rec.Code, rec.Body.String())
	}
}
