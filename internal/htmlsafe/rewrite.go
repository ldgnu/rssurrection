package htmlsafe

import (
	"strings"

	"golang.org/x/net/html"
)

// RewriteImageSrc runs mapSrc over the src of every <img> in a fragment. It is
// how the reader sends third-party images through the proxying endpoint
// instead of letting the browser hit the origin (the CSP forbids it anyway).
func RewriteImageSrc(fragment string, mapSrc func(string) string) string {
	if mapSrc == nil || fragment == "" {
		return fragment
	}
	// A fragment parsed alone has no <html>/<body>; parsing the wrapped
	// document keeps the tree predictable and lets us return the body.
	doc, err := html.Parse(strings.NewReader("<!doctype html><html><body>" + fragment + "</body></html>"))
	if err != nil {
		return fragment
	}
	body := findBody(doc)
	if body == nil {
		return fragment
	}
	rewriteImages(body, mapSrc)

	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&b, c); err != nil {
			return fragment
		}
	}
	return b.String()
}

func findBody(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Data == "body" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findBody(c); found != nil {
			return found
		}
	}
	return nil
}

func rewriteImages(n *html.Node, mapSrc func(string) string) {
	if n.Type == html.ElementNode && n.Data == "img" {
		for i, a := range n.Attr {
			if !strings.EqualFold(a.Key, "src") && !strings.EqualFold(a.Key, "data-src") {
				continue
			}
			src := strings.TrimSpace(a.Val)
			if src == "" {
				continue
			}
			if mapped := mapSrc(src); mapped != "" {
				n.Attr[i].Val = mapped
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		rewriteImages(c, mapSrc)
	}
}
