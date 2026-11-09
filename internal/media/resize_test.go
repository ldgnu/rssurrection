package media

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func pngFixture(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// Noise so PNG cannot compress it: the fixture has to behave like
			// a photo, not like a smooth gradient.
			n := uint32(x*2654435761+y*40503) >> 8
			img.Set(x, y, color.RGBA{R: uint8(n), G: uint8(n >> 3), B: uint8(n >> 5), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func TestResizeScalesDown(t *testing.T) {
	src := pngFixture(t, 1200, 800)
	out, ctype, ok := resize(src, 640)
	if !ok {
		t.Fatal("expected the image to be resized")
	}
	if ctype != "image/jpeg" {
		t.Fatalf("ctype = %q, want image/jpeg", ctype)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode resized: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("format = %q, want jpeg", format)
	}
	if cfg.Width != 640 {
		t.Fatalf("width = %d, want 640", cfg.Width)
	}
	if cfg.Height != 427 && cfg.Height != 426 {
		t.Fatalf("height = %d, want ~427", cfg.Height)
	}
	if len(out) >= len(src) {
		t.Fatalf("resized image is not smaller (%d >= %d)", len(out), len(src))
	}
}

func TestResizeDoesNotUpscale(t *testing.T) {
	src := pngFixture(t, 300, 200)
	if _, _, ok := resize(src, 640); ok {
		t.Fatal("a narrow image must not be upscaled")
	}
}

func TestResizeRejectsGarbage(t *testing.T) {
	if _, _, ok := resize([]byte("not an image"), 640); ok {
		t.Fatal("garbage must not resize")
	}
	if _, _, ok := resize(pngFixture(t, 100, 100), 9999); ok {
		t.Fatal("widths above the cap must be rejected")
	}
}

func TestImageURLWidthOnlyAcceptsSignedWidths(t *testing.T) {
	p := New("secret")
	raw := "https://example.com/a.jpg"

	u := p.ImageURLWidth(raw, 640)
	if !bytes.Contains([]byte(u), []byte("w=640")) {
		t.Fatalf("url %q does not carry the width", u)
	}
	// A width that is not in the allow list falls back to the original.
	if got := p.ImageURLWidth(raw, 999); bytes.Contains([]byte(got), []byte("w=")) {
		t.Fatalf("unsupported width should fall back: %q", got)
	}
}

func TestHandleImageRejectsTamperedWidth(t *testing.T) {
	p := New("secret")
	raw := "https://example.com/a.jpg"
	url := p.ImageURLWidth(raw, 640)
	// Change the width but keep the signature.
	tampered := bytes.Replace([]byte(url), []byte("w=640"), []byte("w=320"), 1)
	req := httptest.NewRequest(http.MethodGet, string(tampered), nil)
	rec := httptest.NewRecorder()
	p.HandleImage(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
