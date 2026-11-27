package render

import (
	"image/color"
	"testing"
)

func TestRenderSVG(t *testing.T) {
	red := color.NRGBA{255, 0, 0, 255}
	for _, s := range []string{
		// iconify style: em size on the root, currentColor fill
		`<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`,
		// no fill at all: inherits the root fill
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M0 0h24v24H0z"/></svg>`,
	} {
		img, err := RenderSVG([]byte(s), 10, 10, red)
		if err != nil {
			t.Fatal(err)
		}
		if p := img.RGBAAt(5, 5); p.R < 200 || p.G > 30 {
			t.Errorf("not red: %v for %s", p, s)
		}
	}
	if _, err := RenderSVG([]byte("<svg"), 0, 0, red); err == nil {
		t.Error("zero size accepted")
	}
}
