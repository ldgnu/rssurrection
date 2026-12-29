package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
	"github.com/ldgnu/rssurrection/internal/htmlsafe"
)

// Buscador global de notas. La API GReader de FreshRSS no implementa `search`
// (ignora el parámetro y devuelve el stream sin filtrar), así que mantenemos
// un índice liviano en memoria con título/fuente/texto, persistido junto al
// STATE_PATH para no reconstruirlo en cada reinicio. Se refresca de forma
// incremental: las notas nuevas entran por el tope del reading-list.
const (
	searchPageSize   = 200
	searchMaxPages   = 60
	searchMaxText    = 1200
	searchMaxResults = 60
	searchMinQuery   = 2
	searchIndexTTL   = 5 * time.Minute
)

type searchEntry struct {
	Key       string    `json:"k"`
	Title     string    `json:"t"`
	Feed      string    `json:"f"`
	Link      string    `json:"u,omitempty"`
	Published time.Time `json:"p"`
	Image     string    `json:"i,omitempty"`
	Starred   bool      `json:"s,omitempty"`
	Read      bool      `json:"r,omitempty"`
	Text      string    `json:"x,omitempty"`

	foldTitle string `json:"-"`
	foldFeed  string `json:"-"`
	foldText  string `json:"-"`
}

type searchIndex struct {
	mu          sync.Mutex
	entries     []searchEntry
	keys        map[string]bool
	ready       bool
	busy        bool
	refreshedAt time.Time
	done        chan struct{}
}

type searchIndexFile struct {
	SavedAt time.Time     `json:"savedAt"`
	Entries []searchEntry `json:"entries"`
}

// searchIndexPath vive al lado del STATE_PATH (mismo volumen /data).
var searchIndexPath = func() string {
	return filepath.Join(filepath.Dir(readLogPath()), "search-index.json")
}

func newSearchIndex() *searchIndex {
	idx := &searchIndex{keys: make(map[string]bool)}
	idx.load()
	return idx
}

func (idx *searchIndex) load() {
	b, err := os.ReadFile(searchIndexPath())
	if err != nil {
		return
	}
	var f searchIndexFile
	if json.Unmarshal(b, &f) != nil || len(f.Entries) == 0 {
		return
	}
	keys := make(map[string]bool, len(f.Entries))
	for i := range f.Entries {
		e := &f.Entries[i]
		prepareEntry(e)
		if e.Key != "" {
			keys[e.Key] = true
		}
	}
	sortEntries(f.Entries)
	idx.entries = f.Entries
	idx.keys = keys
	idx.ready = true
	idx.refreshedAt = f.SavedAt
}

func prepareEntry(e *searchEntry) {
	e.foldTitle = foldSearch(e.Title)
	e.foldFeed = foldSearch(e.Feed)
	e.foldText = foldSearch(e.Text)
}

func sortEntries(entries []searchEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Published.After(entries[j].Published)
	})
}

func entryFromArticle(a freshrss.Article, rawText string) searchEntry {
	e := searchEntry{
		Key:       a.Key,
		Title:     strings.TrimSpace(a.Title),
		Feed:      strings.TrimSpace(a.FeedTitle),
		Link:      a.Link,
		Published: a.Published,
		Image:     a.ImageURL,
		Starred:   a.Starred,
		Read:      a.Read,
		Text:      truncateRunes(rawText, searchMaxText),
	}
	prepareEntry(&e)
	return e
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// foldSearch normaliza para comparar sin acentos ni mayúsculas.
var foldReplacer = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"à", "a", "è", "e", "ì", "i", "ò", "o", "ù", "u",
	"â", "a", "ê", "e", "î", "i", "ô", "o", "û", "u", "ç", "c",
)

func foldSearch(s string) string {
	return foldReplacer.Replace(strings.ToLower(s))
}

func (idx *searchIndex) snapshot() []searchEntry {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.entries
}

func (s *Server) saveSearchIndex(entries []searchEntry, savedAt time.Time) {
	b, err := json.Marshal(searchIndexFile{SavedAt: savedAt, Entries: entries})
	if err != nil {
		return
	}
	p := searchIndexPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

// buildSearchIndex recorre el reading-list de FreshRSS. Si ya había índice
// (full=false) corta apenas encuentra una nota conocida; si es la primera vez
// recorre hasta el tope de páginas para tener "todas las notas".
func (s *Server) buildSearchIndex(ctx context.Context, full bool) {
	idx := s.search
	if idx == nil {
		return
	}
	defer func() {
		idx.mu.Lock()
		idx.busy = false
		if idx.done != nil {
			close(idx.done)
			idx.done = nil
		}
		idx.mu.Unlock()
	}()

	idx.mu.Lock()
	known := make(map[string]bool, len(idx.keys))
	for k := range idx.keys {
		known[k] = true
	}
	existing := idx.entries
	idx.mu.Unlock()

	hadEntries := len(existing) > 0
	collectAll := full || !hadEntries
	fresh := make([]searchEntry, 0, 64)
	seen := make(map[string]bool)
	cont := ""
	for page := 0; page < searchMaxPages; page++ {
		if ctx.Err() != nil {
			break
		}
		pg, err := s.src.StreamContents(ctx, freshrss.StreamQuery{
			Stream:       freshrss.ReadingList(),
			Count:        searchPageSize,
			Continuation: cont,
		})
		if err != nil {
			s.log.Warn("search index fetch failed", "error", err)
			break
		}
		if len(pg.Items) == 0 {
			break
		}
		hitKnown := false
		for _, it := range pg.Items {
			a := it.Article()
			if a.Key == "" || seen[a.Key] {
				continue
			}
			seen[a.Key] = true
			if known[a.Key] {
				hitKnown = true
				if !collectAll {
					continue
				}
			}
			if known[a.Key] && !collectAll {
				continue
			}
			fresh = append(fresh, entryFromArticle(a, htmlsafe.Text(a.ContentHTML)))
		}
		cont = pg.Continuation
		if cont == "" || (hitKnown && !collectAll) {
			break
		}
	}

	if len(fresh) == 0 && hadEntries {
		idx.mu.Lock()
		idx.ready = true
		idx.refreshedAt = time.Now()
		idx.mu.Unlock()
		return
	}

	merged := make([]searchEntry, 0, len(existing)+len(fresh))
	seenKeys := make(map[string]bool, len(existing)+len(fresh))
	for _, e := range fresh {
		if !seenKeys[e.Key] {
			seenKeys[e.Key] = true
			merged = append(merged, e)
		}
	}
	for _, e := range existing {
		if !seenKeys[e.Key] {
			seenKeys[e.Key] = true
			merged = append(merged, e)
		}
	}
	sortEntries(merged)
	keys := make(map[string]bool, len(merged))
	for _, e := range merged {
		keys[e.Key] = true
	}
	now := time.Now()
	idx.mu.Lock()
	idx.entries, idx.keys, idx.ready, idx.refreshedAt = merged, keys, true, now
	idx.mu.Unlock()
	s.saveSearchIndex(merged, now)
}

// ensureSearchIndex devuelve true si hay índice para consultar. La primera vez
// construye en el momento (tarda unos segundos); si ya existe pero está viejo,
// responde con lo cacheado y refresca en segundo plano.
func (s *Server) ensureSearchIndex(ctx context.Context) bool {
	idx := s.search
	if idx == nil || s.src == nil {
		return false
	}
	idx.mu.Lock()
	if idx.ready && time.Since(idx.refreshedAt) < searchIndexTTL {
		idx.mu.Unlock()
		return true
	}
	if idx.busy {
		done, ready := idx.done, idx.ready
		idx.mu.Unlock()
		if ready {
			return true
		}
		select {
		case <-done:
		case <-ctx.Done():
		}
		idx.mu.Lock()
		r := idx.ready
		idx.mu.Unlock()
		return r
	}
	idx.busy = true
	idx.done = make(chan struct{})
	idx.mu.Unlock()

	// Refresco incremental (o primera construcción) en el momento: con índice
	// caliente es 1 página (~150 ms) y así los resultados recién llegados no
	// se pierden por una carrera con el refresh en segundo plano.
	s.buildSearchIndex(ctx, !idx.isReady())
	idx.mu.Lock()
	r := idx.ready
	idx.mu.Unlock()
	return r
}

func (idx *searchIndex) isReady() bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.ready
}

// searchNotes devuelve los resultados como tarjetas listas para el lector.
func (s *Server) searchNotes(ctx context.Context, query string) []articleView {
	q := strings.TrimSpace(query)
	if len([]rune(q)) < searchMinQuery {
		return nil
	}
	if !s.ensureSearchIndex(ctx) {
		return nil
	}
	terms := strings.Fields(foldSearch(q))
	if len(terms) == 0 {
		return nil
	}
	type scored struct {
		e     searchEntry
		score int
	}
	entries := s.search.snapshot()
	matches := make([]scored, 0, 16)
	for _, e := range entries {
		score := 0
		ok := true
		for _, t := range terms {
			hit := 0
			if strings.Contains(e.foldTitle, t) {
				hit += 4
			}
			if strings.Contains(e.foldFeed, t) {
				hit += 2
			}
			if strings.Contains(e.foldText, t) {
				hit++
			}
			if hit == 0 {
				ok = false
				break
			}
			score += hit
		}
		if ok {
			matches = append(matches, scored{e: e, score: score})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].e.Published.After(matches[j].e.Published)
	})
	if len(matches) > searchMaxResults {
		matches = matches[:searchMaxResults]
	}
	out := make([]articleView, 0, len(matches))
	for _, m := range matches {
		e := m.e
		img := resolveMediaURL(e.Image, e.Link)
		v := articleView{
			Key:         e.Key,
			Title:       e.Title,
			Feed:        e.Feed,
			Published:   e.Published,
			Excerpt:     truncateRunes(strings.TrimSpace(e.Text), excerptRunes),
			ImageURL:    s.imageURL(img),
			ImageCard:   s.imageURLWidth(img, 800),
			ImageHero:   s.imageURLWidth(img, 1440),
			Link:        e.Link,
			Read:        e.Read,
			Starred:     e.Starred,
			AccentClass: accentClass(e.Feed),
		}
		if u, err := url.Parse(e.Link); err == nil {
			v.Domain = strings.TrimPrefix(u.Host, "www.")
		}
		if v.ImageURL == "" && e.Link != "" {
			v.OGImage = s.ogURLWidth(e.Link, 800)
			v.OGHero = s.ogURLWidth(e.Link, 1440)
		}
		out = append(out, v)
	}
	for i := range out {
		if i+1 < len(out) {
			out[i].NextKey = out[i+1].Key
		}
	}
	return out
}

// handleSearch sirve /buscar?q= con los resultados como portada normal.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 120 {
		q = truncateRunes(q, 120)
	}
	data := s.baseData("Buscar", "home")
	data.Bare = true
	data.Stream = true
	data.Mosaic = true
	data.SearchMode = true
	data.SearchQuery = q
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal = s.unreadByLabel(r.Context())
	data.ToggleHref = "/buscar?q=" + url.QueryEscape(q)
	if q != "" {
		data.Articles = s.searchNotes(r.Context(), q)
		data.Pages = fibChunk(data.Articles)
		data.SearchCount = len(data.Articles)
		data.Title = "Buscar: " + q
	}
	s.render(w, r, http.StatusOK, "home", data)
}

type searchHitJSON struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Feed      string `json:"feed"`
	Excerpt   string `json:"excerpt"`
	Time      string `json:"time"`
	Published string `json:"published"`
	Href      string `json:"href"`
	Image     string `json:"image,omitempty"`
	Read      bool   `json:"read"`
	Starred   bool   `json:"starred"`
}

type searchResponseJSON struct {
	Query   string          `json:"q"`
	Count   int             `json:"count"`
	Results []searchHitJSON `json:"results"`
}

// handleAPISearch alimenta el desplegable de resultados instantáneos.
func (s *Server) handleAPISearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 120 {
		q = truncateRunes(q, 120)
	}
	limit := 12
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= searchMaxResults {
			limit = n
		}
	}
	resp := searchResponseJSON{Query: q, Results: []searchHitJSON{}}
	if len([]rune(q)) >= searchMinQuery && s.cfg.FreshRSS.Configured() && s.src != nil {
		views := s.searchNotes(r.Context(), q)
		if len(views) > limit {
			views = views[:limit]
		}
		for _, v := range views {
			resp.Results = append(resp.Results, searchHitJSON{
				Key:       v.Key,
				Title:     v.Title,
				Feed:      v.Feed,
				Excerpt:   truncateRunes(v.Excerpt, 110),
				Time:      humanSince(v.Published),
				Published: v.Published.Format(time.RFC3339),
				Href:      "/a/" + v.Key,
				Image:     v.ImageCard,
				Read:      v.Read,
				Starred:   v.Starred,
			})
		}
		resp.Count = len(resp.Results)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}
