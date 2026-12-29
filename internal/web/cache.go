package web

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

// TTLs de la capa de caché delante de FreshRSS. FreshRSS tarda 100–900 ms por
// llamada y la portada hace varias; con esto las páginas repetidas salen de
// memoria (milisegundos) y, pasada la ventana, se sirve stale mientras se
// refresca en segundo plano (stale-while-revalidate).
const (
	streamTTL      = 20 * time.Second
	streamStaleTTL = 2 * time.Minute
	itemsTTL       = 2 * time.Minute
	itemsStaleTTL  = 30 * time.Minute
	unreadCacheTTL = 20 * time.Second
	unreadStaleTTL = 2 * time.Minute
	metaCacheTTL   = 5 * time.Minute
)

type streamEntry struct {
	page       freshrss.StreamPage
	at         time.Time
	onlyUnread bool
}

type itemsEntry struct {
	arts []freshrss.Article
	at   time.Time
}

type idEntry struct {
	n    int
	refs []freshrss.ItemRef
	cont string
	at   time.Time
}

type unreadEntry struct {
	uc freshrss.UnreadCounts
	at time.Time
}

type metaEntry struct {
	tags   []freshrss.Tag
	subs   []freshrss.Subscription
	tagsAt time.Time
	subsAt time.Time
}

type streamCall struct {
	done chan struct{}
	page freshrss.StreamPage
	err  error
}

type itemsCall struct {
	done chan struct{}
	arts []freshrss.Article
	err  error
}

// cachedSource envuelve un DataSource con caché en memoria, deduplicación de
// llamadas concurrentes e invalidación total ante cualquier mutación.
type cachedSource struct {
	base DataSource

	mu            sync.Mutex
	gen           uint64
	streams       map[string]streamEntry
	items         map[string]itemsEntry
	unread        *unreadEntry
	meta          *metaEntry
	ids           map[string]idEntry
	streamsFlight map[string]*streamCall
	itemsFlight   map[string]*itemsCall
	refreshStream map[string]bool
	refreshItems  map[string]bool
	refreshUnread bool
}

func newCachedSource(base DataSource) *cachedSource {
	return &cachedSource{
		base:          base,
		streams:       make(map[string]streamEntry),
		items:         make(map[string]itemsEntry),
		ids:           make(map[string]idEntry),
		streamsFlight: make(map[string]*streamCall),
		itemsFlight:   make(map[string]*itemsCall),
		refreshStream: make(map[string]bool),
		refreshItems:  make(map[string]bool),
	}
}

func (c *cachedSource) invalidate() {
	c.mu.Lock()
	c.gen++
	c.streams = make(map[string]streamEntry)
	c.items = make(map[string]itemsEntry)
	c.ids = make(map[string]idEntry)
	c.unread = nil
	c.meta = nil
	c.mu.Unlock()
}

func streamKey(q freshrss.StreamQuery) string {
	return fmt.Sprintf("%s|%d|%s|%t|%d|%d|%t", q.Stream.ID(), q.Count, q.Continuation, q.OnlyUnread,
		q.Since.Unix(), q.Until.Unix(), q.OldestFirst)
}

func itemsKey(keys []string) string {
	cp := append([]string(nil), keys...)
	sort.Strings(cp)
	return strings.Join(cp, ",")
}

// StreamContents sirve de caché con SWR: hasta streamTTL es fresco; hasta
// streamStaleTTL se entrega al instante y se refresca en background.
func (c *cachedSource) StreamContents(ctx context.Context, q freshrss.StreamQuery) (freshrss.StreamPage, error) {
	key := streamKey(q)
	now := time.Now()
	c.mu.Lock()
	e, ok := c.streams[key]
	if ok {
		age := now.Sub(e.at)
		if age < streamTTL {
			c.mu.Unlock()
			return e.page, nil
		}
		if age < streamStaleTTL {
			startRefresh := !c.refreshStream[key]
			c.refreshStream[key] = true
			gen := c.gen
			c.mu.Unlock()
			if startRefresh {
				go c.fetchStream(key, q, gen, true)
			}
			return e.page, nil
		}
	}
	if call, ok := c.streamsFlight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.page, call.err
		case <-ctx.Done():
			return freshrss.StreamPage{}, ctx.Err()
		}
	}
	call := &streamCall{done: make(chan struct{})}
	c.streamsFlight[key] = call
	gen := c.gen
	c.mu.Unlock()

	page, err := c.base.StreamContents(ctx, q)
	c.mu.Lock()
	call.page, call.err = page, err
	if _, still := c.streamsFlight[key]; still {
		delete(c.streamsFlight, key)
	}
	if err == nil && c.gen == gen {
		c.streams[key] = streamEntry{page: page, at: time.Now(), onlyUnread: q.OnlyUnread}
	}
	if c.refreshStream[key] {
		delete(c.refreshStream, key)
	}
	close(call.done)
	c.mu.Unlock()
	return page, err
}

func (c *cachedSource) fetchStream(key string, q freshrss.StreamQuery, gen uint64, background bool) {
	page, err := c.base.StreamContents(context.Background(), q)
	c.mu.Lock()
	if err == nil && c.gen == gen {
		c.streams[key] = streamEntry{page: page, at: time.Now(), onlyUnread: q.OnlyUnread}
	}
	delete(c.refreshStream, key)
	c.mu.Unlock()
}

func (c *cachedSource) Items(ctx context.Context, keys []string) ([]freshrss.Article, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	key := itemsKey(keys)
	now := time.Now()
	c.mu.Lock()
	e, ok := c.items[key]
	if ok {
		age := now.Sub(e.at)
		if age < itemsTTL {
			c.mu.Unlock()
			return e.arts, nil
		}
		if age < itemsStaleTTL {
			start := !c.refreshItems[key]
			c.refreshItems[key] = true
			gen := c.gen
			cp := append([]string(nil), keys...)
			c.mu.Unlock()
			if start {
				go c.fetchItems(key, cp, gen)
			}
			return e.arts, nil
		}
	}
	if call, ok := c.itemsFlight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.arts, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &itemsCall{done: make(chan struct{})}
	c.itemsFlight[key] = call
	gen := c.gen
	c.mu.Unlock()

	arts, err := c.base.Items(ctx, keys)
	c.mu.Lock()
	call.arts, call.err = arts, err
	if _, still := c.itemsFlight[key]; still {
		delete(c.itemsFlight, key)
	}
	if err == nil && c.gen == gen {
		c.items[key] = itemsEntry{arts: arts, at: time.Now()}
	}
	close(call.done)
	c.mu.Unlock()
	return arts, err
}

func (c *cachedSource) fetchItems(key string, keys []string, gen uint64) {
	arts, err := c.base.Items(context.Background(), keys)
	c.mu.Lock()
	if err == nil && c.gen == gen {
		c.items[key] = itemsEntry{arts: arts, at: time.Now()}
	}
	delete(c.refreshItems, key)
	c.mu.Unlock()
}

func (c *cachedSource) ItemIDs(ctx context.Context, q freshrss.IDQuery) (freshrss.IDPage, error) {
	// Los contadores de la biblioteca se piden poco; 20 s de caché alcanzan.
	key := fmt.Sprintf("ids|%s|%d|%s|%t|%d", q.Stream.ID(), q.Count, q.Continuation, q.OnlyUnread, q.Since.Unix())
	c.mu.Lock()
	if e, ok := c.ids[key]; ok && time.Since(e.at) < 20*time.Second {
		c.mu.Unlock()
		return freshrss.IDPage{ItemRefs: append([]freshrss.ItemRef(nil), e.refs...), Continuation: e.cont}, nil
	}
	c.mu.Unlock()
	page, err := c.base.ItemIDs(ctx, q)
	if err == nil {
		c.mu.Lock()
		c.ids[key] = idEntry{n: len(page.ItemRefs), refs: append([]freshrss.ItemRef(nil), page.ItemRefs...), cont: page.Continuation, at: time.Now()}
		c.mu.Unlock()
	}
	return page, err
}

func (c *cachedSource) UnreadCounts(ctx context.Context) (freshrss.UnreadCounts, error) {
	now := time.Now()
	c.mu.Lock()
	if c.unread != nil {
		age := now.Sub(c.unread.at)
		if age < unreadCacheTTL {
			uc := c.unread.uc
			c.mu.Unlock()
			return uc, nil
		}
		if age < unreadStaleTTL {
			uc := c.unread.uc
			start := !c.refreshUnread
			c.refreshUnread = true
			gen := c.gen
			c.mu.Unlock()
			if start {
				go func() {
					nuc, err := c.base.UnreadCounts(context.Background())
					c.mu.Lock()
					if err == nil && c.gen == gen {
						c.unread = &unreadEntry{uc: nuc, at: time.Now()}
					}
					c.refreshUnread = false
					c.mu.Unlock()
				}()
			}
			return uc, nil
		}
	}
	c.mu.Unlock()
	uc, err := c.base.UnreadCounts(ctx)
	if err == nil {
		c.mu.Lock()
		c.unread = &unreadEntry{uc: uc, at: time.Now()}
		c.mu.Unlock()
	}
	return uc, err
}

func (c *cachedSource) Tags(ctx context.Context) ([]freshrss.Tag, error) {
	now := time.Now()
	c.mu.Lock()
	if c.meta != nil && now.Sub(c.meta.tagsAt) < metaCacheTTL {
		t := c.meta.tags
		c.mu.Unlock()
		return t, nil
	}
	c.mu.Unlock()
	t, err := c.base.Tags(ctx)
	if err == nil {
		c.mu.Lock()
		if c.meta == nil {
			c.meta = &metaEntry{}
		}
		c.meta.tags, c.meta.tagsAt = t, time.Now()
		c.mu.Unlock()
	}
	return t, err
}

func (c *cachedSource) Subscriptions(ctx context.Context) ([]freshrss.Subscription, error) {
	now := time.Now()
	c.mu.Lock()
	if c.meta != nil && c.meta.subs != nil && now.Sub(c.meta.subsAt) < metaCacheTTL {
		s := c.meta.subs
		c.mu.Unlock()
		return s, nil
	}
	c.mu.Unlock()
	s, err := c.base.Subscriptions(ctx)
	if err == nil {
		c.mu.Lock()
		if c.meta == nil {
			c.meta = &metaEntry{}
		}
		c.meta.subs, c.meta.subsAt = s, time.Now()
		c.mu.Unlock()
	}
	return s, err
}

// patchCached aplica el cambio en los streams/artículos ya cacheados sin
// tirar todo el caché: así marcar leídas mientras scrolleás no enfría la
// portada (auto-leída llama /api/read seguido).
func (c *cachedSource) patchCached(keys []string, read, star *bool) {
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	adjust := func(cats []string, tag string, on bool) []string {
		out := cats[:0]
		found := false
		for _, t := range cats {
			if t == tag {
				found = true
				if !on {
					continue
				}
			}
			out = append(out, t)
		}
		if on && !found {
			out = append(out, tag)
		}
		return out
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++ // los vuelos en curso no deben pisar lo ya aplicado
	for k, e := range c.streams {
		if e.onlyUnread && read != nil && *read {
			// Stream de no leídos: sacar las que se acaban de marcar.
			items := e.page.Items[:0]
			removed := false
			for _, it := range e.page.Items {
				a := it.Article()
				if set[a.Key] {
					removed = true
					continue
				}
				items = append(items, it)
			}
			if removed {
				e.page.Items = items
				c.streams[k] = e
			}
			continue
		}
		if e.onlyUnread && read != nil && !*read {
			// No podemos reinsertar sin ir a FreshRSS: invalidar sólo este.
			delete(c.streams, k)
			continue
		}
		changed := false
		for i := range e.page.Items {
			a := e.page.Items[i].Article()
			if !set[a.Key] {
				continue
			}
			if read != nil {
				e.page.Items[i].Categories = adjust(e.page.Items[i].Categories, freshrss.TagRead, *read)
				changed = true
			}
			if star != nil {
				e.page.Items[i].Categories = adjust(e.page.Items[i].Categories, freshrss.TagStarred, *star)
				changed = true
			}
		}
		if changed {
			c.streams[k] = e
		}
	}
	for k, e := range c.items {
		changed := false
		for i := range e.arts {
			if !set[e.arts[i].Key] {
				continue
			}
			if read != nil {
				e.arts[i].Read = *read
			}
			if star != nil {
				e.arts[i].Starred = *star
			}
			changed = true
		}
		if changed {
			c.items[k] = e
		}
	}
	if read != nil && *read {
		// que los contadores se refresquen en la próxima lectura
		c.unread = nil
	}
	c.ids = make(map[string]idEntry)
}

// Mutaciones: pasan directo. Las de lectura/estrella parchean el caché; las
// estructurales invalidan todo.
func (c *cachedSource) SetStarred(ctx context.Context, keys []string, starred bool) error {
	err := c.base.SetStarred(ctx, keys, starred)
	if err == nil {
		v := starred
		c.patchCached(keys, nil, &v)
	}
	return err
}

func (c *cachedSource) MarkRead(ctx context.Context, keys []string, read bool) error {
	err := c.base.MarkRead(ctx, keys, read)
	if err == nil {
		v := read
		c.patchCached(keys, &v, nil)
	}
	return err
}

func (c *cachedSource) MarkAllRead(ctx context.Context, stream freshrss.Stream) error {
	err := c.base.MarkAllRead(ctx, stream)
	c.invalidate()
	return err
}

func (c *cachedSource) SetLabel(ctx context.Context, key, label string, on bool) error {
	err := c.base.SetLabel(ctx, key, label, on)
	c.invalidate()
	return err
}

func (c *cachedSource) RenameFeed(ctx context.Context, feedID, title string) error {
	err := c.base.RenameFeed(ctx, feedID, title)
	c.invalidate()
	return err
}

func (c *cachedSource) MoveFeed(ctx context.Context, feedID, category string) error {
	err := c.base.MoveFeed(ctx, feedID, category)
	c.invalidate()
	return err
}

func (c *cachedSource) QuickAdd(ctx context.Context, feedURL string) error {
	err := c.base.QuickAdd(ctx, feedURL)
	c.invalidate()
	return err
}

func (c *cachedSource) Unsubscribe(ctx context.Context, feedID string) error {
	err := c.base.Unsubscribe(ctx, feedID)
	c.invalidate()
	return err
}

func (c *cachedSource) Diag(ctx context.Context) (freshrss.Diag, error) {
	return c.base.Diag(ctx)
}
