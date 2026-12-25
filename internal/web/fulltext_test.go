package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchFullTextExtractsMainContent(t *testing.T) {
	long := strings.Repeat("Esta es una nota completa con bastante texto para que el extractor la elija como contenido principal. ", 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<html><body><nav>Menu Inicio Deportes Politica</nav>
<article><h1>Titulo</h1><p>%s</p><p>%s</p><p>%s</p></article>
<footer>Copyright 2026 todos los derechos</footer></body></html>`, long, long, long)
	}))
	defer srv.Close()

	out := fetchFullText(context.Background(), srv.URL)
	if strings.Count(out, "<p>") != 3 {
		t.Fatalf("quiero 3 párrafos, obtuve %d: %q", strings.Count(out, "<p>"), out[:min(len(out), 200)])
	}
	if strings.Contains(out, "Menu Inicio") || strings.Contains(out, "Copyright") {
		t.Fatalf("se coló ruido de nav/footer: %q", out[:min(len(out), 200)])
	}
	// cache: segunda llamada con el server ya cerrado debe responder igual
	srv.Close()
	if out2 := fetchFullText(context.Background(), srv.URL); out2 != out {
		t.Fatalf("no usó cache")
	}
}
