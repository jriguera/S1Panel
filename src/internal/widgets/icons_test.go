package widgets

import (
	"errors"
	"image/color"
	"testing"
	"time"

	"s1panel/internal/render"
	"s1panel/internal/theme"
)

const squareSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`

type fakeIcons map[string]string

func (f fakeIcons) Get(slug string) ([]byte, error) {
	if s, ok := f[slug]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("missing")
}

func TestRenderSVGColor(t *testing.T) {
	img, err := render.RenderSVG([]byte(squareSVG), 10, 10, color.NRGBA{255, 0, 0, 255})
	if err != nil {
		t.Fatal(err)
	}
	if p := img.RGBAAt(5, 5); p.R < 200 || p.G > 30 {
		t.Fatalf("currentColor not replaced: %v", p)
	}
}

func TestIconify(t *testing.T) {
	var tw theme.Widget
	_ = tw.UnmarshalJSON([]byte(`{"name":"iconify","value":"sq","color":"#00ff00","rect":{"x":10,"y":10,"width":20,"height":20}}`))
	w, err := New(&tw, Env{Icons: fakeIcons{"mdi/sq": squareSVG}})
	if err != nil {
		t.Fatal(err)
	}
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	if w.Draw(c, Input{Value: "sq", Common: &tw}) {
		t.Fatal("iconify must report no change (§7 #7)")
	}
	if p := c.Image().RGBAAt(20, 20); p.G < 200 {
		t.Fatalf("icon not drawn: %v", p)
	}
}

func TestServiceRow(t *testing.T) {
	var tw theme.Widget
	_ = tw.UnmarshalJSON([]byte(`{"name":"service_row","service_index":1,"font":"12px Arial","rect":{"x":0,"y":0,"width":160,"height":16}}`))
	now := time.Unix(1700000000, 0)
	w, err := New(&tw, Env{Icons: fakeIcons{"mdi/close-circle": squareSVG}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	sr := w.(*serviceRow)
	recent := float64(now.Add(-time.Minute).UnixMilli())
	if got := sr.statusColor("active", recent); got != "#ffff00" {
		t.Errorf("recent: %s", got)
	}
	if got := sr.statusColor("active", 1); got != "#00ff00" {
		t.Errorf("running: %s", got)
	}
	if sr.statusIcon("failed") != "close-circle" || sr.statusIcon("weird") != "help-circle" {
		t.Error("icons")
	}
	c := render.NewCanvas(320, 170, false, nil)
	c.Begin(color.Black, nil)
	val := `[{"status":"active"},{"status":"failed","display_name":"b","elapsed":"1m 2s"}]`
	if !w.Draw(c, Input{Value: val, Common: &tw}) {
		t.Fatal("first draw")
	}
	if p := c.Image().RGBAAt(8, 8); p.R < 200 || p.G > 30 {
		t.Fatalf("failed icon should be red: %v", p)
	}
	if w.Draw(c, Input{Value: "not json", Common: &tw}) {
		t.Fatal("bad json reports change")
	}
}

func TestThemeIcons(t *testing.T) {
	th, err := theme.Parse([]byte(`{"orientation":"landscape","screens":[{"id":1,"widgets":[
	 {"id":1,"name":"iconify","value":"clock-outline","rect":{"x":0,"y":0,"width":1,"height":1}},
	 {"id":2,"name":"service_row","rect":{"x":0,"y":0,"width":1,"height":1}},
	 {"id":3,"name":"weather_icon","type":"weather","rect":{"x":0,"y":0,"width":1,"height":1}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, s := range ThemeIcons(th) {
		got[s] = true
	}
	for _, want := range []string{"mdi/clock-outline", "mdi/check-circle", "mdi/loading", "wi/hot", "gis/compass", "wi/night-clear"} {
		if !got[want] {
			t.Errorf("missing %s", want)
		}
	}
}
