package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// El SW de modo offline se sirve con la versión del build incrustada (los
// nombres de caché cambian en cada deploy) y sin cachear el propio archivo.
func TestHandleServiceWorkerVersionaYNoCachea(t *testing.T) {
	s := &Server{assetVer: "abc123def456"}
	req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
	rec := httptest.NewRecorder()
	s.handleServiceWorker(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quiero 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("content-type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("cache-control = %q, quiero no-cache", cc)
	}
	body := rec.Body.String()
	if strings.Contains(body, "__VERSION__") {
		t.Fatalf("quedó el placeholder __VERSION__ sin reemplazar")
	}
	for _, want := range []string{
		"'rssr-pages-'", "'rssr-shell-'", "abc123def456",
		"MAX_PAGES = 30", "clients.claim", "Sin conexión",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("sw.js no contiene %q", want)
		}
	}
}
