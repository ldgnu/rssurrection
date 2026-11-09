package htmlsafe

import "testing"

func TestRewrite(t *testing.T) {
	in := `<figure><a href="https://x/a.jpg"><img src="https://x/a.jpg" width="10"></a></figure><p>hola</p><img src="/rel.png">`
	out := RewriteImageSrc(in, func(s string) string { return "/img?u=" + s })
	t.Log(out)
	if out == in {
		t.Fatal("no cambió nada")
	}
}
