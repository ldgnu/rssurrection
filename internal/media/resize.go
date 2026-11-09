package media

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"

	xdraw "golang.org/x/image/draw"
)

const (
	// maxPixels caps decoded images. A 6000x6000 photo is already 36 MP:
	// beyond this the decode cost is not worth it for a thumbnail.
	maxPixels = 36 << 20
	// jpegQuality is the target for every resized cover.
	jpegQuality = 78
	// maxResizeWidth is the widest we ever serve.
	maxResizeWidth = 1600
)

var errNotAnImage = errors.New("media: cannot decode image")

// allowedWidths are the only widths the proxy will render. A fixed set keeps
// the cache warm and stops a crafted URL from making the server decode at
// arbitrary sizes.
var allowedWidths = map[int]bool{
	320: true, 480: true, 640: true, 800: true, 1000: true, 1200: true, 1600: true,
}

func normalizeWidth(w int) int {
	if allowedWidths[w] {
		return w
	}
	return 0
}

// resize decodes the image and scales it to the requested width. It never
// upscales: when the source is already narrow enough, ok is false and the
// caller serves the original bytes untouched.
func resize(data []byte, width int) (out []byte, ctype string, ok bool) {
	if width <= 0 || width > maxResizeWidth {
		return nil, "", false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, "", false
	}
	if cfg.Width <= width {
		return nil, "", false
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	sb := src.Bounds()
	height := int(float64(sb.Dy()) * float64(width) / float64(sb.Dx()))
	if height < 1 {
		height = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	// White under the image: PNG logos with transparency would turn black.
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, sb, draw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", false
	}
	return buf.Bytes(), "image/jpeg", true
}
