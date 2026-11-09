package htmlsafe

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// DropImage removes the first <img> that points at src, along with the <a> or
// <figure> wrapper left holding nothing else. Feeds usually repeat the cover
// image at the top of the body; the reader already shows it as the hero.
func DropImage(fragment, src string) string {
	target := normalizeImageURL(src)
	if target == "" || fragment == "" {
		return fragment
	}
	doc, err := html.Parse(strings.NewReader("<!doctype html><html><body>" + fragment + "</body></html>"))
	if err != nil {
		return fragment
	}
	body := findBody(doc)
	if body == nil {
		return fragment
	}
	if img := firstImage(body, target); img != nil {
		removeImage(img)
	}

	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return fragment
		}
	}
	return b.String()
}

func firstImage(n *html.Node, target string) *html.Node {
	if n.Type == html.ElementNode && n.Data == "img" {
		for _, a := range n.Attr {
			if strings.EqualFold(a.Key, "src") && normalizeImageURL(a.Val) == target {
				return n
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := firstImage(c, target); found != nil {
			return found
		}
	}
	return nil
}

// removeImage drops the image and the wrappers it leaves empty.
func removeImage(img *html.Node) {
	holder := img
	parent := img.Parent
	if parent != nil && parent.Type == html.ElementNode && parent.Data == "a" && onlyChild(parent, img) {
		holder = parent
		parent = parent.Parent
	}
	if parent != nil && parent.Type == html.ElementNode && parent.Data == "figure" && onlyChild(parent, holder) {
		holder = parent
	}
	if holder.Parent != nil {
		holder.Parent.RemoveChild(holder)
	}
}

func onlyChild(parent, child *html.Node) bool {
	for c := parent.FirstChild; c != nil; c = c.NextSibling {
		if c == child {
			continue
		}
		if c.Type == html.TextNode && strings.TrimSpace(c.Data) == "" {
			continue
		}
		return false
	}
	return true
}

// normalizeImageURL compares images ignoring the query and the fragment, so a
// resized or cache-busted copy still counts as the same picture.
func normalizeImageURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	return u.String()
}
