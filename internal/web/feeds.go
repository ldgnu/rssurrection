package web

import (
	"fmt"
	"html"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

type feedRow struct {
	ID         string
	Title      string
	URL        string
	Category   string
	Unread     int
	Sort       string
	Grouped    bool
	Categories []categoryView
}

type feedsData struct {
	pageData
	Feeds      []feedRow
	Sort       string
	Groups     []feedGroup // sólo en el orden de FreshRSS
	Categorias []string
}

type feedGroup struct {
	Category string
	Feeds    []feedRow
}

func (s *Server) handleFeeds(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		s.render(w, r, http.StatusOK, "setup", s.baseData("Configuración pendiente", "home"))
		return
	}
	sortMode := r.URL.Query().Get("sort")
	if sortMode != "unread" && sortMode != "category" && sortMode != "name" {
		sortMode = "frss" // el orden que el usuario armó en FreshRSS
	}

	subs, err := s.src.Subscriptions(r.Context())
	data := feedsData{pageData: s.baseData("Feeds", "feeds"), Sort: sortMode}
	switch r.URL.Query().Get("ok") {
	case "import":
		n, _ := strconv.Atoi(r.URL.Query().Get("n"))
		fail, _ := strconv.Atoi(r.URL.Query().Get("fail"))
		if n == 1 {
			data.Notice = "1 feed agregado"
		} else {
			data.Notice = fmt.Sprintf("%d feeds agregados", n)
		}
		if fail > 0 {
			data.Notice += fmt.Sprintf("; %d no se pudieron leer", fail)
		}
	}
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())
	if err != nil {
		data.DiagErr = friendlyError(err)
		data.DiagKind = freshrss.Kind(err)
		s.renderFeeds(w, r, data)
		return
	}
	counts := map[string]int{}
	if uc, cerr := s.src.UnreadCounts(r.Context()); cerr == nil {
		for _, e := range uc.Entries {
			counts[e.ID] = e.Count
		}
	}

	for _, sub := range subs {
		row := feedRow{
			ID:     strings.TrimPrefix(sub.ID, "feed/"),
			Title:  sub.Title,
			URL:    sub.URL,
			Unread: counts[sub.ID],
		}
		if len(sub.Categories) > 0 {
			row.Category = sub.Categories[0].Label
		}
		row.Sort = sortMode
		row.Categories = data.Categories
		row.Grouped = sortMode == "frss"
		data.Feeds = append(data.Feeds, row)
	}

	switch sortMode {
	case "frss":
		// Tal cual viene de FreshRSS, agrupado por categoría y sin reordenar.
		actual := ""
		primera := true
		var grupo feedGroup
		for _, row := range data.Feeds {
			if primera || row.Category != actual {
				if len(grupo.Feeds) > 0 {
					data.Groups = append(data.Groups, grupo)
				}
				grupo = feedGroup{Category: row.Category}
				actual = row.Category
				primera = false
			}
			grupo.Feeds = append(grupo.Feeds, row)
		}
		if len(grupo.Feeds) > 0 {
			data.Groups = append(data.Groups, grupo)
		}
	case "unread":
		sort.SliceStable(data.Feeds, func(i, j int) bool {
			if data.Feeds[i].Unread != data.Feeds[j].Unread {
				return data.Feeds[i].Unread > data.Feeds[j].Unread
			}
			return strings.ToLower(data.Feeds[i].Title) < strings.ToLower(data.Feeds[j].Title)
		})
	case "category":
		sort.SliceStable(data.Feeds, func(i, j int) bool {
			if data.Feeds[i].Category != data.Feeds[j].Category {
				return strings.ToLower(data.Feeds[i].Category) < strings.ToLower(data.Feeds[j].Category)
			}
			return strings.ToLower(data.Feeds[i].Title) < strings.ToLower(data.Feeds[j].Title)
		})
	default:
		sort.SliceStable(data.Feeds, func(i, j int) bool {
			return strings.ToLower(data.Feeds[i].Title) < strings.ToLower(data.Feeds[j].Title)
		})
	}

	s.renderFeeds(w, r, data)
}

func (s *Server) handleRenameFeed(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	title := strings.TrimSpace(r.PostFormValue("title"))
	sortMode := r.PostFormValue("sort")
	if sortMode == "" {
		sortMode = "name"
	}
	if id == "" || title == "" {
		http.Redirect(w, r, "/feeds?sort="+sortMode+"&error=1", http.StatusSeeOther)
		return
	}
	if _, viene := r.PostForm["category"]; viene {
		if err := s.src.MoveFeed(r.Context(), id, r.PostFormValue("category")); err != nil {
			s.log.Warn("move feed failed", "kind", freshrss.Kind(err), "error", err)
		}
	}
	if err := s.src.RenameFeed(r.Context(), id, title); err != nil {
		s.log.Warn("rename feed failed", "kind", freshrss.Kind(err), "error", err)
		http.Redirect(w, r, "/feeds?sort="+sortMode+"&error=1", http.StatusSeeOther)
		return
	}
	s.invalidateTags()
	http.Redirect(w, r, "/feeds?sort="+sortMode+"&ok=1", http.StatusSeeOther)
}

// handleAddFeed subscribes to a new feed from the Feeds page (no JS needed).
func (s *Server) handleAddFeed(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	feedURL := strings.TrimSpace(r.PostFormValue("url"))
	next := safeNext(r.PostFormValue("next"), "/feeds")
	sep := "?"
	if strings.Contains(next, "?") {
		sep = "&"
	}
	if feedURL == "" {
		http.Redirect(w, r, next+sep+"error=url", http.StatusSeeOther)
		return
	}
	if err := s.src.QuickAdd(r.Context(), feedURL); err != nil {
		s.log.Warn("add feed failed", "kind", freshrss.Kind(err), "error", err)
		http.Redirect(w, r, next+sep+"error=add", http.StatusSeeOther)
		return
	}
	s.invalidateTags()
	http.Redirect(w, r, next+sep+"ok=add", http.StatusSeeOther)
}

// safeNext keeps redirects on this site.
func safeNext(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return fallback
	}
	return raw
}

// handleRemoveFeed unsubscribes a feed.
func (s *Server) handleRemoveFeed(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	if id == "" {
		http.Redirect(w, r, "/feeds?error=id", http.StatusSeeOther)
		return
	}
	if err := s.src.Unsubscribe(r.Context(), id); err != nil {
		s.log.Warn("remove feed failed", "kind", freshrss.Kind(err), "error", err)
		http.Redirect(w, r, "/feeds?error=remove", http.StatusSeeOther)
		return
	}
	s.invalidateTags()
	http.Redirect(w, r, "/feeds?ok=remove", http.StatusSeeOther)
}

func (s *Server) renderFeeds(w http.ResponseWriter, r *http.Request, data feedsData) {
	s.modeFor(r, &data.pageData)
	t, ok := s.pages["feeds"]
	if !ok {
		http.Error(w, "template missing", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	if err := t.ExecuteTemplate(w, "layout", data); err != nil {
		s.log.Error("render feeds failed", "error", err)
		http.Error(w, "error interno", http.StatusInternalServerError)
	}
}

func (s *Server) handleMoveFeed(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	category := strings.TrimSpace(r.PostFormValue("category"))
	sortMode := r.PostFormValue("sort")
	if sortMode == "" {
		sortMode = "name"
	}
	if id == "" {
		http.Redirect(w, r, "/feeds?sort="+sortMode+"&error=1", http.StatusSeeOther)
		return
	}
	if err := s.src.MoveFeed(r.Context(), id, category); err != nil {
		s.log.Warn("move feed failed", "kind", freshrss.Kind(err), "error", err)
		http.Redirect(w, r, "/feeds?sort="+sortMode+"&error=1", http.StatusSeeOther)
		return
	}
	s.invalidateTags()
	http.Redirect(w, r, "/feeds?sort="+sortMode+"&ok=move", http.StatusSeeOther)
}

// handleOPML exports the subscriptions as OPML 2.0, grouped by category, so the
// list can be backed up or moved to another reader.
func (s *Server) handleOPML(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Error(w, "freshrss not configured", http.StatusServiceUnavailable)
		return
	}
	subs, err := s.src.Subscriptions(r.Context())
	if err != nil {
		s.log.Warn("opml export failed", "kind", freshrss.Kind(err), "error", err)
		http.Error(w, "no se pudieron leer las suscripciones", http.StatusBadGateway)
		return
	}

	byCat := map[string][]freshrss.Subscription{}
	var cats []string
	for _, sub := range subs {
		cat := ""
		if len(sub.Categories) > 0 {
			cat = sub.Categories[0].Label
		}
		if _, ok := byCat[cat]; !ok {
			cats = append(cats, cat)
		}
		byCat[cat] = append(byCat[cat], sub)
	}
	sort.Slice(cats, func(i, j int) bool {
		if cats[i] == "" {
			return false
		}
		if cats[j] == "" {
			return true
		}
		return strings.ToLower(cats[i]) < strings.ToLower(cats[j])
	})

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<opml version="2.0">` + "\n  <head>\n")
	b.WriteString("    <title>RSSurrection</title>\n")
	b.WriteString("    <dateCreated>" + time.Now().UTC().Format(time.RFC1123Z) + "</dateCreated>\n")
	b.WriteString("  </head>\n  <body>\n")
	writeOutline := func(indent string, sub freshrss.Subscription) {
		fmt.Fprintf(&b, `%s<outline type="rss" text="%s" title="%s" xmlUrl="%s"`,
			indent, html.EscapeString(sub.Title), html.EscapeString(sub.Title), html.EscapeString(sub.URL))
		if sub.HTMLURL != "" {
			fmt.Fprintf(&b, ` htmlUrl="%s"`, html.EscapeString(sub.HTMLURL))
		}
		b.WriteString(" />\n")
	}
	for _, cat := range cats {
		if cat == "" {
			for _, sub := range byCat[cat] {
				writeOutline("    ", sub)
			}
			continue
		}
		fmt.Fprintf(&b, `    <outline text="%s" title="%s">`+"\n", html.EscapeString(cat), html.EscapeString(cat))
		for _, sub := range byCat[cat] {
			writeOutline("      ", sub)
		}
		b.WriteString("    </outline>\n")
	}
	b.WriteString("  </body>\n</opml>\n")

	w.Header().Set("Content-Type", "text/x-opml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="rssurrection-feeds.opml"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}
