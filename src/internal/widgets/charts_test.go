package widgets

import (
	"encoding/json"
	"image/color"
	"math"
	"testing"

	"s1panel/internal/render"
	"s1panel/internal/theme"
)

func mkWidget(t *testing.T, src string) (*theme.Widget, Widget) {
	t.Helper()
	var w theme.Widget
	if err := json.Unmarshal([]byte(src), &w); err != nil {
		t.Fatal(err)
	}
	inst, err := New(&w, Env{})
	if err != nil {
		t.Fatal(err)
	}
	return &w, inst
}

func pixel(c *render.Canvas, x, y int) color.RGBA { return c.Image().RGBAAt(x, y) }

func TestCustomBar(t *testing.T) {
	tw, w := mkWidget(t, `{"name":"custom_bar","rect":{"x":0,"y":0,"width":100,"height":10}}`)
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	if !w.Draw(c, Input{Value: "50", Common: tw}) {
		t.Fatal("first draw must be a change")
	}
	if p := pixel(c, 25, 5); p.G < 80 || p.R > p.G {
		t.Fatalf("filled part not green: %v", p)
	}
	if p := pixel(c, 75, 5); p.G > 80 {
		t.Fatalf("empty part not dark: %v", p)
	}
	if w.Draw(c, Input{Value: "50", Common: tw}) {
		t.Fatal("same value reported a change")
	}
}

func TestBarChartDraws(t *testing.T) {
	tw, w := mkWidget(t, `{"name":"bar_chart","points":4,"thickness":4,"fill":"#ff0000","rect":{"x":0,"y":0,"width":40,"height":20}}`)
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	w.Draw(c, Input{Value: "0,0,100,100,100", Min: 0, Max: 100, Common: tw})
	if p := pixel(c, 10, 10); p.R < 200 {
		t.Fatalf("bar 1 not drawn: %v", p)
	}
	if p := pixel(c, 0, 10); p.R > 50 {
		t.Fatalf("bar 0 should be empty: %v", p)
	}
}

func TestLineChartArea(t *testing.T) {
	tw, w := mkWidget(t, `{"name":"line_chart","points":3,"area":true,"fill":"#0000ff","rect":{"x":0,"y":0,"width":30,"height":30}}`)
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	w.Draw(c, Input{Value: "50,50,50", Min: 0, Max: 100, Common: tw})
	if p := pixel(c, 10, 25); p.B < 200 {
		t.Fatalf("area below line not filled: %v", p)
	}
	if p := pixel(c, 10, 3); p.B > 50 {
		t.Fatalf("area above line filled: %v", p)
	}
}

func TestDoughnutGeometry(t *testing.T) {
	rx, ry, ox, oy := ratioAndOffset(0, 2*math.Pi, 0.5)
	if rx != 1 || ry != 1 || ox != 0 || oy != 0 {
		t.Fatal("full circle")
	}
	// 270 degree gauge open at the bottom: shifted down and wider than tall
	rx, ry, _, oy = ratioAndOffset((225-90)*math.Pi/180, 270*math.Pi/180, 0.8)
	if !(rx == 1 && ry < 1 && oy > 0) {
		t.Fatalf("gauge ratio rx=%v ry=%v oy=%v", rx, ry, oy)
	}
}

func TestThresholdColor(t *testing.T) {
	tw, w := mkWidget(t, `{"name":"threshold_doughnut_chart","rotation":"225","cutout":"80%","rect":{"x":0,"y":0,"width":50,"height":50}}`)
	d := w.(*doughnut)
	for v, want := range map[float64]string{10: "#00e600", 50: "#ffcc00", 80: "#ff9500", 95: "#ff3333"} {
		if got := d.thresholdColor(v); got != render.MustColor(want, color.NRGBA{}) {
			t.Errorf("%v: %v", v, got)
		}
	}
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	if !w.Draw(c, Input{Value: "95", Min: 0, Max: 100, Common: tw}) {
		t.Fatal("change")
	}
}

func TestWeatherIconFor(t *testing.T) {
	cases := []struct {
		typ         string
		v, min, max float64
		want        string
	}{
		{"weather", 0, 0, 1, "wi/forecast-io-clear-day"},
		{"weather", 0, 0, 0, "wi/night-clear"},
		{"weather", 42, 0, 1, unknownIcon},
		{"temperature", 25, 0, 0, "wi/hot"},
		{"temperature", 60, 1, 0, "wi/thermometer"},
		{"temperature", 5, 0, 0, "wi/snowflake-cold"},
		{"winddirection", 90, 0, 0, "wi/direction-right"},
		{"winddirection", 350, 0, 0, "wi/direction-up"},
	}
	for _, c := range cases {
		if got := weatherIconFor(c.typ, c.v, c.min, c.max); got != c.want {
			t.Errorf("%s %v: %s", c.typ, c.v, got)
		}
	}
}
