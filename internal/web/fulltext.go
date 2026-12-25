package web

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	xhtml "golang.org/x/net/html"
)

const (
	fullTextMinCurrent = 1400 // si el feed ya trae más que esto, no se busca
	fullTextMinExtra   = 150  // mejora mínima para reemplazar el contenido
	fullTextMaxBytes   = 3 << 20
	fullTextMaxChars   = 20000
	fullTextTTL        = 30 * time.Minute
	fullTextCacheMax   = 200
)

type fullTextEntry struct {
	html string
	at   time.Time
}

var (
	fullTextMu    sync.Mutex
	fullTextCache = map[string]fullTextEntry{}
	fullTextHTTP  = &http.Client{Timeout: 7 * time.Second}
)

// fetchFullText trae la nota original y extrae los párrafos principales.
// Es una lectura heurística (sin JS): contenedor article/main/div con más
// texto en <p> y limpieza de scripts/nav/footer.
func fetchFullText(ctx context.Context, link string) string {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	now := time.Now()
	fullTextMu.Lock()
	if e, ok := fullTextCache[link]; ok && now.Sub(e.at) < fullTextTTL {
		fullTextMu.Unlock()
		return e.html
	}
	fullTextMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; RSSurrection/1.0; +https://rss.solisjavier.com.ar)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := fullTextHTTP.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml") {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, fullTextMaxBytes))
	if err != nil || len(body) == 0 {
		return ""
	}
	doc, err := xhtml.Parse(strings.NewReader(string(body)))
	if err != nil {
		return ""
	}
	out := extractParagraphs(doc)
	if out != "" {
		fullTextMu.Lock()
		if len(fullTextCache) >= fullTextCacheMax {
			fullTextCache = map[string]fullTextEntry{}
		}
		fullTextCache[link] = fullTextEntry{html: out, at: now}
		fullTextMu.Unlock()
	}
	return out
}

func skipNode(n *xhtml.Node) bool {
	if n.Type != xhtml.ElementNode {
		return false
	}
	switch n.Data {
	case "script", "style", "noscript", "nav", "footer", "aside", "form", "svg", "template", "iframe":
		return true
	}
	return false
}

func nodeText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(x *xhtml.Node) {
		if skipNode(x) {
			return
		}
		if x.Type == xhtml.TextNode {
			b.WriteString(x.Data)
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func paragraphScore(n *xhtml.Node) (score int, pCount int) {
	var walk func(*xhtml.Node)
	walk = func(x *xhtml.Node) {
		if skipNode(x) {
			return
		}
		if x.Type == xhtml.ElementNode && (x.Data == "p" || x.Data == "h2" || x.Data == "h3" || x.Data == "blockquote") {
			t := nodeText(x)
			if len(t) >= 35 {
				score += len(t)
				pCount++
			}
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return
}

// extractParagraphs busca el mejor contenedor y devuelve HTML simple con sus
// párrafos, saneado (sólo texto escapado).
func extractParagraphs(doc *xhtml.Node) string {
	var best *xhtml.Node
	bestScore := 0
	var findBest func(*xhtml.Node)
	findBest = func(n *xhtml.Node) {
		if skipNode(n) {
			return
		}
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "article", "main", "div", "section", "body":
				if sc, pc := paragraphScore(n); pc >= 2 && sc > bestScore {
					bestScore = sc
					best = n
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			findBest(c)
		}
	}
	findBest(doc)
	if best == nil || bestScore < 200 {
		return ""
	}
	var b strings.Builder
	total := 0
	appendNode := func(n *xhtml.Node) {
		t := nodeText(n)
		if len(t) < 35 {
			return
		}
		if total+len(t) > fullTextMaxChars {
			return
		}
		esc := html.EscapeString(t)
		switch n.Data {
		case "h2":
			b.WriteString("<h2>" + esc + "</h2>\n")
		case "h3":
			b.WriteString("<h3>" + esc + "</h3>\n")
		case "blockquote":
			b.WriteString("<blockquote>" + esc + "</blockquote>\n")
		default:
			b.WriteString("<p>" + esc + "</p>\n")
		}
		total += len(t)
	}
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if skipNode(n) {
			return
		}
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "p", "h2", "h3", "blockquote":
				appendNode(n)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(best)
	if total < 200 {
		return ""
	}
	return strings.TrimSpace(b.String())
}

func fullTextDebug(link, out string) string {
	return fmt.Sprintf("fulltext %s -> %d chars", link, len(out))
}
