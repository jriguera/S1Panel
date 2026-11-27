package widgets

import (
	"encoding/json"
	"image"
	_ "image/jpeg" // image widget accepts JPEG
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"s1panel/internal/render"
)

func init() {
	Register("image", newImage)
	Register("iconify", newIconify)
	Register("weather_icon", newWeatherIcon)
}

// ---- image: natural size at rect.x,y, cached; always changed=false (§7 #7) ----

type imageWidget struct {
	env    Env
	path   string
	img    image.Image
	failed bool
}

func newImage(_ json.RawMessage, env Env) (Widget, error) { return &imageWidget{env: env}, nil }

func (w *imageWidget) load(env Env, p string) image.Image {
	if p == w.path && (w.img != nil || w.failed) {
		return w.img
	}
	w.path, w.img, w.failed = p, nil, false
	full := p
	if !filepath.IsAbs(full) && env.ThemeDir != "" {
		full = filepath.Join(env.ThemeDir, full)
	}
	f, err := os.Open(full)
	if err == nil {
		defer f.Close()
		w.img, _, err = image.Decode(f)
	}
	if err != nil {
		w.failed = true
		env.log().Warn("image: cannot load", "path", full, "err", err)
	}
	return w.img
}

func (w *imageWidget) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	if in.Value == "" {
		return false
	}
	if img := w.load(w.env, in.Value); img != nil {
		c.Context().DrawImage(img, int(r.X), int(r.Y))
	}
	return false
}

// ---- iconify: SVG scaled to rect, currentColor → color; always changed=false ----

type iconify struct {
	set   string
	color string
	ic    *iconCache
}

func newIconify(raw json.RawMessage, env Env) (Widget, error) {
	var f struct {
		IconSet string `json:"iconSet"`
		Color   string `json:"color"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return &iconify{set: orStr(f.IconSet, "mdi"), color: orStr(f.Color, "#ffffff"), ic: newIconCache(env)}, nil
}

func (w *iconify) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	col := render.MustColor(w.color, render.MustColor("#ffffff", render.White))
	drawIcon(c, w.ic.get(w.set+"/"+in.Value, int(r.Width), int(r.Height), col), r.X, r.Y)
	return false
}

// ---- weather_icon ----

type dayNight struct{ day, night string }

var wmoIcons = map[int]dayNight{
	0: {"wi/forecast-io-clear-day", "wi/night-clear"}, 1: {"wi/forecast-io-clear-day", "wi/night-clear"},
	2: {"wi/forecast-io-partly-cloudy-day", "wi/forecast-io-partly-cloudy-night"},
	3: {"wi/cloudy", "wi/cloudy"}, 45: {"wi/day-fog", "wi/night-fog"}, 48: {"wi/fog", "wi/fog"},
	51: {"wi/day-rain", "wi/night-rain"}, 53: {"wi/day-rain", "wi/night-rain"},
	55: {"wi/day-rain", "wi/night-rain"}, 56: {"wi/day-rain", "wi/night-rain"},
	57: {"wi/day-rain", "wi/night-rain"}, 61: {"wi/day-rain", "wi/night-rain"},
	63: {"wi/day-rain", "wi/night-rain"}, 65: {"wi/day-rain", "wi/night-rain"},
	66: {"wi/day-rain-mix", "wi/night-rain-mix"}, 67: {"wi/day-rain-mix", "wi/night-rain-mix"},
	71: {"wi/day-snow", "wi/night-snow"}, 73: {"wi/day-snow", "wi/night-snow"},
	75: {"wi/day-snow", "wi/night-snow"}, 77: {"wi/day-snow", "wi/night-snow"},
	80: {"wi/day-rain", "wi/night-rain"}, 81: {"wi/day-rain", "wi/night-rain"},
	82: {"wi/day-rain", "wi/night-rain"}, 85: {"wi/day-snow", "wi/night-snow"},
	86: {"wi/day-snow", "wi/night-snow"}, 95: {"wi/day-thunderstorm", "wi/night-thunderstorm"},
	96: {"wi/day-snow-thunderstorm", "wi/night-snow-thunderstorm"},
	99: {"wi/day-snow-thunderstorm", "wi/night-snow-thunderstorm"},
}

var windIcons = []string{"wi/direction-up", "wi/direction-up-right", "wi/direction-right",
	"wi/direction-down-right", "wi/direction-down", "wi/direction-down-left", "wi/direction-left",
	"wi/direction-up-left"}

const (
	unknownIcon = "carbon/document-unknown"
	compassIcon = "gis/compass"
)

// WeatherIconNames lists every icon weather_icon can draw (for `icons fetch`).
func WeatherIconNames() []string {
	seen := map[string]bool{unknownIcon: true, compassIcon: true,
		"wi/hot": true, "wi/snowflake-cold": true, "wi/thermometer": true}
	for _, d := range wmoIcons {
		seen[d.day], seen[d.night] = true, true
	}
	for _, s := range windIcons {
		seen[s] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	return out
}

type weatherIcon struct {
	lv    lastValue
	typ   string
	color string
	ic    *iconCache
}

func newWeatherIcon(raw json.RawMessage, env Env) (Widget, error) {
	var f struct {
		Type  string `json:"type"`
		Color string `json:"color"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return &weatherIcon{typ: f.Type, color: orStr(f.Color, "#ffffff"), ic: newIconCache(env)}, nil
}

// weatherIconFor maps the value to an icon. min = imperial flag, max = is_day flag.
func weatherIconFor(typ string, v, min, max float64) string {
	switch typ {
	case "weather":
		if t, ok := wmoIcons[int(v)]; ok && v == math.Trunc(v) {
			if max != 0 {
				return t.day
			}
			return t.night
		}
	case "temperature": // §7 #5: set prefix fixed
		hot, cold := 21.0, 10.0
		if min != 0 {
			hot, cold = 70, 50
		}
		switch {
		case v >= hot:
			return "wi/hot"
		case v <= cold:
			return "wi/snowflake-cold"
		}
		return "wi/thermometer"
	case "winddirection":
		i := int(math.Round(v/45)) % 8
		if i < 0 {
			i += 8
		}
		return windIcons[i]
	}
	return unknownIcon
}

func (w *weatherIcon) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	v, _ := strconv.ParseFloat(strings.TrimSpace(in.Value), 64) // Number(value || 0)
	col := render.MustColor(w.color, render.White)
	iw, ih := int(r.Width), int(r.Height)
	if w.typ == "winddirection" { // §7 #5c: compass only for wind
		drawIcon(c, w.ic.get(compassIcon, iw, ih, col), r.X, r.Y)
	}
	drawIcon(c, w.ic.get(weatherIconFor(w.typ, v, in.Min, in.Max), iw, ih, col), r.X, r.Y)
	return w.lv.changed(strconv.FormatFloat(v, 'g', -1, 64))
}
