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
	path        string
	entries     []searchEntry
	keys        map[string]bool
	ready       bool
	complete    bool // recorrió el reading-list entero al menos una vez
	cont        string
	busy        bool
	refreshedAt time.Time
	done        chan struct{}
}

type searchIndexFile struct {
	SavedAt  time.Time     `json:"savedAt"`
	Entries  []searchEntry `json:"entries"`
	Cont     string        `json:"cont,omitempty"`
	Complete bool          `json:"complete,omitempty"`
}

// searchWait es cuánto espera un request a que termine el refresco antes de
// responder con lo que ya hay en el índice (la primera pasada completa puede
// tardar decenas de segundos contra FreshRSS).
const searchWait = 2 * time.Second

// searchIndexPath vive al lado del STATE_PATH (mismo volumen /data).
var searchIndexPath = func() string {
	return filepath.Join(filepath.Dir(readLogPath()), "search-index.json")
}

func newSearchIndex() *searchIndex {
	idx := &searchIndex{path: searchIndexPath(), keys: make(map[string]bool)}
	idx.load()
	return idx
}

func (idx *searchIndex) load() {
	b, err := os.ReadFile(idx.path)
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
	idx.complete = f.Complete
	idx.cont = f.Cont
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

func (s *Server) saveSearchIndex(entries []searchEntry, savedAt time.Time, cont string, complete bool) {
	b, err := json.Marshal(searchIndexFile{SavedAt: savedAt, Entries: entries, Cont: cont, Complete: complete})
	if err != nil {
		return
	}
	if s.search == nil || s.search.path == "" {
		return
	}
	p := s.search.path
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

// buildSearchIndex recorre el reading-list de FreshRSS. Si el índice ya está
// completo (complete=true) corta apenas encuentra una nota conocida (refresh
// incremental, 1 página); si todavía no terminó la primera pasada, retoma
// desde el cursor guardado y sigue hasta el final.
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
	cont := idx.cont
	complete := idx.complete
	idx.mu.Unlock()

	hadEntries := len(existing) > 0
	collectAll := full || !complete || !hadEntries
	fresh := make([]searchEntry, 0, 64)
	seen := make(map[string]bool)
	restarted := false
	done := false    // recorrió hasta el final del reading-list
	aborted := false // corte por error o timeout: guardar cursor y seguir después

	// Cada pasada recorre hasta searchMaxPages páginas; si el archivo es más
	// grande, la siguiente pasada sigue con el mismo cursor (todo en background).
	for pass := 0; pass < 20 && !done && !aborted; pass++ {
		for page := 0; page < searchMaxPages; page++ {
			if ctx.Err() != nil {
				aborted = true
				break
			}
			pg, err := s.src.StreamContents(ctx, freshrss.StreamQuery{
				Stream:       freshrss.ReadingList(),
				Count:        searchPageSize,
				Continuation: cont,
			})
			if err != nil {
				s.log.Warn("search index fetch failed", "error", err, "resume", cont != "")
				// Cursor viejo que FreshRSS ya no acepta: reintentar una vez desde el tope.
				if cont != "" && !restarted {
					restarted = true
					cont = ""
					continue
				}
				aborted = true
				break
			}
			if len(pg.Items) == 0 {
				done = true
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
				fresh = append(fresh, entryFromArticle(a, htmlsafe.Text(a.ContentHTML)))
			}
			cont = pg.Continuation
			if cont == "" {
				done = true
				break
			}
			if hitKnown && !collectAll {
				done = true
				break
			}
		}
	}

	now := time.Now()
	if len(fresh) == 0 && hadEntries {
		idx.mu.Lock()
		idx.ready = true
		if done {
			idx.complete = true
			idx.cont = ""
		} else if !idx.complete {
			idx.cont = cont
		}
		idx.refreshedAt = now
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
	idx.mu.Lock()
	idx.entries, idx.keys, idx.ready, idx.refreshedAt = merged, keys, true, now
	if done {
		idx.cont = ""
		idx.complete = true
	} else if !idx.complete {
		idx.cont = cont
	}
	contOut, completeOut := idx.cont, idx.complete
	idx.mu.Unlock()
	s.saveSearchIndex(merged, now, contOut, completeOut)
}

// ensureSearchIndex devuelve true si hay índice para consultar. El refresco
// corre en segundo plano (un request cancelado no lo corta) y el request espera
// a lo sumo searchWait: con índice caliente es 1 página (~50 ms); la primera
// pasada completa tarda decenas de segundos y este request responde con lo que
// ya haya indexado (o vacío si todavía no hay nada).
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
		done, hasData := idx.done, idx.ready || len(idx.entries) > 0
		idx.mu.Unlock()
		if hasData {
			return true
		}
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(searchWait):
		}
		return idx.hasData()
	}
	idx.busy = true
	idx.done = make(chan struct{})
	done := idx.done
	full := !idx.ready
	idx.mu.Unlock()

	go func() {
		bctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		s.buildSearchIndex(bctx, full)
	}()

	select {
	case <-done:
	case <-ctx.Done():
	case <-time.After(searchWait):
	}
	return idx.hasData()
}

func (idx *searchIndex) hasData() bool {
	idx.mu.Lock()
	defer idx.mu.Unlock()
	return idx.ready || len(idx.entries) > 0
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
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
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
