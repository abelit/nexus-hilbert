package approval

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestWriteErrMapsConflict(t *testing.T) {
	rec := httptest.NewRecorder()
	writeErr(rec, errs.ErrConflict)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":"conflict"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
