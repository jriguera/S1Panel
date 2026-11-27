package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"regexp"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

var (
	currentColor = regexp.MustCompile(`(?i)currentColor`)
	rootSVG      = regexp.MustCompile(`<svg\b[^>]*>`)
	sizeAttr     = regexp.MustCompile(`\s(width|height)\s*=\s*("[^"]*"|'[^']*')`)
)

func hexColor(c color.NRGBA) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// RenderSVG rasterises an icon to w×h, replacing currentColor with fill (upstream
// replaceRootSVGProperties sets width/height/fill on the root and swaps currentColor).
// The viewBox is stretched to the target size like a browser with explicit width/height.
func RenderSVG(data []byte, w, h int, fill color.NRGBA) (*image.RGBA, error) {
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("bad icon size %dx%d", w, h)
	}
	src := currentColor.ReplaceAll(data, []byte(hexColor(fill)))
	// upstream replaces the root width/height with the rect size; iconify sends
	// width="1em", which oksvg cannot resolve, so drop them and use the viewBox
	if loc := rootSVG.FindIndex(src); loc != nil {
		root := sizeAttr.ReplaceAll(src[loc[0]:loc[1]], nil)
		src = append(append(append([]byte{}, src[:loc[0]]...), root...), src[loc[1]:]...)
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(src), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	// iconify SVGs set fill on paths or inherit it from the root; oksvg defaults to
	// black for uncoloured paths, so recolour paths that have no explicit fill.
	for i := range icon.SVGPaths {
		p := &icon.SVGPaths[i]
		if p.GetFillColor() == color.Black || p.GetFillColor() == (color.NRGBA{0, 0, 0, 255}) {
			p.SetFillColor(fill)
		}
	}
	icon.SetTarget(0, 0, float64(w), float64(h))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	sc := rasterx.NewScannerGV(w, h, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, sc), 1)
	return img, nil
}
