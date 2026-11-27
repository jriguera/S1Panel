// Package engine holds the main loop logic (plan §2.1, §4).
package engine

import (
	"math"

	"s1panel/internal/lcd"
	"s1panel/internal/theme"
)

// Rect is an integer pixel rectangle.
type Rect struct{ X, Y, W, H int }

func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// FromTheme converts a theme rect. Fractions are truncated like canvas getImageData.
func FromTheme(r theme.Rect) Rect {
	return Rect{int(r.X), int(r.Y), int(r.Width), int(r.Height)}
}

// Clamp clips r to [0,w)x[0,h) on all four edges (upstream clamps only right/bottom).
func (r Rect) Clamp(w, h int) Rect {
	x0, y0 := max(r.X, 0), max(r.Y, 0)
	x1, y1 := min(r.X+r.W, w), min(r.Y+r.H, h)
	if x1 <= x0 || y1 <= y0 {
		return Rect{}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Union is the bounding box of both rects (an empty rect is ignored).
func (r Rect) Union(o Rect) Rect {
	if r.Empty() {
		return o
	}
	if o.Empty() {
		return r
	}
	x0, y0 := min(r.X, o.X), min(r.Y, o.Y)
	x1, y1 := max(r.X+r.W, o.X+o.W), max(r.Y+r.H, o.Y+o.H)
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// ToDevice translates a logical rect to device coordinates. Portrait logical space is
// 170x320 drawn into the 320x170 device buffer: {x: r.y, y: H-(r.x+r.w), w: r.h, h: r.w}.
func ToDevice(r Rect, portrait bool, deviceHeight int) Rect {
	if !portrait {
		return r
	}
	return Rect{X: r.Y, Y: deviceHeight - (r.X + r.W), W: r.H, H: r.W}
}

// Split splits a device rect into as few update reports as possible: each report is a
// full 4 KiB transfer (~65 ms on the S1's interrupt endpoint) whatever its pixel count,
// so strips of the full width (or height) are packed up to lcd.MaxUpdatePixels.
func Split(r Rect) []Rect {
	if r.Empty() {
		return nil
	}
	var out []Rect
	if r.W <= lcd.MaxUpdateSide {
		sh := min(max(lcd.MaxUpdatePixels/r.W, 1), lcd.MaxUpdateSide)
		for y := r.Y; y < r.Y+r.H; y += sh {
			out = append(out, Rect{X: r.X, Y: y, W: r.W, H: min(sh, r.Y+r.H-y)})
		}
		return out
	}
	if r.H <= lcd.MaxUpdateSide {
		sw := min(max(lcd.MaxUpdatePixels/r.H, 1), lcd.MaxUpdateSide)
		for x := r.X; x < r.X+r.W; x += sw {
			out = append(out, Rect{X: x, Y: r.Y, W: min(sw, r.X+r.W-x), H: r.H})
		}
		return out
	}
	rows, cols := 1, 1
	if r.W*r.H > lcd.MaxUpdatePixels {
		side := math.Sqrt(lcd.MaxUpdatePixels)
		rows = int(math.Ceil(float64(r.H) / side))
		cols = int(math.Ceil(float64(r.W) / side))
	}
	// u8 width/height limit
	cols = max(cols, ceilDiv(r.W, lcd.MaxUpdateSide))
	rows = max(rows, ceilDiv(r.H, lcd.MaxUpdateSide))
	aw, ah := ceilDiv(r.W, cols), ceilDiv(r.H, rows)
	out = make([]Rect, 0, rows*cols)
	for i := 0; i < rows; i++ {
		for j := 0; j < cols; j++ {
			c := Rect{
				X: r.X + j*aw, Y: r.Y + i*ah,
				W: min(aw, r.W-j*aw), H: min(ah, r.H-i*ah),
			}
			if !c.Empty() {
				out = append(out, c)
			}
		}
	}
	return out
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

// LogicalSize is the widget coordinate space for the orientation.
func LogicalSize(portrait bool, w, h int) (int, int) {
	if portrait {
		return h, w
	}
	return w, h
}

// UpdateRegions turns a widget's logical rect into device update chunks.
func UpdateRegions(r theme.Rect, portrait bool, deviceW, deviceH int) []Rect {
	lw, lh := LogicalSize(portrait, deviceW, deviceH)
	c := FromTheme(r).Clamp(lw, lh)
	if c.Empty() {
		return nil
	}
	return Split(ToDevice(c, portrait, deviceH))
}
