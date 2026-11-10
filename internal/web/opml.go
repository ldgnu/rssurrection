package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

const (
	maxOPMLBytes = 2 << 20 // 2 MB
	maxOPMLFeeds = 300     // por archivo
	importTTL    = 20 * time.Minute
)

// opmlFeed es una suscripción leída de un OPML, con la categoría del outline
// que la contiene.
type opmlFeed struct {
	Title    string
	URL      string
	HTMLURL  string
	Category string
	Exists   bool
}

type opmlOutline struct {
	Text     string        `xml:"text,attr"`
	Title    string        `xml:"title,attr"`
	XMLURL   string        `xml:"xmlUrl,attr"`
	HTMLURL  string        `xml:"htmlUrl,attr"`
	Outlines []opmlOutline `xml:"outline"`
}

type opmlDocument struct {
	XMLName xml.Name `xml:"opml"`
	Body    struct {
		Outlines []opmlOutline `xml:"outline"`
	} `xml:"body"`
}

// parseOPML walks the outline tree and returns the feeds in order, keeping the
// name of the enclosing category.
func parseOPML(data []byte) ([]opmlFeed, error) {
	var doc opmlDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("el archivo no parece un OPML: %w", err)
	}
	var out []opmlFeed
	var walk func(nodes []opmlOutline, category string)
	walk = func(nodes []opmlOutline, category string) {
		for _, n := range nodes {
			if len(out) >= maxOPMLFeeds {
				return
			}
			name := strings.TrimSpace(n.Title)
			if name == "" {
				name = strings.TrimSpace(n.Text)
			}
			if u := strings.TrimSpace(n.XMLURL); u != "" {
				feed := opmlFeed{Title: name, URL: u, HTMLURL: strings.TrimSpace(n.HTMLURL), Category: category}
				if feed.Title == "" {
					feed.Title = feed.URL
				}
				if validFeedURL(feed.URL) {
					out = append(out, feed)
				}
				continue
			}
			next := category
			if name != "" {
				next = name
			}
			walk(n.Outlines, next)
		}
	}
	walk(doc.Body.Outlines, "")
	return out, nil
}

func validFeedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// normalizeFeedURL compara feeds ignorando mayúsculas, el puerto por defecto y
// la barra final.
func normalizeFeedURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Host = strings.TrimSuffix(u.Host, ":80")
	u.Host = strings.TrimSuffix(u.Host, ":443")
	p := strings.TrimSuffix(u.Path, "/")
	if p == "" {
		p = "/"
	}
	u.Path = p
	u.Fragment = ""
	return u.String()
}

type importJob struct {
	at    time.Time
	feeds []opmlFeed
}

func (s *Server) rememberImport(feeds []opmlFeed) string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	token := hex.EncodeToString(raw)

	s.importMu.Lock()
	defer s.importMu.Unlock()
	if s.imports == nil {
		s.imports = make(map[string]*importJob)
	}
	// limpiar vencidos
	for k, job := range s.imports {
		if time.Since(job.at) > importTTL {
			delete(s.imports, k)
		}
	}
	if len(s.imports) > 40 { // techo de memoria
		for k := range s.imports {
			delete(s.imports, k)
			break
		}
	}
	s.imports[token] = &importJob{at: time.Now(), feeds: feeds}
	return token
}

func (s *Server) takeImport(token string) ([]opmlFeed, bool) {
	s.importMu.Lock()
	defer s.importMu.Unlock()
	job, ok := s.imports[token]
	if !ok || time.Since(job.at) > importTTL {
		return nil, false
	}
	delete(s.imports, token)
	return job.feeds, true
}

type importData struct {
	feedsData
	Feeds   []opmlFeed
	Token   string
	Nuevos  int
	YaEstan int
	Maximo  int
}

// handleImportPage muestra el formulario de importación.
func (s *Server) handleImportPage(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	data := importData{feedsData: feedsData{pageData: s.baseData("Importar OPML", "feeds")}, Maximo: maxOPMLFeeds}
	s.render(w, r, http.StatusOK, "importar", data)
}

// handleImportUpload lee el archivo, lo compara con lo que ya hay y muestra la
// vista previa.
func (s *Server) handleImportUpload(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxOPMLBytes+4096)
	if err := r.ParseMultipartForm(maxOPMLBytes); err != nil {
		s.renderImportError(w, r, "No pude leer el archivo. Tiene que ser un OPML de menos de 2 MB.")
		return
	}
	file, _, err := r.FormFile("opml")
	if err != nil {
		s.renderImportError(w, r, "Falta el archivo OPML.")
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxOPMLBytes))
	if err != nil {
		s.renderImportError(w, r, "No pude leer el archivo.")
		return
	}
	feeds, err := parseOPML(raw)
	if err != nil {
		s.renderImportError(w, r, err.Error())
		return
	}
	if len(feeds) == 0 {
		s.renderImportError(w, r, "El OPML no tiene feeds adentro.")
		return
	}

	// marcar los que ya están suscriptos
	existentes := map[string]bool{}
	if subs, serr := s.src.Subscriptions(r.Context()); serr == nil {
		for _, sub := range subs {
			existentes[normalizeFeedURL(sub.URL)] = true
		}
	}
	nuevos, ya := 0, 0
	for i := range feeds {
		if existentes[normalizeFeedURL(feeds[i].URL)] {
			feeds[i].Exists = true
			ya++
		} else {
			nuevos++
		}
	}

	data := importData{
		feedsData: feedsData{pageData: s.baseData("Importar OPML", "feeds")},
		Feeds:     feeds,
		Token:     s.rememberImport(feeds),
		Nuevos:    nuevos,
		YaEstan:   ya,
		Maximo:    maxOPMLFeeds,
	}
	s.render(w, r, http.StatusOK, "importar", data)
}

func (s *Server) renderImportError(w http.ResponseWriter, r *http.Request, msg string) {
	data := importData{feedsData: feedsData{pageData: s.baseData("Importar OPML", "feeds")}, Maximo: maxOPMLFeeds}
	data.DiagErr = msg
	s.render(w, r, http.StatusOK, "importar", data)
}

// handleImportApply agrega los feeds elegidos y los deja en su categoría.
func (s *Server) handleImportApply(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.FreshRSS.Configured() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Redirect(w, r, "/feeds/import?error=1", http.StatusSeeOther)
		return
	}
	feeds, ok := s.takeImport(strings.TrimSpace(r.PostFormValue("token")))
	if !ok {
		http.Redirect(w, r, "/feeds/import?expiro=1", http.StatusSeeOther)
		return
	}

	pedidos := map[int]bool{}
	for _, v := range r.PostForm["pick"] {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < len(feeds) {
			pedidos[n] = true
		}
	}
	if len(pedidos) == 0 {
		http.Redirect(w, r, "/feeds/import?nada=1", http.StatusSeeOther)
		return
	}

	var elegidos []opmlFeed
	for i, f := range feeds {
		if pedidos[i] && !f.Exists {
			elegidos = append(elegidos, f)
		}
	}

	agregados, fallaron := 0, 0
	for _, f := range elegidos {
		if err := s.src.QuickAdd(r.Context(), f.URL); err != nil {
			s.log.Warn("opml import: feed rejected", "url", f.URL, "kind", freshrss.Kind(err))
			fallaron++
			continue
		}
		agregados++
	}

	// Una sola pasada por las suscripciones para ubicar los ids y moverlos a su
	// categoría.
	if agregados > 0 {
		if subs, err := s.src.Subscriptions(r.Context()); err == nil {
			porURL := make(map[string]string, len(subs))
			for _, sub := range subs {
				porURL[normalizeFeedURL(sub.URL)] = strings.TrimPrefix(sub.ID, "feed/")
			}
			for _, f := range elegidos {
				if f.Category == "" {
					continue
				}
				id := porURL[normalizeFeedURL(f.URL)]
				if id == "" {
					continue
				}
				if err := s.src.MoveFeed(r.Context(), id, f.Category); err != nil {
					s.log.Warn("opml import: move failed", "feed", id, "category", f.Category, "error", err)
				}
			}
		}
	}
	s.invalidateTags()

	q := url.Values{}
	q.Set("ok", "import")
	q.Set("n", strconv.Itoa(agregados))
	if fallaron > 0 {
		q.Set("fail", strconv.Itoa(fallaron))
	}
	http.Redirect(w, r, "/feeds?"+q.Encode(), http.StatusSeeOther)
}

// categoriasDelOPML lista las categorías presentes, para el resumen.
func categoriasDelOPML(feeds []opmlFeed) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range feeds {
		if f.Category == "" || seen[f.Category] {
			continue
		}
		seen[f.Category] = true
		out = append(out, f.Category)
	}
	sort.Strings(out)
	return out
}
