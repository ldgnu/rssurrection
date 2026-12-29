package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/ldgnu/rssurrection/internal/config"
	"github.com/ldgnu/rssurrection/internal/freshrss"
)

// randomSource extiende countingSource con ItemIDs programable.
type randomSource struct {
	countingSource
	ids freshrss.IDPage
	err error
}

func (f *randomSource) ItemIDs(context.Context, freshrss.IDQuery) (freshrss.IDPage, error) {
	return f.ids, f.err
}

func TestHandleRandomRedirectsToUnread(t *testing.T) {
	base, _ := url.Parse("https://freshrss.example")
	src := &randomSource{ids: freshrss.IDPage{ItemRefs: []freshrss.ItemRef{
		{ID: "tag:google.com,2005:reader/item/000000000000000a"},
		{ID: "tag:google.com,2005:reader/item/000000000000000b"},
	}}}
	s := &Server{
		cfg: config.Config{FreshRSS: config.FreshRSS{BaseURL: base, User: "u"}},
		log: slog.Default(),
		src: src,
	}
	req := httptest.NewRequest(http.MethodGet, "/aleatoria", nil)
	rec := httptest.NewRecorder()
	s.handleRandom(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, quiero 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if loc != "/a/10" && loc != "/a/11" {
		t.Fatalf("Location = %q, quiero /a/10 o /a/11", loc)
	}
}

func TestHandleRandomWithoutUnreadFallsBack(t *testing.T) {
	base, _ := url.Parse("https://freshrss.example")
	s := &Server{
		cfg: config.Config{FreshRSS: config.FreshRSS{BaseURL: base, User: "u"}},
		log: slog.Default(),
		src: &randomSource{},
	}
	req := httptest.NewRequest(http.MethodGet, "/aleatoria", nil)
	rec := httptest.NewRecorder()
	s.handleRandom(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?unread=1" {
		t.Fatalf("status=%d Location=%q, quiero 303 a /?unread=1", rec.Code, rec.Header().Get("Location"))
	}

	s.cfg.FreshRSS.BaseURL = nil
	req = httptest.NewRequest(http.MethodGet, "/aleatoria", nil)
	rec = httptest.NewRecorder()
	s.handleRandom(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("sin configurar: status=%d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if strings.Contains(rec.Header().Get("Location"), "aleatoria") {
		t.Fatalf("Location inesperado: %q", rec.Header().Get("Location"))
	}
}
