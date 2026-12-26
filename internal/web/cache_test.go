package web

import (
	"context"
	"testing"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

type countingSource struct {
	streams, items, unreads int
	page                    freshrss.StreamPage
}

func (f *countingSource) Diag(context.Context) (freshrss.Diag, error) { return freshrss.Diag{}, nil }
func (f *countingSource) StreamContents(context.Context, freshrss.StreamQuery) (freshrss.StreamPage, error) {
	f.streams++
	return f.page, nil
}
func (f *countingSource) ItemIDs(context.Context, freshrss.IDQuery) (freshrss.IDPage, error) {
	return freshrss.IDPage{}, nil
}
func (f *countingSource) Items(context.Context, []string) ([]freshrss.Article, error) {
	f.items++
	return []freshrss.Article{{Key: "1", Title: "UNO"}}, nil
}
func (f *countingSource) Tags(context.Context) ([]freshrss.Tag, error)     { return nil, nil }
func (f *countingSource) SetStarred(context.Context, []string, bool) error { return nil }
func (f *countingSource) MarkRead(context.Context, []string, bool) error   { return nil }
func (f *countingSource) Subscriptions(context.Context) ([]freshrss.Subscription, error) {
	return nil, nil
}
func (f *countingSource) UnreadCounts(context.Context) (freshrss.UnreadCounts, error) {
	f.unreads++
	return freshrss.UnreadCounts{}, nil
}
func (f *countingSource) RenameFeed(context.Context, string, string) error     { return nil }
func (f *countingSource) MoveFeed(context.Context, string, string) error       { return nil }
func (f *countingSource) MarkAllRead(context.Context, freshrss.Stream) error   { return nil }
func (f *countingSource) SetLabel(context.Context, string, string, bool) error { return nil }
func (f *countingSource) QuickAdd(context.Context, string) error               { return nil }
func (f *countingSource) Unsubscribe(context.Context, string) error            { return nil }

func TestCacheHitAndInvalidateOnMutation(t *testing.T) {
	base := &countingSource{page: freshrss.StreamPage{Items: []freshrss.Item{{Title: "a"}}}}
	c := newCachedSource(base)
	q := freshrss.StreamQuery{Stream: freshrss.ReadingList(), Count: 30}
	for i := 0; i < 5; i++ {
		p, err := c.StreamContents(context.Background(), q)
		if err != nil || len(p.Items) != 1 {
			t.Fatalf("stream %d: %v %v", i, p, err)
		}
	}
	if base.streams != 1 {
		t.Fatalf("llamadas al FreshRSS = %d, quiero 1", base.streams)
	}
	if _, err := c.Items(context.Background(), []string{"1", "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Items(context.Background(), []string{"2", "1"}); err != nil {
		t.Fatal(err)
	}
	if base.items != 1 {
		t.Fatalf("items (clave sin orden) = %d, quiero 1", base.items)
	}
	// Marcar leída/estrella parchea el caché: la portada sigue caliente.
	if err := c.MarkRead(context.Background(), []string{"1"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StreamContents(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if base.streams != 1 {
		t.Fatalf("tras marcar leída llamadas = %d, quiero 1 (parcheado)", base.streams)
	}
	// Una mutación estructural sí invalida todo.
	if err := c.MarkAllRead(context.Background(), freshrss.ReadingList()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.StreamContents(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if base.streams != 2 {
		t.Fatalf("tras invalidar llamadas = %d, quiero 2", base.streams)
	}
}

func TestCacheStaleWhileRevalidate(t *testing.T) {
	base := &countingSource{page: freshrss.StreamPage{Items: []freshrss.Item{{Title: "viejo"}}}}
	c := newCachedSource(base)
	q := freshrss.StreamQuery{Stream: freshrss.ReadingList(), Count: 30}
	if _, err := c.StreamContents(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	key := streamKey(q)
	c.mu.Lock()
	e := c.streams[key]
	e.at = time.Now().Add(-(streamTTL + time.Second)) // vencido pero dentro del stale
	c.streams[key] = e
	c.mu.Unlock()
	// Debe responder ya (stale) sin bloquearse.
	p, err := c.StreamContents(context.Background(), q)
	if err != nil || p.Items[0].Title != "viejo" {
		t.Fatalf("stale no devolvió el valor viejo: %v %v", p, err)
	}
}
