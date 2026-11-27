// Package render wraps 2D drawing with canvas-like semantics (plan §4, §5.4).
package render

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// ParseColor parses CSS colours: #rgb, #rgba, #rrggbb, #rrggbbaa, rgb(), rgba(), named
// colours and "transparent". Invalid colours return an error.
func ParseColor(s string) (color.NRGBA, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return color.NRGBA{}, fmt.Errorf("empty colour")
	}
	if strings.HasPrefix(s, "#") {
		return parseHex(s[1:])
	}
	if strings.HasPrefix(s, "rgb") {
		return parseFunc(s)
	}
	if c, ok := namedColors[s]; ok {
		return c, nil
	}
	return color.NRGBA{}, fmt.Errorf("unknown colour %q", s)
}

// MustColor parses s, falling back to def (canvas ignores invalid fillStyle values; we
// pick the default instead of keeping a previous style).
func MustColor(s string, def color.NRGBA) color.NRGBA {
	c, err := ParseColor(s)
	if err != nil {
		return def
	}
	return c
}

func parseHex(h string) (color.NRGBA, error) {
	nib := func(i int) uint8 {
		v, _ := strconv.ParseUint(h[i:i+1], 16, 8)
		return uint8(v) * 17
	}
	byt := func(i int) uint8 {
		v, _ := strconv.ParseUint(h[i:i+2], 16, 8)
		return uint8(v)
	}
	if _, err := strconv.ParseUint(h, 16, 64); err != nil {
		return color.NRGBA{}, fmt.Errorf("bad hex colour #%s", h)
	}
	switch len(h) {
	case 3:
		return color.NRGBA{nib(0), nib(1), nib(2), 255}, nil
	case 4:
		return color.NRGBA{nib(0), nib(1), nib(2), nib(3)}, nil
	case 6:
		return color.NRGBA{byt(0), byt(2), byt(4), 255}, nil
	case 8:
		return color.NRGBA{byt(0), byt(2), byt(4), byt(6)}, nil
	}
	return color.NRGBA{}, fmt.Errorf("bad hex colour #%s", h)
}

func parseFunc(s string) (color.NRGBA, error) {
	open, close := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || close < open {
		return color.NRGBA{}, fmt.Errorf("bad colour %q", s)
	}
	parts := strings.FieldsFunc(s[open+1:close], func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	if len(parts) != 3 && len(parts) != 4 {
		return color.NRGBA{}, fmt.Errorf("bad colour %q", s)
	}
	var v [4]float64
	v[3] = 1
	for i, p := range parts {
		pct := strings.HasSuffix(p, "%")
		f, err := strconv.ParseFloat(strings.TrimSuffix(p, "%"), 64)
		if err != nil {
			return color.NRGBA{}, fmt.Errorf("bad colour %q", s)
		}
		switch {
		case i == 3 && pct:
			f /= 100
		case i < 3 && pct:
			f = f * 255 / 100
		}
		v[i] = f
	}
	clamp := func(f, hi float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(hi, f)) * 255 / hi)) }
	return color.NRGBA{clamp(v[0], 255), clamp(v[1], 255), clamp(v[2], 255), clamp(v[3], 1)}, nil
}

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{r, g, b, 255} }

// White is opaque white (common widget default).
var White = color.NRGBA{255, 255, 255, 255}

// namedColors: the CSS named colours used by themes and widget defaults, plus the
// common basic set. Extend as themes need.
var namedColors = map[string]color.NRGBA{
	"transparent": {},
	"black":       rgb(0, 0, 0), "white": rgb(255, 255, 255),
	"red": rgb(255, 0, 0), "green": rgb(0, 128, 0), "blue": rgb(0, 0, 255),
	"yellow": rgb(255, 255, 0), "orange": rgb(255, 165, 0), "purple": rgb(128, 0, 128),
	"cyan": rgb(0, 255, 255), "aqua": rgb(0, 255, 255), "magenta": rgb(255, 0, 255),
	"fuchsia": rgb(255, 0, 255), "lime": rgb(0, 255, 0), "maroon": rgb(128, 0, 0),
	"navy": rgb(0, 0, 128), "olive": rgb(128, 128, 0), "teal": rgb(0, 128, 128),
	"silver": rgb(192, 192, 192), "gray": rgb(128, 128, 128), "grey": rgb(128, 128, 128),
	"lightgray": rgb(211, 211, 211), "lightgrey": rgb(211, 211, 211),
	"darkgray": rgb(169, 169, 169), "darkgrey": rgb(169, 169, 169),
	"dimgray": rgb(105, 105, 105), "dimgrey": rgb(105, 105, 105),
	"lightgreen": rgb(144, 238, 144), "darkgreen": rgb(0, 100, 0),
	"lightblue": rgb(173, 216, 230), "darkblue": rgb(0, 0, 139),
	"skyblue": rgb(135, 206, 235), "steelblue": rgb(70, 130, 180),
	"dodgerblue": rgb(30, 144, 255), "royalblue": rgb(65, 105, 225),
	"darkred": rgb(139, 0, 0), "crimson": rgb(220, 20, 60), "tomato": rgb(255, 99, 71),
	"orangered": rgb(255, 69, 0), "gold": rgb(255, 215, 0), "khaki": rgb(240, 230, 140),
	"pink": rgb(255, 192, 203), "hotpink": rgb(255, 105, 180), "violet": rgb(238, 130, 238),
	"indigo": rgb(75, 0, 130), "brown": rgb(165, 42, 42), "chocolate": rgb(210, 105, 30),
	"tan": rgb(210, 180, 140), "beige": rgb(245, 245, 220), "ivory": rgb(255, 255, 240),
	"whitesmoke": rgb(245, 245, 245), "gainsboro": rgb(220, 220, 220),
	"limegreen": rgb(50, 205, 50), "seagreen": rgb(46, 139, 87), "springgreen": rgb(0, 255, 127),
	"turquoise": rgb(64, 224, 208), "slategray": rgb(112, 128, 144), "slategrey": rgb(112, 128, 144),
	"darkorange": rgb(255, 140, 0), "salmon": rgb(250, 128, 114), "coral": rgb(255, 127, 80),
}
