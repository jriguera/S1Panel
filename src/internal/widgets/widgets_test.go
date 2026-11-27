package widgets

import (
	"image/color"
	"testing"

	"s1panel/internal/config"
	"s1panel/internal/render"
	"s1panel/internal/theme"
)

func testCanvas(t *testing.T) *render.Canvas {
	t.Helper()
	f := render.NewFonts(config.Fonts{Families: config.DefaultFamilies(), Fallback: "Arial"}) // embedded
	c := render.NewCanvas(320, 170, false, f)
	c.Begin(color.Black, nil)
	return c
}

func parseWidget(t *testing.T, js string) *theme.Widget {
	t.Helper()
	th, err := theme.Parse([]byte(`{"screens":[{"widgets":[` + js + `]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return &th.Screens[0].Widgets[0]
}

func lit(c *render.Canvas, x0, y0, x1, y1 int) bool {
	img := c.Image()
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if img.RGBAAt(x, y).R > 100 {
				return true
			}
		}
	}
	return false
}

func TestText(t *testing.T) {
	c := testCanvas(t)
	tw := parseWidget(t, `{"id":1,"name":"text","rect":{"x":0,"y":0,"width":100,"height":20},"font":"12px Arial","align":"right"}`)
	w, err := New(tw, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if !w.Draw(c, Input{Value: "12:34", Common: tw}) {
		t.Error("first draw must report changed")
	}
	if w.Draw(c, Input{Value: "12:34", Common: tw}) {
		t.Error("same value must not report changed")
	}
	if !w.Draw(c, Input{Value: "12:35", Common: tw}) {
		t.Error("new value must report changed")
	}
	if lit(c, 0, 0, 50, 20) || !lit(c, 50, 0, 100, 20) {
		t.Error("right align")
	}
	if lit(c, 100, 0, 320, 170) || lit(c, 0, 20, 320, 170) {
		t.Error("drawn outside the clip rect")
	}
}

func TestTextDefaults(t *testing.T) {
	tw := parseWidget(t, `{"id":1,"name":"text","rect":{"x":0,"y":0,"width":10,"height":10},"font":"","color":"nocolour"}`)
	w, err := New(tw, Env{})
	if err != nil {
		t.Fatal(err)
	}
	tx := w.(*text)
	if tx.font.Size != 20 || tx.font.Family != "Arial" || tx.color != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("defaults %+v %v", tx.font, tx.color)
	}
	if _, err := New(parseWidget(t, `{"name":"nope"}`), Env{}); err == nil {
		t.Error("unknown widget accepted")
	}
}
