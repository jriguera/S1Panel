package widgets

import (
	"errors"
	"image"
	"image/color"
	"strconv"
	"strings"
	"time"

	"s1panel/internal/icons"
	"s1panel/internal/render"
)

// iconCache rasterises icons once per (slug, size, colour).
type iconCache struct {
	env    Env
	imgs   map[string]*image.RGBA
	warned map[string]bool
}

func newIconCache(env Env) *iconCache {
	return &iconCache{env: env, imgs: map[string]*image.RGBA{}, warned: map[string]bool{}}
}

// get returns the icon image, or nil (pending, missing or broken; logged once).
func (ic *iconCache) get(slug string, w, h int, col color.NRGBA) *image.RGBA {
	if ic.env.Icons == nil || w <= 0 || h <= 0 {
		return nil
	}
	key := slug + "|" + strconv.Itoa(w) + "x" + strconv.Itoa(h) + "|" + hexKey(col)
	if img, ok := ic.imgs[key]; ok {
		return img
	}
	data, err := ic.env.Icons.Get(slug)
	if err != nil {
		if !errors.Is(err, icons.ErrPending) && !ic.warned[slug] {
			ic.warned[slug] = true
			ic.env.log().Warn("icon unavailable", "icon", slug, "err", err)
		}
		return nil
	}
	start := time.Now()
	img, err := render.RenderSVG(data, w, h, col)
	ic.env.log().Debug("icon rasterised", "icon", slug, "size", strconv.Itoa(w)+"x"+strconv.Itoa(h), "took", time.Since(start).Round(time.Microsecond))
	if err != nil {
		if !ic.warned[slug] {
			ic.warned[slug] = true
			ic.env.log().Warn("icon not renderable", "icon", slug, "err", err)
		}
		img = nil
	}
	ic.imgs[key] = img
	return img
}

func hexKey(c color.NRGBA) string {
	return strconv.FormatUint(uint64(c.R)<<24|uint64(c.G)<<16|uint64(c.B)<<8|uint64(c.A), 16)
}

// drawIcon draws img at (x,y) in logical coordinates. It takes *image.RGBA (not
// image.Image) so a nil from iconCache.get stays a real nil, not a typed-nil interface.
func drawIcon(c *render.Canvas, img *image.RGBA, x, y float64) {
	if img == nil {
		return
	}
	c.Context().DrawImage(img, int(x), int(y))
}

// historyPoints implements the charts' `value.split(',')` + last `points` values.
// Non-numbers become NaN (Chart.js skips them).
func historyPoints(value string, points int) []float64 {
	data := strings.Split(value, ",")
	n := len(data)
	if points > 0 && points < n {
		data = data[n-points:]
	}
	out := make([]float64, len(data))
	for i, s := range data {
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			v = nan
		}
		out[i] = v
	}
	return out
}
