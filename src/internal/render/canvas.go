package render

import (
	"errors"
	"image"
	"image/color"
	"math"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"
)

// Canvas is a device-sized RGBA surface with canvas-2D-like helpers. In portrait mode the
// logical coordinate space is H×W (170×320) drawn rotated into the W×H device buffer,
// exactly like upstream `translate(0,170); rotate(-π/2)`.
type Canvas struct {
	dc       *gg.Context
	W, H     int // device size
	Portrait bool
	Fonts    *Fonts
	clips    []clipRect
}

func NewCanvas(w, h int, portrait bool, fonts *Fonts) *Canvas {
	return &Canvas{dc: gg.NewContext(w, h), W: w, H: h, Portrait: portrait, Fonts: fonts}
}

// Context exposes gg for widgets that need more than the helpers.
func (c *Canvas) Context() *gg.Context { return c.dc }

func (c *Canvas) Image() *image.RGBA { return c.dc.Image().(*image.RGBA) }

// LogicalSize is the widget coordinate space.
func (c *Canvas) LogicalSize() (int, int) {
	if c.Portrait {
		return c.H, c.W
	}
	return c.W, c.H
}

// Begin resets the transform, clears to transparent, fills the background and draws the
// wallpaper scaled to the device buffer (upstream draws it before the rotation), then sets
// the logical transform for widgets.
func (c *Canvas) Begin(background color.Color, wallpaper image.Image) {
	dc := c.dc
	dc.ResetClip()
	c.clips = c.clips[:0]
	dc.Identity()
	dc.SetColor(color.Transparent)
	dc.Clear()
	if background != nil {
		dc.SetColor(background)
		dc.DrawRectangle(0, 0, float64(c.W), float64(c.H))
		dc.Fill()
	}
	if wallpaper != nil {
		b := wallpaper.Bounds()
		dc.Push()
		dc.Scale(float64(c.W)/float64(b.Dx()), float64(c.H)/float64(b.Dy()))
		dc.DrawImage(wallpaper, -b.Min.X, -b.Min.Y)
		dc.Pop()
	}
	c.logical()
}

// Push saves the state and clips to the rect (widget start_draw). The rect is in
// logical coordinates (the transform set by Begin).
func (c *Canvas) Push(x, y, w, h float64) {
	c.dc.Push()
	c.clips = append(c.clips, clipRect{x, y, w, h})
	c.dc.DrawRectangle(x, y, w, h)
	c.dc.Clip()
}

// Pop restores the state saved by Push (widget context.restore()). gg's Pop keeps the
// clip mask, which would leave every following widget clipped to the first widget's
// rect, so the remaining clip stack is rebuilt explicitly.
func (c *Canvas) Pop() {
	c.dc.Pop()
	if len(c.clips) == 0 {
		return
	}
	c.clips = c.clips[:len(c.clips)-1]
	c.dc.ResetClip()
	for _, r := range c.clips {
		c.dc.Push() // gg's Pop keeps the mask built here, restores the transform
		c.logical()
		c.dc.DrawRectangle(r.x, r.y, r.w, r.h)
		c.dc.Clip()
		c.dc.Pop()
	}
}

// logical sets the widget coordinate transform.
func (c *Canvas) logical() {
	c.dc.Identity()
	if c.Portrait {
		c.dc.Translate(0, float64(c.H))
		c.dc.Rotate(-math.Pi / 2)
	}
}

type clipRect struct{ x, y, w, h float64 }

// FillRect fills a rect with a colour.
func (c *Canvas) FillRect(x, y, w, h float64, col color.Color) {
	c.dc.SetColor(col)
	c.dc.DrawRectangle(x, y, w, h)
	c.dc.Fill()
}

// DebugFrame strokes the red 1 px frame (debug_frame).
func (c *Canvas) DebugFrame(x, y, w, h float64) {
	c.dc.SetLineWidth(1)
	c.dc.SetColor(color.NRGBA{255, 0, 0, 255})
	c.dc.DrawRectangle(x, y, w, h)
	c.dc.Stroke()
}

// SetFont selects a face; returns the face so callers can measure.
func (c *Canvas) SetFont(spec FontSpec) (font.Face, error) {
	if c.Fonts == nil {
		return nil, errors.New("no fonts configured")
	}
	face, err := c.Fonts.Face(spec)
	if err != nil {
		return nil, err
	}
	c.dc.SetFontFace(face)
	return face, nil
}

// MeasureText returns the advance width (canvas measureText().width).
func (c *Canvas) MeasureText(s string) float64 {
	w, _ := c.dc.MeasureString(s)
	return w
}

// FillTextTop draws text with textBaseline = "top": canvas puts the em-box top at y, so
// the baseline is y + ascent (plan §5.4).
func (c *Canvas) FillTextTop(s string, x, y float64, col color.Color, face font.Face) {
	// cairo (node-canvas) hints metrics: the ascent is rounded up and the baseline
	// lands on a whole pixel. A fractional baseline blurs small text over two rows,
	// which makes 8px text look thinner and smaller than in the JS version.
	asc := math.Ceil(float64(face.Metrics().Ascent) / 64)
	c.dc.SetColor(col)
	c.dc.DrawString(s, x, math.Round(y+asc))
}

// RGB565 converts the device buffer to big-endian-ready RGB565 words (alpha composited
// over black, like the LCD shows transparent pixels).
func (c *Canvas) RGB565() []uint16 { return ToRGB565(c.Image(), image.Rect(0, 0, c.W, c.H)) }

// Logical returns the device buffer as the theme author sees it. For portrait it undoes
// the canvas rotation (logical (x,y) = device (y, H-1-x)); otherwise img is returned as is.
func Logical(img *image.RGBA, portrait bool) image.Image {
	if !portrait {
		return img
	}
	b := img.Bounds()
	w, h := b.Dy(), b.Dx() // logical size
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for ly := 0; ly < h; ly++ {
		for lx := 0; lx < w; lx++ {
			out.SetRGBA(lx, ly, img.RGBAAt(ly, b.Dy()-1-lx))
		}
	}
	return out
}

// ToRGB565 converts a sub-rectangle (device coordinates) row by row.
func ToRGB565(img *image.RGBA, r image.Rectangle) []uint16 {
	r = r.Intersect(img.Bounds())
	out := make([]uint16, 0, r.Dx()*r.Dy())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		off := img.PixOffset(r.Min.X, y)
		for x := r.Min.X; x < r.Max.X; x++ {
			// image.RGBA is alpha-premultiplied: composited over black already
			rr, gg, bb := uint16(img.Pix[off]), uint16(img.Pix[off+1]), uint16(img.Pix[off+2])
			out = append(out, (rr>>3)<<11|(gg>>2)<<5|bb>>3)
			off += 4
		}
	}
	return out
}
