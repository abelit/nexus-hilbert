package citype

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestCreateAndUpdateModelLayer(t *testing.T) {
	repo := adminRepo()
	h := writeRouter(t, repo, "admin", false, 7)

	rec := send(t, h, http.MethodPost, "/v1/cmdb/ci-types",
		`{"name":"switch","unique_key":"hostname","alias":"交换机","layer":"L4"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body %s", rec.Code, rec.Body.String())
	}
	var dto citTypeDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto.Layer != "L4" {
		t.Fatalf("created layer = %q", dto.Layer)
	}
	if repo.lastCreate == nil || repo.lastCreate.Type.Layer == nil || *repo.lastCreate.Type.Layer != "L4" {
		t.Fatalf("create input layer = %+v", repo.lastCreate)
	}

	rec = send(t, h, http.MethodPut, "/v1/cmdb/ci-types/1", `{"layer":"G"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, body %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto.Layer != "G" {
		t.Fatalf("updated layer = %q", dto.Layer)
	}
	if repo.lastUpdate == nil || repo.lastUpdate.Type.Layer == nil || *repo.lastUpdate.Type.Layer != "G" {
		t.Fatalf("update input layer = %+v", repo.lastUpdate)
	}

	rec = send(t, h, http.MethodPut, "/v1/cmdb/ci-types/1", `{"layer":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d, body %s", rec.Code, rec.Body.String())
	}
	if repo.lastUpdate == nil || repo.lastUpdate.Type.Layer == nil || *repo.lastUpdate.Type.Layer != "" {
		t.Fatalf("cleared layer = %+v", repo.lastUpdate)
	}

	rec = send(t, h, http.MethodPut, "/v1/cmdb/ci-types/1", `{"layer":"L9"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid layer status = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := send(t, h, http.MethodPut, "/v1/cmdb/ci-types/1", `{"alias":"a"}`); rec.Code != http.StatusOK {
		t.Fatalf("omitted layer status = %d, body %s", rec.Code, rec.Body.String())
	}
}
