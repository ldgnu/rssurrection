package web

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"html/template"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
	"github.com/ldgnu/rssurrection/internal/htmlsafe"
	"github.com/ldgnu/rssurrection/internal/regional"
)

const (
	homePageSize      = 30
	feedBatchSize     = 30
	tilesPerFlip      = 7
	excerptRunes      = 180
	maxArticleKeySize = 32
	catsTTL           = 10 * time.Minute
)

type articleView struct {
	Key         string
	Title       string
	Feed        string
	Published   time.Time
	Excerpt     string
	ImageURL    string
	ImageCard   string // same image, resized for a grid card
	ImageHero   string // same image, resized for the big cover
	Link        string
	Domain      string
	Read        bool
	Starred     bool
	Labels      []string
	AccentClass string // tile-a0 … tile-a7, used when there is no image
	OGImage     string // lazy og:image fallback, resolved by the server
	OGHero      string // same fallback, resolved at hero size
	External    bool   // opens the original site, not the reader
	Href        string
	NextKey     string // key of the following story in the stream
	ReadMinutes int    // rough reading time, article page only
	TextLen     int    // visible characters left after cleaning the body
	Priority    bool   // first cards load eagerly
	Lang        string // "en" when the source needs translation
}

type categoryView struct {
	Label string
	Slug  string
}

func (s *Server) imageURL(raw string) string {
	if s.media == nil || raw == "" {
		return ""
	}
	return s.media.ImageURL(raw)
}

func (s *Server) imageURLWidth(raw string, width int) string {
	if s.media == nil || raw == "" {
		return ""
	}
	return s.media.ImageURLWidth(raw, width)
}

func (s *Server) ogURL(raw string) string {
	if s.media == nil || raw == "" {
		return ""
	}
	return s.media.OpenGraphURL(raw)
}

func (s *Server) ogURLWidth(raw string, width int) string {
	if s.media == nil || raw == "" {
		return ""
	}
	return s.media.OpenGraphURLWidth(raw, width)
}

func (s *Server) buildArticles(items []freshrss.Item) []articleView {
	out := make([]articleView, 0, len(items))
	for _, it := range items {
		a := it.Article()
		if a.Key == "" {
			continue
		}
		v := articleView{
			Key:         a.Key,
			Title:       a.Title,
			Feed:        a.FeedTitle,
			Published:   a.Published,
			Excerpt:     trimLeadingTitle(a.Title, htmlsafe.Excerpt(a.ContentHTML, excerptRunes)),
			ImageURL:    a.ImageURL,
			Link:        a.Link,
			Read:        a.Read,
			Starred:     a.Starred,
			AccentClass: accentClass(a.FeedTitle),
		}
		if u, err := url.Parse(a.Link); err == nil {
			v.Domain = strings.TrimPrefix(u.Host, "www.")
		}
		img := resolveMediaURL(a.ImageURL, a.Link)
		v.ImageURL = s.imageURL(img)
		v.ImageCard = s.imageURLWidth(img, 800)
		v.ImageHero = s.imageURLWidth(img, 1440)
		if v.ImageURL == "" && a.Link != "" {
			v.OGImage = s.ogURLWidth(a.Link, 800)
			v.OGHero = s.ogURLWidth(a.Link, 1440)
		}
		if len(out) < 3 {
			v.Priority = true
		}
		out = append(out, v)
	}
	// Cada nota conoce la siguiente: el lector la ofrece al terminar, así se
	// sigue leyendo sin volver a la portada.
	for i := range out {
		if i+1 < len(out) && !out[i+1].External {
			out[i].NextKey = out[i+1].Key
		}
	}
	return out
}

var mesesES = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio",
	"agosto", "septiembre", "octubre", "noviembre", "diciembre"}

var diasES = [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}

// fechaLarga writes the date the way a newspaper masthead would.
func fechaLarga(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%s %d de %s", diasES[int(t.Weekday())], t.Day(), mesesES[int(t.Month())-1])
}

// shortFeed trims feed titles that carry a tagline after a separator
// ("LOSSLESS Music - lossless music download"), which would otherwise
// dominate every card.
func shortFeed(name string) string {
	s := strings.TrimSpace(name)
	for _, sep := range []string{" | ", " - ", " – ", " · "} {
		if i := strings.Index(s, sep); i > 2 {
			s = s[:i]
			break
		}
	}
	s = strings.TrimSpace(s)
	if len([]rune(s)) > 28 {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:27])) + "…"
	}
	return s
}

// accentClass derives a stable colour from the feed name.
func accentClass(seed string) string {
	sum := sha1.Sum([]byte(seed))
	n := int(sum[0]) % 8
	return "tile-a" + string(rune('0'+n))
}

// fibChunk groups articles for the Fibonacci mosaic: one tall story on the
// left and two smaller ones stacked on the right, so a page is three stories.
const fibPerPage = 3

func fibChunk(items []articleView) [][]articleView {
	if len(items) == 0 {
		return nil
	}
	var pages [][]articleView
	for i := 0; i < len(items); i += fibPerPage {
		end := min(i+fibPerPage, len(items))
		pages = append(pages, items[i:end])
	}
	return pages
}

func chunk(items []articleView, size int) [][]articleView {
	if len(items) == 0 {
		return nil
	}
	var pages [][]articleView
	for i := 0; i < len(items); i += size {
		end := min(i+size, len(items))
		pages = append(pages, items[i:end])
	}
	return pages
}

// categories returns folder labels, cached for a few minutes.
func (s *Server) categories(ctx context.Context) []categoryView {
	s.catsMu.Lock()
	if time.Since(s.catsAt) < catsTTL && s.catsSet {
		out := s.cats
		s.catsMu.Unlock()
		return out
	}
	s.catsMu.Unlock()

	if s.src == nil {
		return nil
	}
	tags, err := s.src.Tags(ctx)
	if err != nil {
		s.log.Warn("cannot load categories", "error", err)
		return nil
	}
	// El orden de las secciones es el de FreshRSS: suscripciones viene agrupada
	// por categoría en el orden que el usuario armó en la PC.
	var out []categoryView
	vistas := map[string]bool{}
	if subs, serr := s.src.Subscriptions(ctx); serr == nil {
		for _, sub := range subs {
			for _, c := range sub.Categories {
				label := strings.TrimSpace(c.Label)
				if label == "" || label == "Uncategorized" || vistas[label] {
					continue
				}
				vistas[label] = true
				out = append(out, categoryView{Label: label, Slug: categorySlug(label)})
			}
		}
	}
	// Las categorías sin feeds igual tienen que aparecer (recién creadas).
	for _, t := range tags {
		if t.Type != "folder" {
			continue
		}
		label, ok := freshrss.LabelFromTagID(t.ID)
		if !ok || label == "" || label == "Uncategorized" || vistas[label] {
			continue
		}
		vistas[label] = true
		out = append(out, categoryView{Label: label, Slug: categorySlug(label)})
	}
	s.catsMu.Lock()
	s.cats, s.catsAt, s.catsSet = out, time.Now(), true
	s.catsMu.Unlock()
	return out
}

// categoryNeighbours returns the previous/next category links for edge swipes.
func categoryNeighbours(cats []categoryView, label string) (prev, next string) {
	if len(cats) == 0 {
		return "", ""
	}
	if label == "" {
		return "", "/c/" + cats[0].Slug
	}
	for i, c := range cats {
		if c.Label != label {
			continue
		}
		prev = "/"
		if i > 0 {
			prev = "/c/" + cats[i-1].Slug
		}
		if i+1 < len(cats) {
			next = "/c/" + cats[i+1].Slug
		}
		return prev, next
	}
	return "", ""
}

func categorySlug(label string) string {
	sum := sha1.Sum([]byte(strings.ToLower(strings.TrimSpace(label))))
	return hex.EncodeToString(sum[:6])
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	s.renderFeed(w, r, freshrss.ReadingList(), "")
}

// buildRegionalCards turns public feed items into the same cards used for
// FreshRSS articles.
func (s *Server) buildRegionalCards(items []regional.Item) []articleView {
	out := make([]articleView, 0, len(items))
	for _, it := range items {
		out = append(out, articleView{
			Key:         "",
			Lang:        it.Lang,
			Title:       it.Title,
			Feed:        it.Source,
			Published:   it.Published,
			Excerpt:     it.Summary,
			ImageURL:    s.imageURL(it.ImageURL),
			Link:        it.Link,
			Href:        it.Link,
			External:    true,
			AccentClass: accentClass(it.Source),
		})
	}
	return out
}

func (s *Server) handleRegional(w http.ResponseWriter, r *http.Request) {
	if s.regional == nil || !s.regional.Configured() {
		s.notFound(w, r)
		return
	}
	items, err := s.regional.Items(r.Context())
	data := s.baseData("Regional", "home")
	data.Bare = true
	data.Stream = true
	data.Category = "Regional"
	data.CategorySlug = "regional"
	data.Mosaic = isMosaic(r)
	data.ToggleHref = viewHref("Regional", "regional", !data.Mosaic)
	data.Categories = s.categories(r.Context())
	data.HasRegional = true
	data.TranslateToggle = s.ai != nil
	if err != nil {
		data.DiagErr = "No se pudieron cargar los medios regionales."
		s.log.Warn("regional page failed", "error", err)
	}
	data.Articles = s.buildRegionalCards(items)
	data.Pages = fibChunk(data.Articles)
	s.render(w, r, http.StatusOK, "home", data)
}

func (s *Server) handleMenu(w http.ResponseWriter, r *http.Request) {
	data := s.baseData("Opciones", "home")
	data.Categories = s.categories(r.Context())
	data.Mosaic = isMosaic(r)
	data.ToggleHref = "/"
	if data.Mosaic {
		data.ToggleHref = "/?v=full"
	}
	if c := r.URL.Query().Get("cat"); c != "" {
		for _, cat := range data.Categories {
			if cat.Slug == c {
				data.Category = cat.Label
				break
			}
		}
	}
	s.render(w, r, http.StatusOK, "menu", data)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	data := s.baseData("Ajustes", "ajustes")
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
	data.Mosaic = isMosaic(r)
	data.ToggleHref = "/"
	if data.Mosaic {
		data.ToggleHref = "/?v=full"
	}
	data.AIEnabled = s.ai != nil
	if s.ai != nil {
		data.AIModel = s.ai.Model()
		s.sumMu.Lock()
		data.AIError = s.aiLastErr
		s.sumMu.Unlock()
	}
	if s.regional != nil {
		data.Regional = s.regional.Sources()
	}
	s.render(w, r, http.StatusOK, "ajustes", data)
}

func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request) {
	data := s.baseData("Categorías", "feeds")
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
	s.render(w, r, http.StatusOK, "categorias", data)
}

func (s *Server) handleSaved(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	tab := r.URL.Query().Get("tab")
	stream := freshrss.Starred()
	if tab == "leidos" {
		stream = freshrss.Read()
	}
	s.renderFeed(w, r, stream, "Guardados")
}

func (s *Server) handleCategory(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	slug := strings.TrimSpace(r.PathValue("slug"))
	var label string
	for _, c := range s.categories(r.Context()) {
		if c.Slug == slug {
			label = c.Label
			break
		}
	}
	if label == "" {
		s.notFound(w, r)
		return
	}
	stream, err := freshrss.LabelStream(label)
	if err != nil {
		s.notFound(w, r)
		return
	}
	s.renderFeed(w, r, stream, label)
}

func isMosaic(r *http.Request) bool {
	// La vista por defecto es una nota por pantalla; el mosaico se pide con
	// ?v=mosaic y el botón de la portada alterna entre las dos.
	return r.URL.Query().Get("v") == "mosaic"
}

func viewHref(label, slug string, mosaic bool) string {
	base := "/"
	if label != "" {
		base = "/c/" + slug
	}
	if mosaic {
		return base + "?v=mosaic"
	}
	return base
}

func (s *Server) renderFeed(w http.ResponseWriter, r *http.Request, stream freshrss.Stream, label string) {
	s.renderFeedAs(w, r, stream, label, "home")
}

// renderFeedAs is renderFeed with a choice of page template: the mobile app
// ("home") or the desktop reading room ("escritorio").
func (s *Server) renderFeedAs(w http.ResponseWriter, r *http.Request, stream freshrss.Stream, label, tpl string) {
	data := s.baseData(label, "home")
	data.Bare = true
	data.Stream = true
	data.Mosaic = isMosaic(r)
	data.Saved = label == "Guardados"
	if data.Saved {
		data.SavedTab = "despues"
		if r.URL.Query().Get("tab") == "leidos" {
			data.SavedTab = "leidos"
		}
		data.SavedDespuesHref = "/guardados"
		data.SavedLeidosHref = "/guardados?tab=leidos"
		if data.Mosaic {
			data.SavedDespuesHref = "/guardados?v=mosaic"
			data.SavedLeidosHref = "/guardados?tab=leidos&v=mosaic"
		}
		data.SavedCountStr = s.streamCountLabel(r.Context(), freshrss.Starred())
		data.ReadCountStr = readCountLabel()
	}
	data.AIEnabled = s.ai != nil
	if label == "" {
		data.Title = "Noticias"
	}
	data.Category = label
	data.CategorySlug = categorySlug(label)
	data.TranslateToggle = label == "Regional" && s.ai != nil

	onlyUnread := r.URL.Query().Get("unread") == "1"
	data.OnlyUnread = onlyUnread
	// La descarga del stream (la llamada más lenta a FreshRSS) va en paralelo
	// con secciones, diagnóstico y contadores; con caché caliente todo sale de
	// memoria en milisegundos.
	type feedFetch struct {
		page freshrss.StreamPage
		err  error
	}
	pageCh := make(chan feedFetch, 1)
	savedLeidos := data.Saved && data.SavedTab == "leidos"
	cont := r.URL.Query().Get("c")
	reqCtx := r.Context()
	go func() {
		var page freshrss.StreamPage
		var err error
		if savedLeidos {
			keys := readLogKeys()
			if len(keys) > 0 {
				var arts []freshrss.Article
				arts, err = s.src.Items(reqCtx, keys)
				if err == nil {
					items := make([]freshrss.Item, 0, len(arts))
					for _, a := range arts {
						items = append(items, a.Item())
					}
					page = freshrss.StreamPage{Items: items}
				}
			}
		} else {
			page, err = s.src.StreamContents(reqCtx, freshrss.StreamQuery{
				Stream:       stream,
				Count:        homePageSize,
				Continuation: cont,
				OnlyUnread:   onlyUnread,
			})
		}
		pageCh <- feedFetch{page: page, err: err}
	}()

	if d, derr := s.cachedDiag(reqCtx, false); derr == nil {
		data.Diag, data.HasDiag = d, true
	}
	data.Categories = s.categories(reqCtx)
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.PrevHref, data.NextHref = categoryNeighbours(data.Categories, label)
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(reqCtx)

	res := <-pageCh
	page, err := res.page, res.err
	if err != nil {
		data.DiagErr = friendlyError(err)
		data.DiagKind = freshrss.Kind(err)
		s.log.Warn("cannot load articles", "stream", stream.ID(), "kind", data.DiagKind, "error", err)
		s.render(w, r, http.StatusBadGateway, "home", data)
		return
	}
	data.Articles = s.buildArticles(page.Items)
	data.Pages = fibChunk(data.Articles)
	data.Next = page.Continuation
	if s.media != nil {
		urls := make([]string, 0, 12)
		for _, it := range page.Items {
			if a := it.Article(); a.ImageURL != "" {
				urls = append(urls, a.ImageURL)
			}
			if len(urls) == 12 {
				break
			}
		}
		if len(urls) > 0 {
			go s.media.Warm(urls)
		}
	}
	if s.ai != nil {
		keys := make([]string, 0, 3)
		for _, a := range data.Articles {
			if a.Key != "" {
				keys = append(keys, a.Key)
			}
			if len(keys) == 3 {
				break
			}
		}
		go s.warmSummaries(keys)
	}
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
	if tpl == "escritorio" {
		data.Articles = heroFirst(data.Articles)
		base := "/escritorio"
		if data.Saved {
			base = "/escritorio/guardados"
		}
		toggle := url.Values{}
		if label != "" {
			toggle.Set("cat", categorySlug(label))
		}
		if !onlyUnread {
			toggle.Set("unread", "1")
		}
		if enc := toggle.Encode(); enc != "" {
			data.UnreadHref = base + "?" + enc
		} else {
			data.UnreadHref = base
		}
		more := url.Values{}
		if page.Continuation != "" {
			more.Set("c", page.Continuation)
		}
		if label != "" {
			more.Set("cat", categorySlug(label))
		}
		if onlyUnread {
			more.Set("unread", "1")
		}
		data.MoreHref = base + "?" + more.Encode()
	}
	if data.Saved {
		if data.SavedTab == "leidos" {
			data.ToggleHref = "/guardados?tab=leidos"
			if data.Mosaic {
				data.ToggleHref = "/guardados?tab=leidos&v=mosaic"
			}
		} else {
			data.ToggleHref = "/guardados"
			if !data.Mosaic {
				data.ToggleHref = "/guardados?v=mosaic"
			}
		}
	} else {
		data.ToggleHref = viewHref(label, categorySlug(label), !data.Mosaic)
	}
	s.render(w, r, http.StatusOK, tpl, data)
}

// streamCountLabel cuenta items de un stream (hasta 200) sin traer cuerpos.
// Devuelve texto para el tab: "12" o "200+" si se topó con el tope.
func (s *Server) streamCountLabel(ctx context.Context, st freshrss.Stream) string {
	page, err := s.src.ItemIDs(ctx, freshrss.IDQuery{Stream: st, Count: 200})
	if err != nil {
		return ""
	}
	n := len(page.ItemRefs)
	if n >= 200 {
		return "200+"
	}
	return strconv.Itoa(n)
}

// compactCount keeps the dock badge short: 1240 reads "999+".
func compactCount(n int) string {
	if n > 999 {
		return "999+"
	}
	return strconv.Itoa(n)
}

// readingMinutes estimates how long the piece takes at a relaxed pace.
func readingMinutes(html string) int {
	words := len(strings.Fields(htmlsafe.Text(html)))
	if words == 0 {
		return 0
	}
	m := (words + 199) / 200
	if m < 1 {
		m = 1
	}
	if m > 60 {
		m = 60
	}
	return m
}

// textLength cuenta los caracteres visibles de un fragmento HTML. Sirve para
// distinguir una nota de verdad de un feed que sólo manda el titular.
func textLength(html string) int {
	return len([]rune(strings.TrimSpace(htmlsafe.Text(html))))
}

// isNumericKey guards the ?n= parameter: FreshRSS keys are all digits.
func isNumericKey(s string) bool {
	if s == "" || len(s) > 24 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// resolveMediaURL turns a relative image inside an article into an absolute
// one, using the article link as the base.
func resolveMediaURL(src, articleLink string) string {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(src, "data:") {
		return ""
	}
	u, err := url.Parse(src)
	if err != nil {
		return ""
	}
	if u.IsAbs() {
		if u.Scheme != "http" && u.Scheme != "https" {
			return ""
		}
		return u.String()
	}
	base, err := url.Parse(articleLink)
	if err != nil || base.Host == "" {
		return ""
	}
	return base.ResolveReference(u).String()
}

// trimLeadingTitle removes a repeated headline at the start of the excerpt.
// Some feeds (music releases, press wires) start the body with the title,
// and on the portada that reads as a stutter.
func trimLeadingTitle(title, excerpt string) string {
	t, e := strings.TrimSpace(title), strings.TrimSpace(excerpt)
	if t == "" || e == "" {
		return e
	}
	rt, re := []rune(t), []rune(e)
	if len(re) > len(rt) && strings.EqualFold(string(re[:len(rt)]), t) {
		return strings.TrimSpace(strings.TrimLeft(string(re[len(rt):]), ":–-—·| 	\n"))
	}
	return e
}

// heroFirst puts a story with a real photo at the top: the portada needs a
// hero image, and feed order alone often starts with a text-only release.
func heroFirst(items []articleView) []articleView {
	if len(items) < 2 {
		return items
	}
	pick := 0
	for i, a := range items {
		if a.ImageURL != "" && len([]rune(a.Title)) >= 24 {
			pick = i
			break
		}
	}
	if pick == 0 {
		return items
	}
	out := make([]articleView, 0, len(items))
	out = append(out, items[pick])
	out = append(out, items[:pick]...)
	out = append(out, items[pick+1:]...)
	return out
}

// unreadByLabel maps category names to unread counters for the sidebar.
// unreadByLabel returns the per-category counters, kept for a few seconds:
// every page asks for them and FreshRSS doesn't need to be hit each time.
func (s *Server) unreadByLabel(ctx context.Context) (map[string]int, int) {
	s.unreadMu.Lock()
	fresh := time.Since(s.unreadAt) < unreadTTL && s.unreadCounts != nil
	counts, total := s.unreadCounts, s.unreadTotal
	s.unreadMu.Unlock()
	if fresh {
		out := make(map[string]int, len(counts))
		for k, v := range counts {
			out[k] = v
		}
		return out, total
	}

	out, total := s.fetchUnread(ctx)
	if out == nil {
		return map[string]int{}, 0
	}
	s.unreadMu.Lock()
	s.unreadCounts, s.unreadTotal, s.unreadAt = out, total, time.Now()
	s.unreadMu.Unlock()
	copyOf := make(map[string]int, len(out))
	for k, v := range out {
		copyOf[k] = v
	}
	return copyOf, total
}

// unreadFor envuelve unreadByLabel y marca UnreadKnown para que el layout
// publique data-unread (badge de la PWA).
func (s *Server) unreadFor(ctx context.Context) (map[string]int, int, bool) {
	counts, total := s.unreadByLabel(ctx)
	return counts, total, true
}

const unreadTTL = 45 * time.Second

// handleRandom abre una nota sin leer cualquiera: es el atajo "Aleatoria"
// del manifest de la PWA. Si no hay nada sin leer o FreshRSS falla, cae a
// la portada filtrada por no leídos.
func (s *Server) handleRandom(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	page, err := s.src.ItemIDs(r.Context(), freshrss.IDQuery{
		Stream:     freshrss.ReadingList(),
		Count:      100,
		OnlyUnread: true,
	})
	if err != nil {
		s.log.Warn("cannot pick random unread", "error", err)
		http.Redirect(w, r, "/?unread=1", http.StatusSeeOther)
		return
	}
	keys := page.Keys()
	if len(keys) == 0 {
		http.Redirect(w, r, "/?unread=1", http.StatusSeeOther)
		return
	}
	key := keys[rand.IntN(len(keys))]
	http.Redirect(w, r, "/a/"+key, http.StatusSeeOther)
}

func (s *Server) fetchUnread(ctx context.Context) (map[string]int, int) {
	out := make(map[string]int)
	if s.src == nil {
		return nil, 0
	}
	uc, err := s.src.UnreadCounts(ctx)
	if err != nil {
		s.log.Warn("cannot load unread counters", "error", err)
		return nil, 0
	}
	for _, e := range uc.Entries {
		if !strings.HasPrefix(e.ID, "user/-/label/") {
			continue
		}
		label, uerr := url.PathUnescape(strings.TrimPrefix(e.ID, "user/-/label/"))
		if uerr != nil || label == "" {
			continue
		}
		out[label] = e.Count
	}
	return out, uc.TotalUnread()
}

// handleDesktop renders the browser-first layout: sidebar, portada and grilla.
func (s *Server) handleDesktop(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	label := ""
	if slug := strings.TrimSpace(r.URL.Query().Get("cat")); slug != "" {
		for _, c := range s.categories(r.Context()) {
			if c.Slug == slug {
				label = c.Label
				break
			}
		}
		if label == "" {
			s.notFound(w, r)
			return
		}
	}
	stream := freshrss.ReadingList()
	if label != "" {
		st, err := freshrss.LabelStream(label)
		if err != nil {
			s.notFound(w, r)
			return
		}
		stream = st
	}
	s.renderFeedAs(w, r, stream, label, "escritorio")
}

func (s *Server) handleDesktopSaved(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	s.renderFeedAs(w, r, freshrss.Starred(), "Guardados", "escritorio")
}

// handleFeed returns the next batch of story cards as an HTML fragment.
func (s *Server) handleFeed(w http.ResponseWriter, r *http.Request) {
	mosaic := r.URL.Query().Get("v") != "full"
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	stream := freshrss.ReadingList()
	if r.URL.Query().Get("saved") == "1" {
		stream = freshrss.Starred()
	} else if slug := strings.TrimSpace(r.URL.Query().Get("cat")); slug != "" {
		var label string
		for _, c := range s.categories(r.Context()) {
			if c.Slug == slug {
				label = c.Label
				break
			}
		}
		if label == "" {
			http.Error(w, "unknown category", http.StatusNotFound)
			return
		}
		st, err := freshrss.LabelStream(label)
		if err != nil {
			http.Error(w, "unknown category", http.StatusNotFound)
			return
		}
		stream = st
	}

	page, err := s.src.StreamContents(r.Context(), freshrss.StreamQuery{
		Stream:       stream,
		Count:        feedBatchSize,
		Continuation: r.URL.Query().Get("c"),
	})
	if err != nil {
		s.log.Warn("feed fragment failed", "kind", freshrss.Kind(err), "error", err)
		http.Error(w, "cannot load more", http.StatusBadGateway)
		return
	}

	t, ok := s.pages["home"]
	if !ok {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Next-Continuation", page.Continuation)
	arts := s.buildArticles(page.Items)
	if mosaic {
		if err := t.ExecuteTemplate(w, "fib", pageData{Pages: fibChunk(arts)}); err != nil {
			s.log.Error("feed fragment render failed", "error", err)
		}
		return
	}
	if err := t.ExecuteTemplate(w, "cards", pageData{Articles: arts}); err != nil {
		s.log.Error("feed fragment render failed", "error", err)
	}
}

func (s *Server) handleArticle(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusServiceUnavailable, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	raw := strings.TrimSpace(r.PathValue("key"))
	if raw == "" || len(raw) > maxArticleKeySize {
		s.notFound(w, r)
		return
	}
	key, err := freshrss.ParseItemKey(raw)
	if err != nil {
		s.notFound(w, r)
		return
	}
	articles, err := s.src.Items(r.Context(), []string{key})
	if err != nil {
		data := s.baseData("Artículo", "home")
		data.DiagErr = friendlyError(err)
		data.DiagKind = freshrss.Kind(err)
		s.render(w, r, http.StatusBadGateway, "error", data)
		return
	}
	if len(articles) == 0 {
		s.notFound(w, r)
		return
	}
	a := articles[0]
	v := articleView{
		Key:       a.Key,
		Title:     a.Title,
		Feed:      a.FeedTitle,
		Published: a.Published,
		Link:      a.Link,
		Read:      a.Read,
		Starred:   a.Starred,
		Labels:    a.Categories,
		ImageURL:  s.imageURL(a.ImageURL),
		ImageCard: s.imageURLWidth(a.ImageURL, 800),
		ImageHero: s.imageURLWidth(a.ImageURL, 1440),
	}
	if v.ImageURL == "" && a.Link != "" {
		v.OGImage = s.ogURLWidth(a.Link, 800)
		v.OGHero = s.ogURLWidth(a.Link, 1440)
	}
	if u, perr := url.Parse(a.Link); perr == nil {
		v.Domain = strings.TrimPrefix(u.Host, "www.")
	}

	data := s.baseData(a.Title, "home")
	data.Bare = true
	data.BackHref = "/escritorio"
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
	data.AIEnabled = s.ai != nil
	data.FontSize = "1"
	if c, err := r.Cookie("rssr_font"); err == nil && (c.Value == "1" || c.Value == "2" || c.Value == "3") {
		data.FontSize = c.Value
	}
	switch r.URL.Query().Get("ok") {
	case "star":
		data.Notice = "Guardado en favoritos."
	case "read":
		data.Notice = "Estado de lectura actualizado."
	}
	if q := r.URL.Query().Get("error"); q != "" {
		data.Notice = "FreshRSS rechazó el cambio. Probá de nuevo."
	}
	data.Article = &v
	v.ReadMinutes = readingMinutes(a.ContentHTML)
	if n := strings.TrimSpace(r.URL.Query().Get("n")); isNumericKey(n) && n != a.Key {
		data.NextKey = n
	}
	body := a.ContentHTML
	// Los feeds suelen repetir la portada al principio del cuerpo: el lector
	// ya la muestra como hero, así que se saca de abajo.
	if hero := resolveMediaURL(a.ImageURL, v.Link); hero != "" {
		body = htmlsafe.RewriteImageSrc(body, func(src string) string {
			return resolveMediaURL(src, v.Link)
		})
		body = htmlsafe.DropImage(body, hero)
	}
	if s.media != nil {
		// Las fotos que vienen dentro del cuerpo también pasan por el proxy:
		// el CSP no deja que el navegador las pida al sitio original.
		body = htmlsafe.RewriteImageSrc(body, func(src string) string {
			return s.imageURL(resolveMediaURL(src, v.Link))
		})
	}
	data.Content = template.HTML(htmlsafe.Fragment(body))
	v.TextLen = textLength(string(data.Content))
	// Muchos feeds mandan sólo un resumen. Si quedó corto, traemos la nota
	// completa del sitio original y la mostramos acá mismo.
	if v.TextLen < fullTextMinCurrent && (strings.HasPrefix(v.Link, "http://") || strings.HasPrefix(v.Link, "https://")) {
		if full := fetchFullText(r.Context(), v.Link); textLength(full) > v.TextLen+fullTextMinExtra {
			data.Content = template.HTML(full)
			v.TextLen = textLength(full)
		}
	}
	if strings.TrimSpace(a.ContentHTML) == "" && v.TextLen < 200 {
		data.DiagErr = "FreshRSS no guardó contenido para este artículo. Abrí el original."
	}
	s.render(w, r, http.StatusOK, "article", data)
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	data := s.baseData("No encontrado", "home")
	data.DiagErr = "Esa página o ese artículo no existe."
	s.render(w, r, http.StatusNotFound, "error", data)
}
