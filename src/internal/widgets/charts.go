package widgets

import (
	"encoding/json"
	"image/color"
	"math"
	"strconv"

	"github.com/fogleman/gg"
	"s1panel/internal/render"
)

var nan = math.NaN()

func init() {
	Register("custom_bar", newCustomBar)
	Register("line_chart", newLineChart)
	Register("bar_chart", newBarChart)
}

// lastValue implements the common `_private.last_value !== value` change check.
type lastValue struct {
	drawn bool
	last  string
}

func (l *lastValue) changed(v string) bool {
	ch := !l.drawn || l.last != v
	l.drawn, l.last = true, v
	return ch
}

// ---- custom_bar ----

type customBar struct{ lv lastValue }

func newCustomBar(json.RawMessage, Env) (Widget, error) { return &customBar{}, nil }

func vGradient(y0, y1 float64, a, b color.Color) gg.Gradient {
	g := gg.NewLinearGradient(0, y0, 0, y1)
	g.AddColorStop(0, a)
	g.AddColorStop(1, b)
	return g
}

func (w *customBar) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	dc := c.Context()
	v, _ := strconv.ParseFloat(in.Value, 64) // JS: value used as a number
	dc.SetFillStyle(vGradient(r.Y, r.Y+r.Height, color.NRGBA{0x40, 0x40, 0x40, 255}, color.NRGBA{A: 255}))
	dc.DrawRectangle(r.X, r.Y, r.Width, r.Height)
	dc.Fill()
	if fw := r.Width * v / 100; fw > 0 {
		dc.SetFillStyle(vGradient(r.Y, r.Y+r.Height, color.NRGBA{0x90, 0xee, 0x90, 255}, color.NRGBA{0, 0x64, 0, 255}))
		dc.DrawRectangle(r.X, r.Y, fw, r.Height)
		dc.Fill()
	}
	return w.lv.changed(in.Value)
}

// ---- shared chart helpers ----

type chartStyle struct {
	Fill    string `json:"fill"`
	Outline string `json:"outline"`
	Points  int    `json:"points"`
}

// yRange applies Chart.js' handling of an empty range (min == max widens by ±1).
func yRange(min, max float64) (float64, float64) {
	if min == max {
		return min - 1, max + 1
	}
	return min, max
}

// ---- line_chart ----

type lineChart struct {
	st         lastValue
	points     int
	fill, line color.NRGBA
	area       bool
}

func newLineChart(raw json.RawMessage, env Env) (Widget, error) {
	var f struct {
		chartStyle
		Area bool `json:"area"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return &lineChart{
		points: f.Points, area: f.Area,
		fill: render.MustColor(orStr(f.Fill, "#00e600"), color.NRGBA{0, 0xe6, 0, 255}),
		line: render.MustColor(orStr(f.Outline, "#4d4d4d"), color.NRGBA{0x4d, 0x4d, 0x4d, 255}),
	}, nil
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Chart.js splineCurve (helpers.curve) control points.
func splineCurve(p0x, p0y, p1x, p1y, p2x, p2y, t float64) (c1x, c1y, c2x, c2y float64) {
	d01 := math.Hypot(p1x-p0x, p1y-p0y)
	d12 := math.Hypot(p2x-p1x, p2y-p1y)
	s01, s12 := d01/(d01+d12), d12/(d01+d12)
	if math.IsNaN(s01) {
		s01 = 0
	}
	if math.IsNaN(s12) {
		s12 = 0
	}
	fa, fb := t*s01, t*s12
	return p1x - fa*(p2x-p0x), p1y - fa*(p2y-p0y), p1x + fb*(p2x-p0x), p1y + fb*(p2y-p0y)
}

func (w *lineChart) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	pts := historyPoints(in.Value, w.points)
	n := len(pts)
	if n == 0 {
		return w.st.changed(in.Value)
	}
	ymin, ymax := yRange(in.Min, in.Max)
	// Chart.js insets the chart area by half the 3 px border on each side
	const bw = 3.0
	ax, ay, aw, ah := r.X, r.Y+bw/2, r.Width, r.Height-bw
	xs := make([]float64, n)
	ys := make([]float64, n)
	for i, v := range pts {
		xs[i] = ax + aw*float64(i)/float64(n) // x axis 0..n
		ys[i] = ay + ah*(1-(v-ymin)/(ymax-ymin))
	}
	dc := c.Context()
	path := func() {
		started := false
		for i := 0; i < n; i++ {
			if math.IsNaN(pts[i]) {
				started = false
				continue
			}
			if !started {
				dc.MoveTo(xs[i], ys[i])
				started = true
				continue
			}
			prev := i - 1
			pp := prev - 1
			if pp < 0 || math.IsNaN(pts[pp]) {
				pp = prev
			}
			nx := i + 1
			if nx >= n || math.IsNaN(pts[nx]) {
				nx = i
			}
			_, _, c1x, c1y := splineCurve(xs[pp], ys[pp], xs[prev], ys[prev], xs[i], ys[i], 0.1)
			c2x, c2y, _, _ := splineCurve(xs[prev], ys[prev], xs[i], ys[i], xs[nx], ys[nx], 0.1)
			dc.CubicTo(c1x, c1y, c2x, c2y, xs[i], ys[i])
		}
	}
	if w.area {
		base := ay + ah*(1-(math.Max(ymin, math.Min(0, ymax))-ymin)/(ymax-ymin))
		if ymin >= 0 {
			base = ay + ah
		}
		path()
		last, first := -1, -1
		for i := range pts {
			if !math.IsNaN(pts[i]) {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
		if first >= 0 {
			dc.LineTo(xs[last], base)
			dc.LineTo(xs[first], base)
			dc.ClosePath()
			dc.SetColor(w.fill)
			dc.Fill()
		}
		dc.ClearPath()
	}
	path()
	dc.SetLineWidth(bw)
	dc.SetLineJoin(gg.LineJoinRound)
	dc.SetColor(w.line)
	dc.Stroke()
	return w.st.changed(in.Value)
}

// ---- bar_chart ----

type barChart struct {
	st         lastValue
	points     int
	fill, line color.NRGBA
	thickness  float64
	zoom       float64
	horizontal bool
}

func newBarChart(raw json.RawMessage, env Env) (Widget, error) {
	var f struct {
		chartStyle
		Thickness  float64 `json:"thickness"`
		Zoom       float64 `json:"zoom"`
		Horizontal bool    `json:"horizontal"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	if f.Thickness == 0 {
		f.Thickness = 1
	}
	return &barChart{
		points: f.Points, thickness: f.Thickness, zoom: f.Zoom * 2, horizontal: f.Horizontal,
		fill: render.MustColor(orStr(f.Fill, "#00e600"), color.NRGBA{0, 0xe6, 0, 255}),
		line: render.MustColor(orStr(f.Outline, "#4d4d4d"), color.NRGBA{0x4d, 0x4d, 0x4d, 255}),
	}, nil
}

func (w *barChart) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	pts := historyPoints(in.Value, w.points)
	n := len(pts)
	if n == 0 {
		return w.st.changed(in.Value)
	}
	ymin, ymax := yRange(in.Min, in.Max)
	dc := c.Context()
	// rendered (width + zoom) wide, drawn shifted left by zoom/2 (upstream crop)
	cw := r.Width + w.zoom
	ox := r.X - w.zoom/2
	for i, v := range pts {
		if math.IsNaN(v) {
			continue
		}
		lo := math.Max(ymin, math.Min(0, ymax)) // bars start at 0 (beginAtZero) clamped
		if ymin > 0 {
			lo = ymin
		}
		f0 := (lo - ymin) / (ymax - ymin)
		f1 := (math.Min(math.Max(v, ymin), ymax) - ymin) / (ymax - ymin)
		var x, y, bw, bh float64
		if w.horizontal {
			cy := r.Y + r.Height*float64(i)/float64(n)
			x = ox + cw*f0
			bw = cw * (f1 - f0)
			y, bh = cy-w.thickness/2, w.thickness
		} else {
			cx := ox + cw*float64(i)/float64(n)
			y = r.Y + r.Height*(1-f1)
			bh = r.Height * (f1 - f0)
			x, bw = cx-w.thickness/2, w.thickness
		}
		dc.SetColor(w.fill)
		dc.DrawRectangle(x, y, bw, bh)
		dc.Fill()
		dc.SetLineWidth(1)
		dc.SetColor(w.line)
		dc.DrawRectangle(x+0.5, y+0.5, math.Max(bw-1, 0), math.Max(bh-1, 0))
		dc.Stroke()
	}
	return w.st.changed(in.Value)
}
