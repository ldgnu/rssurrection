package htmlsafe

import (
	"strings"
	"testing"
)

func TestRewrite(t *testing.T) {
	in := `<figure><a href="https://x/a.jpg"><img src="https://x/a.jpg" width="10"></a></figure><p>hola</p><img src="/rel.png">`
	out := RewriteImageSrc(in, func(s string) string { return "/img?u=" + s })
	if out == in {
		t.Fatal("no cambió nada")
	}
	if strings.Count(out, "/img?u=") != 2 {
		t.Fatalf("esperaba dos imágenes reescritas: %s", out)
	}
	if !strings.Contains(out, "hola") {
		t.Fatalf("perdió el texto: %s", out)
	}
}

func TestDropImageRemovesFigureAndLink(t *testing.T) {
	in := `<figure><a href="https://x/a.jpg"><img src="https://x/a.jpg"></a><figcaption>pie</figcaption></figure><img src="https://x/b.jpg"><p>texto</p>`
	out := DropImage(in, "https://x/a.jpg?w=1200")
	if strings.Contains(out, "a.jpg") {
		t.Fatalf("no sacó la portada: %s", out)
	}
	if !strings.Contains(out, "pie") || !strings.Contains(out, "b.jpg") || !strings.Contains(out, "texto") {
		t.Fatalf("sacó de más: %s", out)
	}
}
