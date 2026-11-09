package discover

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/ldgnu/rssurrection/internal/media"
)

const (
	maxPageBytes  = 512 << 10
	fetchTimeout  = 12 * time.Second
	maxCandidates = 6
)

// commonPaths are the usual places a feed lives when the page has no
// <link rel="alternate">.
var commonPaths = []string{"/feed", "/rss", "/rss.xml", "/feed.xml", "/atom.xml", "/index.xml", "/feed/"}

// Site finds the feeds published by one site. It only talks to public
// addresses: the client comes from internal/media, which blocks private IPs.
func Site(ctx context.Context, rawURL string) ([]Feed, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("empty url")
	}
	if !strings.Contains(rawURL, "://") {
		rawURL = "https://" + rawURL
	}
	base, err := url.Parse(rawURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("invalid url")
	}

	// Mismo cliente con guarda de IPs privadas que usa el proxy de imágenes.
	client := media.GuardedClient()
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	found := []Feed{}
	if page, err := fetch(ctx, client, base.String()); err == nil {
		found = append(found, parseAlternates(page, base)...)
	}
	if len(found) == 0 {
		found = append(found, probe(ctx, client, base)...)
	}
	return dedupe(found), nil
}

func fetch(ctx context.Context, client *http.Client, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RSSurrection/0.1 (+https://github.com/ldgnu/rssurrection)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("upstream status")
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
}

// parseAlternates reads <link rel="alternate" type="application/rss+xml"> and
// the atom equivalent.
func parseAlternates(page []byte, base *url.URL) []Feed {
	z := html.NewTokenizer(strings.NewReader(string(page)))
	var out []Feed
	for {
		if z.Next() == html.ErrorToken {
			return out
		}
		tok := z.Token()
		if tok.Data != "link" {
			continue
		}
		var rel, typ, href, title string
		for _, a := range tok.Attr {
			switch strings.ToLower(a.Key) {
			case "rel":
				rel = strings.ToLower(strings.TrimSpace(a.Val))
			case "type":
				typ = strings.ToLower(strings.TrimSpace(a.Val))
			case "href":
				href = strings.TrimSpace(a.Val)
			case "title":
				title = strings.TrimSpace(a.Val)
			}
		}
		if rel != "alternate" || href == "" {
			continue
		}
		if typ != "application/rss+xml" && typ != "application/atom+xml" && typ != "application/feed+json" {
			continue
		}
		abs := resolve(href, base)
		if abs == "" {
			continue
		}
		name := title
		if name == "" {
			name = strings.TrimPrefix(base.Host, "www.")
		}
		out = append(out, Feed{Name: name, URL: abs, Category: "Sitio", Origin: "sitio"})
	}
}

// probe tries the usual feed paths when the page does not advertise one.
func probe(ctx context.Context, client *http.Client, base *url.URL) []Feed {
	var out []Feed
	for _, p := range commonPaths {
		u := *base
		u.Path = p
		u.RawQuery = ""
		body, err := fetch(ctx, client, u.String())
		if err != nil {
			continue
		}
		if looksLikeFeed(body) {
			out = append(out, Feed{
				Name:     strings.TrimPrefix(base.Host, "www.") + p,
				URL:      u.String(),
				Category: "Sitio",
				Origin:   "sitio",
			})
			if len(out) >= 2 {
				break
			}
		}
	}
	return out
}

func looksLikeFeed(body []byte) bool {
	head := strings.ToLower(string(body[:min(len(body), 512)]))
	return strings.Contains(head, "<rss") || strings.Contains(head, "<feed") ||
		strings.Contains(head, "<rdf:rdf") || strings.Contains(head, "<?xml")
}

func resolve(href string, base *url.URL) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(u)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

func dedupe(feeds []Feed) []Feed {
	seen := map[string]bool{}
	out := make([]Feed, 0, len(feeds))
	for _, f := range feeds {
		if seen[f.URL] {
			continue
		}
		seen[f.URL] = true
		out = append(out, f)
		if len(out) == maxCandidates {
			break
		}
	}
	return out
}
