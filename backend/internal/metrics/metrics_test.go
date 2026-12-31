package metrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "github.com/travail/vellichor/backend/internal/db/sqlc"
)

type fakeStatusCounter struct {
	rows []db.CountPagesByMetaStatusRow
	err  error
}

func (f *fakeStatusCounter) CountPagesByMetaStatus(context.Context) ([]db.CountPagesByMetaStatusRow, error) {
	return f.rows, f.err
}

func TestRegistry_RenderAndHandler(t *testing.T) {
	sc := &fakeStatusCounter{
		rows: []db.CountPagesByMetaStatusRow{
			{MetaStatus: "pending", Count: 7},
		},
	}
	reg := NewRegistry(nil, sc, nil)
	reg.RecordPageMetaFetch("succeeded")
	reg.RecordPageMetaFetch("succeeded")
	reg.RecordPageMetaFetch("failed_permanent")
	reg.RecordPageMetaFetch("failed_retryable")
	reg.RecordCleanupDeleted("orphan_pages", 4)
	reg.RecordCleanupDeleted("orphan_tags", 9)
	reg.RecordRateLimitRejected("POST", "/api/signin")
	reg.RecordRateLimitRejected("POST", "/api/signin")
	reg.RecordRateLimitRejected("GET", `/api/weird"path`)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != contentType {
		t.Fatalf("Content-Type = %q, want %q", ct, contentType)
	}

	body := rec.Body.String()
	wants := []string{
		`vellichor_pagemeta_pages{status="pending"} 7`,
		`vellichor_pagemeta_pages{status="fetched"} 0`,
		`vellichor_pagemeta_pages{status="failed"} 0`,
		`vellichor_pagemeta_fetch_total{result="succeeded"} 2`,
		`vellichor_pagemeta_fetch_total{result="failed_permanent"} 1`,
		`vellichor_pagemeta_fetch_total{result="failed_retryable"} 1`,
		`vellichor_cleanup_deleted_rows_total{target="orphan_pages"} 4`,
		`vellichor_cleanup_deleted_rows_total{target="orphan_tags"} 9`,
		`vellichor_ratelimit_rejected_total{method="POST",path="/api/signin"} 2`,
		`vellichor_ratelimit_rejected_total{method="GET",path="/api/weird\"path"} 1`,
	}
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("output missing %q\ngot:\n%s", want, body)
		}
	}
}

func TestRegistry_OmitsPageMetaPagesOnQueryError(t *testing.T) {
	sc := &fakeStatusCounter{err: errors.New("db timeout")}
	reg := NewRegistry(nil, sc, nil)
	body := reg.Render(context.Background())

	if strings.Contains(body, "vellichor_pagemeta_pages") {
		t.Fatalf("expected vellichor_pagemeta_pages to be omitted on error, got:\n%s", body)
	}
}
