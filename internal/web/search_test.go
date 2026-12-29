package web

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

func TestFoldSearchStripsAccents(t *testing.T) {
	if got := foldSearch("Canción de Música ÑOÑA"); got != "cancion de musica nona" {
		t.Fatalf("foldSearch = %q", got)
	}
}

func TestSearchNotesFindsByTitleFeedAndText(t *testing.T) {
	old := searchIndexPath
	dir := t.TempDir()
	searchIndexPath = func() string { return filepath.Join(dir, "search-index.json") }
	defer func() { searchIndexPath = old }()

	now := time.Now()
	src := &countingSource{page: freshrss.StreamPage{Items: []freshrss.Item{
		{
			ID:        "101",
			Title:     "Bitcoin rompe un récord histórico",
			Published: freshrss.Timestamp{Time: now},
			Origin:    freshrss.Origin{Title: "Cripto Hoy"},
			Content:   freshrss.Summary{Content: "<p>El mercado celebra la suba.</p>"},
		},
		{
			ID:        "102",
			Title:     "Receta de empanadas",
			Published: freshrss.Timestamp{Time: now.Add(-time.Hour)},
			Origin:    freshrss.Origin{Title: "Cocina Argentina"},
			Content:   freshrss.Summary{Content: "<p>Hablamos de la economía doméstica y el bitcoin en la cocina.</p>"},
		},
		{
			ID:        "103",
			Title:     "Novedades del clima",
			Published: freshrss.Timestamp{Time: now.Add(-2 * time.Hour)},
			Origin:    freshrss.Origin{Title: "Meteoro"},
			Content:   freshrss.Summary{Content: "<p>Lluvia para el fin de semana.</p>"},
		},
	}}}

	s := &Server{src: src, log: slog.New(slog.NewTextHandler(io.Discard, nil)), search: newSearchIndex()}
	got := s.searchNotes(context.Background(), "bitcoin")
	if len(got) != 2 {
		t.Fatalf("resultados bitcoin = %d, quiero 2", len(got))
	}
	if got[0].Key != "101" {
		t.Fatalf("primero = %q, quiero 101 (título pesa más)", got[0].Key)
	}

	// Acentos y mayúsculas: "record" debe encontrar "récord".
	got = s.searchNotes(context.Background(), "RECORD")
	if len(got) != 1 || got[0].Key != "101" {
		t.Fatalf("record = %+v", got)
	}
	// Por fuente.
	got = s.searchNotes(context.Background(), "cocina argentina")
	if len(got) != 1 || got[0].Key != "102" {
		t.Fatalf("fuente = %+v", got)
	}
	// Dos términos en campos distintos (título + texto).
	got = s.searchNotes(context.Background(), "récord mercado")
	if len(got) != 1 || got[0].Key != "101" {
		t.Fatalf("dos términos = %+v", got)
	}
	// Query demasiado corta no busca.
	if got = s.searchNotes(context.Background(), "a"); len(got) != 0 {
		t.Fatalf("query corta devolvió %d", len(got))
	}

	// El índice quedó persistido y se puede recargar.
	reloaded := newSearchIndex()
	if !reloaded.ready || len(reloaded.entries) != 3 {
		t.Fatalf("índice recargado ready=%v entries=%d", reloaded.ready, len(reloaded.entries))
	}
}

func TestSearchIndexRefreshesIncrementally(t *testing.T) {
	old := searchIndexPath
	dir := t.TempDir()
	searchIndexPath = func() string { return filepath.Join(dir, "search-index.json") }
	defer func() { searchIndexPath = old }()

	now := time.Now()
	var page freshrss.StreamPage
	src := &countingSource{}
	srcFn := &funcSource{countingSource: src, fn: func() freshrss.StreamPage { return page }}

	page = freshrss.StreamPage{Items: []freshrss.Item{{
		ID: "201", Title: "Nota vieja", Published: freshrss.Timestamp{Time: now.Add(-24 * time.Hour)},
		Origin: freshrss.Origin{Title: "Feed"},
	}}}
	s := &Server{src: srcFn, log: slog.New(slog.NewTextHandler(io.Discard, nil)), search: newSearchIndex()}
	if got := s.searchNotes(context.Background(), "vieja"); len(got) != 1 {
		t.Fatalf("vieja = %d", len(got))
	}

	// Llega una nota nueva: el refresh incremental la suma sin perder la vieja.
	page = freshrss.StreamPage{Items: []freshrss.Item{
		{ID: "202", Title: "Nota nueva", Published: freshrss.Timestamp{Time: now}, Origin: freshrss.Origin{Title: "Feed"}},
		{ID: "201", Title: "Nota vieja", Published: freshrss.Timestamp{Time: now.Add(-24 * time.Hour)}, Origin: freshrss.Origin{Title: "Feed"}},
	}}
	s.search.mu.Lock()
	s.search.refreshedAt = time.Now().Add(-time.Hour)
	s.search.mu.Unlock()
	if got := s.searchNotes(context.Background(), "nueva"); len(got) != 1 || got[0].Key != "202" {
		t.Fatalf("nueva = %+v", got)
	}
	if got := s.searchNotes(context.Background(), "vieja"); len(got) != 1 {
		t.Fatalf("vieja tras refresh = %d", len(got))
	}
}

type funcSource struct {
	*countingSource
	fn func() freshrss.StreamPage
}

func (f *funcSource) StreamContents(context.Context, freshrss.StreamQuery) (freshrss.StreamPage, error) {
	return f.fn(), nil
}
