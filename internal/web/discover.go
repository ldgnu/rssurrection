package web

import (
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/ldgnu/rssurrection/internal/discover"
)

type feedView struct {
	discover.Feed
	Host string
}

type discoverGroup struct {
	Category string
	Feeds    []feedView
}

type discoverData struct {
	pageData
	Query        string
	Groups       []discoverGroup
	SiteFeeds    []feedView
	SiteHost     string
	SiteError    string
	TopicFeeds   []feedView
	Notice       string
	NoticeBad    bool
	CatalogCount int
}

func viewOf(f discover.Feed) feedView {
	u, err := url.Parse(f.URL)
	host := ""
	if err == nil {
		host = strings.TrimPrefix(u.Host, "www.")
	}
	return feedView{Feed: f, Host: host}
}

func viewsOf(feeds []discover.Feed) []feedView {
	out := make([]feedView, 0, len(feeds))
	for _, f := range feeds {
		out = append(out, viewOf(f))
	}
	return out
}

func groupFeeds(feeds []discover.Feed) []discoverGroup {
	order := []string{}
	byCat := map[string][]feedView{}
	for _, f := range feeds {
		cat := f.Category
		if cat == "" {
			cat = "Otros"
		}
		if _, ok := byCat[cat]; !ok {
			order = append(order, cat)
		}
		byCat[cat] = append(byCat[cat], viewOf(f))
	}
	sort.Strings(order)
	out := make([]discoverGroup, 0, len(order))
	for _, cat := range order {
		out = append(out, discoverGroup{Category: cat, Feeds: byCat[cat]})
	}
	return out
}

// looksLikeSite tells a pasted address from a search phrase.
func looksLikeSite(q string) bool {
	if strings.Contains(q, "://") {
		return true
	}
	if strings.ContainsAny(q, " \t") {
		return false
	}
	return strings.Contains(q, ".") && !strings.HasSuffix(q, ".")
}

func (s *Server) handleDiscover(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 200 {
		q = string([]rune(q)[:200])
	}
	data := discoverData{pageData: s.baseData("Buscar fuentes", "descubrir")}
	data.Query = q
	data.CatalogCount = len(discover.Search(""))
	data.Categories = s.categories(r.Context())
	data.HasRegional = s.regional != nil && s.regional.Configured()
	data.CategoryCounts, data.UnreadTotal, data.UnreadKnown = s.unreadFor(r.Context())

	switch {
	case r.URL.Query().Get("ok") == "add":
		data.Notice = "Feed agregado. Ya podés leerlo en la portada."
	case r.URL.Query().Get("error") != "":
		data.Notice = "No se pudo agregar el feed. Revisá la URL o probá de nuevo."
		data.NoticeBad = true
	}

	switch {
	case q != "" && looksLikeSite(q):
		feeds, err := discover.Site(r.Context(), q)
		if err != nil {
			data.SiteError = "No pude abrir ese sitio. Fijate que la dirección esté bien."
		} else if len(feeds) == 0 {
			data.SiteError = "El sitio no publica un feed visible. Probá con su dirección sin www."
		}
		data.SiteHost = q
		data.SiteFeeds = viewsOf(feeds)
	case q != "":
		data.TopicFeeds = viewsOf(discover.TopicFeeds(q))
		data.Groups = groupFeeds(discover.Search(q))
	default:
		data.Groups = groupFeeds(discover.Search(""))
	}

	s.render(w, r, http.StatusOK, "descubrir", data)
}
