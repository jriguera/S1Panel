package widgets

import (
	"encoding/json"
	"image/color"

	"s1panel/internal/render"
	"s1panel/internal/theme"
)

func init() { Register("text", newText) }

// text: `font` (default "20px Arial"), `color` (default "white"), `align` left|center|right.
// changed = value differs from the last drawn value.
type text struct {
	env   Env
	font  render.FontSpec
	color color.NRGBA
	align string

	drawn  bool
	last   string
	warned bool
}

func newText(raw json.RawMessage, env Env) (Widget, error) {
	var f struct {
		Font  string `json:"font"`
		Color string `json:"color"`
		Align string `json:"align"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	w := &text{env: env, align: f.Align}
	spec, err := render.ParseFont(theme.OrDefault(f.Font, "20px Arial"))
	if err != nil {
		env.log().Warn("text: bad font, using default", "font", f.Font, "err", err)
		spec, _ = render.ParseFont("20px Arial")
	}
	w.font = spec
	w.color = render.MustColor(theme.OrDefault(f.Color, "white"), color.NRGBA{255, 255, 255, 255})
	return w, nil
}

func (w *text) Draw(c *render.Canvas, in Input) bool {
	changed := !w.drawn || w.last != in.Value
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)
	face, err := c.SetFont(w.font)
	if err != nil {
		if !w.warned {
			w.env.log().Error("text: font unavailable", "family", w.font.Family, "err", err)
			w.warned = true
		}
		return false
	}
	off := 0.0
	switch w.align {
	case "center":
		off = r.Width/2 - c.MeasureText(in.Value)/2
	case "right":
		off = r.Width - c.MeasureText(in.Value)
	}
	c.FillTextTop(in.Value, r.X+off, r.Y, w.color, face)
	w.drawn, w.last = true, in.Value
	return changed
}
