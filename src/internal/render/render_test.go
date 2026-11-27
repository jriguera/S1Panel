package render

import (
	"image"
	"image/color"
	"testing"

	"s1panel/internal/config"
)

func TestParseColor(t *testing.T) {
	for in, want := range map[string]color.NRGBA{
		"#fff":               {255, 255, 255, 255},
		"#00e600":            {0, 230, 0, 255},
		"#11223380":          {0x11, 0x22, 0x33, 0x80},
		"White":              {255, 255, 255, 255},
		"lightgreen":         {144, 238, 144, 255},
		"rgb(1, 2, 3)":       {1, 2, 3, 255},
		"rgba(255,0,0,0.5)":  {255, 0, 0, 128},
		"rgb(100%, 0%, 50%)": {255, 0, 128, 255},
		"transparent":        {},
	} {
		got, err := ParseColor(in)
		if err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "#12", "#ggg", "nocolor", "rgb(1,2)"} {
		if _, err := ParseColor(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseFont(t *testing.T) {
	for in, want := range map[string]FontSpec{
		"20px Arial":                    {20, false, false, "Arial"},
		"bold 12px Arial":               {12, true, false, "Arial"},
		"italic bold 9px 'Courier New'": {9, true, true, "Courier New"},
		"7px monospace":                 {7, false, false, "monospace"},
		"700 10px/12px Verdana, sans":   {10, true, false, "Verdana"},
		"12pt Arial":                    {16, false, false, "Arial"},
	} {
		got, err := ParseFont(in)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "Arial", "bold", "12em Arial", "12px"} {
		if _, err := ParseFont(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestRGB565(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	img.Set(1, 0, color.RGBA{0, 255, 0, 255})
	img.Set(0, 1, color.RGBA{0, 0, 255, 255})
	img.Set(1, 1, color.RGBA{255, 255, 255, 255})
	got := ToRGB565(img, img.Bounds())
	want := []uint16{0xF800, 0x07E0, 0x001F, 0xFFFF}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("px %d: %04x want %04x", i, got[i], want[i])
		}
	}
	if sub := ToRGB565(img, image.Rect(1, 0, 2, 2)); len(sub) != 2 || sub[0] != 0x07E0 || sub[1] != 0xFFFF {
		t.Errorf("sub %04x", sub)
	}
}

func TestPortraitTransform(t *testing.T) {
	c := NewCanvas(320, 170, true, nil)
	c.Begin(color.Black, nil)
	if w, h := c.LogicalSize(); w != 170 || h != 320 {
		t.Fatal("logical size")
	}
	c.FillRect(0, 0, 10, 10, color.White)
	img := c.Image()
	if img.RGBAAt(5, 165) != (color.RGBA{255, 255, 255, 255}) {
		t.Errorf("logical origin not at device bottom-left: %v", img.RGBAAt(5, 165))
	}
	if img.RGBAAt(5, 5) != (color.RGBA{0, 0, 0, 255}) {
		t.Error("device top-left must stay background")
	}
}

// gg's Pop does not restore the clip mask; every widget after the first must still draw.
func TestPopRestoresClip(t *testing.T) {
	for _, portrait := range []bool{false, true} {
		c := NewCanvas(320, 170, portrait, nil)
		c.Begin(color.Black, nil)
		c.Push(0, 0, 10, 10)
		c.FillRect(0, 0, 10, 10, color.White)
		c.Pop()
		c.Push(50, 50, 10, 10)
		c.FillRect(0, 0, 100, 100, color.White) // clipped to the second rect only
		c.Pop()
		c.FillRect(100, 100, 5, 5, color.White) // no clip left
		lit := 0
		img := c.Image()
		for y := 0; y < 170; y++ {
			for x := 0; x < 320; x++ {
				if img.RGBAAt(x, y).R == 255 {
					lit++
				}
			}
		}
		if lit != 100+100+25 {
			t.Errorf("portrait=%v: %d lit pixels, want 225", portrait, lit)
		}
	}
}

func testFonts(t *testing.T) *Fonts {
	t.Helper()
	// no dirs: embedded fonts only, so tests run anywhere
	return NewFonts(config.Fonts{Families: config.DefaultFamilies(), Fallback: "Arial"})
}

func TestEmbeddedFonts(t *testing.T) {
	f := NewFonts(config.Fonts{Dirs: []string{t.TempDir()}, Families: config.DefaultFamilies(), Fallback: "Arial"})
	for _, fam := range []string{"Arial", "sans-serif", "Helvetica", "Courier New", "Times New Roman", "Verdana", "Georgia", "monospace", "Garamond", "Unknown Family"} {
		p, err := f.Resolve(fam)
		if err != nil || !IsEmbedded(p) {
			t.Errorf("%s: %q %v", fam, p, err)
			continue
		}
		if _, err := f.Face(FontSpec{Family: fam, Size: 12}); err != nil {
			t.Errorf("%s: face %v", fam, err)
		}
	}
	for _, s := range []FontSpec{{Bold: true}, {Italic: true}, {Bold: true, Italic: true}} {
		s.Family, s.Size = "Arial", 12
		p, _ := f.fileFor(s)
		if p == embedPrefix+"LiberationSans-Regular.ttf" {
			t.Errorf("style %+v fell back to regular", s)
		}
	}
	if p, _ := f.Resolve("Verdana"); p != embedPrefix+"DejaVuSans.ttf" {
		t.Errorf("verdana %q", p)
	}
}

func TestTextTop(t *testing.T) {
	f := testFonts(t)
	c := NewCanvas(320, 170, false, f)
	c.Begin(color.Black, nil)
	face, err := c.SetFont(FontSpec{Size: 20, Family: "Arial"})
	if err != nil {
		t.Fatal(err)
	}
	if w := c.MeasureText("Hello"); w < 30 || w > 70 {
		t.Errorf("measure %v", w)
	}
	c.FillTextTop("H", 10, 10, color.White, face)
	img := c.Image()
	lit := func(y0, y1 int) bool {
		for y := y0; y < y1; y++ {
			for x := 10; x < 25; x++ {
				if img.RGBAAt(x, y).R > 128 {
					return true
				}
			}
		}
		return false
	}
	if lit(0, 10) {
		t.Error("text drawn above y (baseline top not applied)")
	}
	if !lit(10, 30) {
		t.Error("text not drawn below y")
	}
	if _, err := f.Face(FontSpec{Size: 10, Family: "UnknownFamily"}); err != nil {
		t.Errorf("fallback family: %v", err)
	}
}
