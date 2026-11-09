// Package discover finds RSS feeds: a small curated catalogue plus on-demand
// autodiscovery for any site the user pastes, and feeds generated from a
// topic (Google News, Bing News).
package discover

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
)

// Feed is one subscription candidate.
type Feed struct {
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Origin   string   `json:"origin,omitempty"` // "catálogo", "sitio" o "tema"
}

//go:embed catalog.json
var catalogJSON []byte

var (
	once    sync.Once
	catalog []Feed
)

func load() []Feed {
	once.Do(func() {
		if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
			catalog = nil
		}
		for i := range catalog {
			catalog[i].Origin = "catálogo"
		}
	})
	return catalog
}

// Categories lists the catalogue sections in a stable order.
func Categories() []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range load() {
		if !seen[f.Category] {
			seen[f.Category] = true
			out = append(out, f.Category)
		}
	}
	sort.Strings(out)
	return out
}

// All returns the whole catalogue grouped by category.
func All() map[string][]Feed {
	out := map[string][]Feed{}
	for _, f := range load() {
		out[f.Category] = append(out[f.Category], f)
	}
	return out
}

// Search filters the catalogue by name, category, tag or host. An empty query
// returns everything.
func Search(query string) []Feed {
	q := normalize(query)
	if q == "" {
		return load()
	}
	words := strings.Fields(q)
	var out []Feed
	for _, f := range load() {
		hay := normalize(f.Name + " " + f.Category + " " + strings.Join(f.Tags, " ") + " " + hostOf(f.URL))
		all := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				all = false
				break
			}
		}
		if all {
			out = append(out, f)
		}
	}
	return out
}

// TopicFeeds builds ready-to-subscribe feeds for a topic using public search
// endpoints that already serve RSS.
func TopicFeeds(topic string) []Feed {
	t := strings.TrimSpace(topic)
	if len([]rune(t)) < 2 {
		return nil
	}
	esc := url.QueryEscape(t)
	return []Feed{
		{
			Name:     "Google News · " + t,
			URL:      "https://news.google.com/rss/search?q=" + esc + "&hl=es-419&gl=AR&ceid=AR:es-419",
			Category: "Tema",
			Tags:     []string{"google news"},
			Origin:   "tema",
		},
		{
			Name:     "Bing News · " + t,
			URL:      "https://www.bing.com/news/search?q=" + esc + "&format=RSS",
			Category: "Tema",
			Tags:     []string{"bing news"},
			Origin:   "tema",
		},
	}
}

// accentReplacer folds the accented letters that show up in Spanish and
// Portuguese names, so "tecnología" matches "tecnologia".
var accentReplacer = strings.NewReplacer(
	"á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n",
	"à", "a", "è", "e", "ì", "i", "ò", "o", "ù", "u", "ç", "c", "ã", "a", "õ", "o",
)

func normalize(s string) string {
	return accentReplacer.Replace(strings.ToLower(strings.TrimSpace(s)))
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return strings.TrimPrefix(u.Host, "www.")
}

// Label renders a feed for the UI ("Ars Technica · Tecnología").
func (f Feed) Label() string {
	if f.Category == "" {
		return f.Name
	}
	return fmt.Sprintf("%s · %s", f.Name, f.Category)
}
