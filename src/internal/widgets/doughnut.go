package widgets

import (
	"encoding/json"
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"

	"s1panel/internal/render"
)

func init() {
	Register("doughnut_chart", newDoughnut)
	Register("threshold_doughnut_chart", newThresholdDoughnut)
}

type threshold struct {
	Value float64 `json:"value"`
	Color string  `json:"color"`
}

var defaultThresholds = []threshold{
	{0, "#00e600"}, {50, "#ffcc00"}, {75, "#ff9500"}, {90, "#ff3333"},
}

type doughnut struct {
	lv            lastValue
	used, free    color.NRGBA
	border        color.NRGBA
	rotation      float64
	cutout        float64 // fraction (0.8) or px if cutoutPx
	cutoutPx      bool
	circumference float64
	thresholds    []threshold // nil: plain doughnut
	usedRaw       string
}

type doughnutFields struct {
	Used          string          `json:"used"`
	Free          string          `json:"free"`
	Rotation      json.RawMessage `json:"rotation"`
	Cutout        json.RawMessage `json:"cutout"`
	Circumference json.RawMessage `json:"circumference"`
	Thresholds    []threshold     `json:"thresholds"`
}

// jsNum reads a number or numeric string (the GUI stores these as strings); 0 if absent.
func jsNum(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		f, _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
	}
	return f
}

func buildDoughnut(raw json.RawMessage) (*doughnut, doughnutFields, error) {
	var f doughnutFields
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, f, err
	}
	d := &doughnut{
		usedRaw:       f.Used,
		used:          render.MustColor(orStr(f.Used, "#48BB78"), color.NRGBA{0x48, 0xbb, 0x78, 255}),
		free:          render.MustColor(orStr(f.Free, "#EDF2F7"), color.NRGBA{0xed, 0xf2, 0xf7, 255}),
		border:        color.NRGBA{255, 255, 255, 255}, // Chart.js default when free unset (§7 #18)
		rotation:      jsNum(f.Rotation),
		circumference: jsNum(f.Circumference),
		cutout:        0.8,
	}
	if f.Free != "" {
		d.border = d.free
	}
	if d.rotation == 0 {
		d.rotation = 225
	}
	if d.circumference == 0 {
		d.circumference = 270
	}
	var cs string
	if len(f.Cutout) > 0 && json.Unmarshal(f.Cutout, &cs) != nil {
		cs = strconv.FormatFloat(jsNum(f.Cutout), 'f', -1, 64)
	}
	if cs = strings.TrimSpace(cs); cs != "" && cs != "0" {
		if strings.HasSuffix(cs, "%") {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(cs, "%"), 64); err == nil {
				d.cutout = v / 100
			}
		} else if v, err := strconv.ParseFloat(cs, 64); err == nil {
			d.cutout, d.cutoutPx = v, true
		}
	}
	return d, f, nil
}

func newDoughnut(raw json.RawMessage, env Env) (Widget, error) {
	d, _, err := buildDoughnut(raw)
	return d, err
}

func newThresholdDoughnut(raw json.RawMessage, env Env) (Widget, error) {
	d, f, err := buildDoughnut(raw)
	if err != nil {
		return nil, err
	}
	d.thresholds = f.Thresholds
	if len(d.thresholds) == 0 {
		d.thresholds = defaultThresholds
	}
	return d, nil
}

// thresholdColor returns the colour of the highest threshold ≤ v; else used/first/#48BB78.
func (d *doughnut) thresholdColor(v float64) color.NRGBA {
	ts := append([]threshold(nil), d.thresholds...)
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].Value > ts[j].Value })
	for _, t := range ts {
		if v >= t.Value {
			return render.MustColor(t.Color, d.used)
		}
	}
	if d.usedRaw != "" {
		return d.used
	}
	return render.MustColor(orStr(d.thresholds[0].Color, "#48BB78"), d.used)
}

// ratioAndOffset is Chart.js 3 getRatioAndOffset (doughnut controller).
func ratioAndOffset(rotation, circumference, cutout float64) (rx, ry, ox, oy float64) {
	rx, ry, ox, oy = 1, 1, 0, 0
	if circumference < 2*math.Pi {
		start := rotation
		end := start + circumference
		sx, sy := math.Cos(start), math.Sin(start)
		ex, ey := math.Cos(end), math.Sin(end)
		maxX := calcMax(0, start, end, sx, ex, cutout)
		maxY := calcMax(math.Pi/2, start, end, sy, ey, cutout)
		minX := calcMin(math.Pi, start, end, sx, ex, cutout)
		minY := calcMin(math.Pi*1.5, start, end, sy, ey, cutout)
		rx = (maxX - minX) / 2
		ry = (maxY - minY) / 2
		ox = -(maxX + minX) / 2
		oy = -(maxY + minY) / 2
	}
	return
}

func calcMax(angle, start, end, a, b, cut float64) float64 {
	if angleBetween(angle, start, end, true) {
		return 1
	}
	return math.Max(math.Max(a, a*cut), math.Max(b, b*cut))
}

func calcMin(angle, start, end, a, b, cut float64) float64 {
	if angleBetween(angle, start, end, true) {
		return -1
	}
	return math.Min(math.Min(a, a*cut), math.Min(b, b*cut))
}

// angleBetween is Chart.js helpers.math _angleBetween.
func angleBetween(angle, start, end float64, sameAngleIsFull bool) bool {
	norm := func(a float64) float64 { return math.Mod(math.Mod(a, 2*math.Pi)+2*math.Pi, 2*math.Pi) }
	a, s, e := norm(angle), norm(start), norm(end)
	as, ae, sa, ea := norm(a-s), norm(a-e), norm(s-a), norm(e-a)
	return a == s || a == e || (sameAngleIsFull && s == e) || (sa > ea && as < ae)
}

func (d *doughnut) Draw(c *render.Canvas, in Input) bool {
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	v, _ := strconv.ParseFloat(strings.TrimSpace(in.Value), 64)
	usedVal, freeVal := v-in.Min, in.Max-v
	used := d.used
	if d.thresholds != nil {
		used = d.thresholdColor(v)
	}
	const bw = 2.0
	rot := (d.rotation - 90) * math.Pi / 180
	circ := math.Min(d.circumference, 360) * math.Pi / 180
	// Chart.js: cutout = min(toPercentage(cutout, min(w,h)/2), 1)
	cut := d.cutout
	if d.cutoutPx {
		if half := math.Min(r.Width, r.Height) / 2; half > 0 {
			cut = d.cutout / half
		}
	}
	cut = math.Min(cut, 1)
	rx, ry, ox, oy := ratioAndOffset(rot, circ, cut)
	maxSize := math.Max(math.Min(r.Width/rx, r.Height/ry)/2, 0)
	outer := math.Max(maxSize-bw/2, 0)
	inner := math.Max(outer*cut, 0)
	cx := r.X + r.Width/2 + ox*outer
	cy := r.Y + r.Height/2 + oy*outer
	total := math.Abs(usedVal) + math.Abs(freeVal)
	dc := c.Context()
	start := rot
	for i, val := range []float64{usedVal, freeVal} {
		if total == 0 || math.IsNaN(val) {
			break
		}
		sweep := circ * math.Abs(val) / total
		if sweep <= 0 {
			continue
		}
		col := used
		if i == 1 {
			col = d.free
		}
		dc.NewSubPath()
		dc.DrawArc(cx, cy, outer, start, start+sweep)
		dc.DrawArc(cx, cy, inner, start+sweep, start)
		dc.ClosePath()
		dc.SetColor(col)
		dc.FillPreserve()
		dc.SetLineWidth(bw)
		dc.SetColor(d.border)
		dc.Stroke()
		start += sweep
	}
	return d.lv.changed(in.Value)
}
