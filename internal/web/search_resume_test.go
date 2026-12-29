package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

// scriptSource devuelve páginas según el token de continuación.
type scriptSource struct {
	*countingSource
	pages map[string]freshrss.StreamPage
	errs  map[string]error
	calls []string
}

func (f *scriptSource) StreamContents(_ context.Context, q freshrss.StreamQuery) (freshrss.StreamPage, error) {
	f.calls = append(f.calls, q.Continuation)
	if err := f.errs[q.Continuation]; err != nil {
		return freshrss.StreamPage{}, err
	}
	return f.pages[q.Continuation], nil
}

func searchItem(id, title string, pub time.Time) freshrss.Item {
	return freshrss.Item{
		ID:        id,
		Title:     title,
		Published: freshrss.Timestamp{Time: pub},
		Origin:    freshrss.Origin{Title: "Feed"},
	}
}

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout esperando %s", what)
}

func TestSearchIndexResumesAfterInterruptedBuild(t *testing.T) {
	old := searchIndexPath
	dir := t.TempDir()
	searchIndexPath = func() string { return filepath.Join(dir, "search-index.json") }
	defer func() { searchIndexPath = old }()

	now := time.Now()
	// Primera corrida: página 1 trae una nota y un cursor; página 2 falla.
	first := &scriptSource{
		pages: map[string]freshrss.StreamPage{
			"": {Items: []freshrss.Item{searchItem("301", "Primera nota del indice", now)}, Continuation: "CUR1"},
		},
		errs: map[string]error{"CUR1": errors.New("boom")},
	}
	s := &Server{src: first, log: slog.New(slog.NewTextHandler(io.Discard, nil)), search: newSearchIndex()}
	waitFor(t, "primer build", func() bool { s.searchNotes(context.Background(), "primera"); return s.search.hasData() })
	waitFor(t, "build libre", func() bool {
		s.search.mu.Lock()
		defer s.search.mu.Unlock()
		return !s.search.busy
	})
	s.search.mu.Lock()
	cont, complete := s.search.cont, s.search.complete
	s.search.mu.Unlock()
	if complete || cont != "CUR1" {
		t.Fatalf("tras error complete=%v cont=%q, quiero false/CUR1", complete, cont)
	}

	// Segunda corrida: retoma desde CUR1 y termina la lista.
	second := &scriptSource{
		pages: map[string]freshrss.StreamPage{
			"CUR1": {Items: []freshrss.Item{searchItem("302", "Segunda nota vieja", now.Add(-48*time.Hour))}},
		},
	}
	s.src = second
	s.search.mu.Lock()
	s.search.refreshedAt = time.Now().Add(-time.Hour)
	s.search.mu.Unlock()
	if got := s.searchNotes(context.Background(), "segunda"); len(got) != 1 || got[0].Key != "302" {
		t.Fatalf("retoma desde cursor = %+v", got)
	}
	if got := s.searchNotes(context.Background(), "primera"); len(got) != 1 || got[0].Key != "301" {
		t.Fatalf("la nota previa se perdió: %+v", got)
	}
	if len(second.calls) == 0 || second.calls[0] != "CUR1" {
		t.Fatalf("no retomó desde CUR1: %v", second.calls)
	}
	waitFor(t, "build completo", func() bool {
		s.search.mu.Lock()
		defer s.search.mu.Unlock()
		return !s.search.busy && s.search.complete && s.search.cont == ""
	})

	reloaded := newSearchIndex()
	if !reloaded.complete || len(reloaded.entries) != 2 {
		t.Fatalf("recarga ready=%v complete=%v entries=%d", reloaded.ready, reloaded.complete, len(reloaded.entries))
	}
}

type slowSource struct {
	*countingSource
	gate chan struct{}
}

func (f *slowSource) StreamContents(ctx context.Context, _ freshrss.StreamQuery) (freshrss.StreamPage, error) {
	select {
	case <-f.gate:
	case <-ctx.Done():
		return freshrss.StreamPage{}, ctx.Err()
	}
	return freshrss.StreamPage{}, nil
}

func TestSearchIndexDoesNotBlockFirstQuery(t *testing.T) {
	old := searchIndexPath
	dir := t.TempDir()
	searchIndexPath = func() string { return filepath.Join(dir, "search-index.json") }
	defer func() { searchIndexPath = old }()

	src := &slowSource{gate: make(chan struct{})}
	s := &Server{src: src, log: slog.New(slog.NewTextHandler(io.Discard, nil)), search: newSearchIndex()}

	start := time.Now()
	got := s.searchNotes(context.Background(), "bitcoin")
	elapsed := time.Since(start)
	close(src.gate)
	waitFor(t, "build en segundo plano", func() bool {
		s.search.mu.Lock()
		defer s.search.mu.Unlock()
		return !s.search.busy
	})

	if len(got) != 0 {
		t.Fatalf("índice vacío devolvió %d resultados", len(got))
	}
	if elapsed < searchWait-200*time.Millisecond || elapsed > searchWait+900*time.Millisecond {
		t.Fatalf("esperó %v, quiero ~%v", elapsed, searchWait)
	}
}
