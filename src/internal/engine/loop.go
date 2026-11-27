// Package engine drives screens, sensors, widgets and device output (plan §2.1).
package engine

import (
	"image"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"s1panel/internal/lcd"
	"s1panel/internal/render"
	"s1panel/internal/sensors"
	"s1panel/internal/theme"
	"s1panel/internal/widgets"

	_ "image/jpeg"
	_ "image/png"
)

// LCDSink is satisfied by *lcd.Worker.
type LCDSink interface {
	Busy() bool
	Submit(lcd.Job) bool
}

// LEDSink applies an effective LED setting (theme, intensity, speed).
type LEDSink interface {
	Apply(theme, intensity, speed int)
}

// Options configure an Engine.
type Options struct {
	Theme   *theme.Theme
	Sensors map[string]sensors.Sensor
	Fonts   *render.Fonts
	MinTime time.Duration
	Width   int     // device width (320)
	Height  int     // device height (170)
	LCD     LCDSink // nil: render only
	LED     LEDSink // nil: LED control off
	Icons   widgets.IconSource
	Log     *slog.Logger
}

// maxDirty is the number of pending regions after which a full redraw is cheaper.
const maxDirty = 64

type Engine struct {
	o        Options
	canvas   *render.Canvas
	rot      *Rotation
	widgets  [][]widgets.Widget // per screen, nil entry = skipped widget
	walls    map[string]image.Image
	warned   map[string]bool
	full     bool
	dirty    []theme.Rect
	sentOrnt bool
	ledDone  bool

	// Skip-unchanged-frames state: the inputs of the last painted frame.
	inputs    []widgets.Input
	lastIdx   int
	lastPaint time.Time
	painted   bool
}

// maxSkip forces a repaint even with unchanged inputs, for widgets whose output depends
// on time (service_row "recently changed") or on an icon that finished downloading.
const maxSkip = 5 * time.Second

func New(o Options, now time.Time) *Engine {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Width == 0 {
		o.Width, o.Height = lcd.Width, lcd.Height
	}
	e := &Engine{
		o:      o,
		canvas: render.NewCanvas(o.Width, o.Height, o.Theme.Portrait(), o.Fonts),
		rot:    NewRotation(o.Theme.Screens, o.MinTime, now),
		walls:  map[string]image.Image{},
		warned: map[string]bool{},
		full:   true,
	}
	wenv := widgets.Env{Log: o.Log, Icons: o.Icons}
	if o.Theme.Path != "" {
		wenv.ThemeDir = filepath.Dir(o.Theme.Path)
	}
	e.widgets = make([][]widgets.Widget, len(o.Theme.Screens))
	for i := range o.Theme.Screens {
		s := &o.Theme.Screens[i]
		e.widgets[i] = make([]widgets.Widget, len(s.Widgets))
		for j := range s.Widgets {
			w := &s.Widgets[j]
			if n := w.SensorName(); n != "" && o.Sensors[n] == nil {
				e.warnOnce("sensor:"+n, "sensor not configured, widget skipped", "sensor", n, "screen", s.ID, "widget", w.ID)
				continue
			}
			inst, err := widgets.New(w, wenv)
			if err != nil {
				e.warnOnce("widget:"+w.Name, "widget skipped", "screen", s.ID, "widget", w.ID, "err", err)
				continue
			}
			e.widgets[i][j] = inst
		}
	}
	return e
}

func (e *Engine) warnOnce(key, msg string, args ...any) {
	if !e.warned[key] {
		e.warned[key] = true
		e.o.Log.Warn(msg, args...)
	}
}

// Rotation exposes screen control (API next/pause).
func (e *Engine) Rotation() *Rotation { return e.rot }

// Canvas exposes the last rendered frame.
func (e *Engine) Canvas() *render.Canvas { return e.canvas }

func (e *Engine) wallpaper(p string) image.Image {
	if p == "" {
		return nil
	}
	if !filepath.IsAbs(p) && e.o.Theme.Path != "" {
		p = filepath.Join(filepath.Dir(e.o.Theme.Path), p)
	}
	if img, ok := e.walls[p]; ok {
		return img
	}
	var img image.Image
	if f, err := os.Open(p); err == nil {
		img, _, err = image.Decode(f)
		f.Close()
		if err != nil {
			e.warnOnce("wall:"+p, "wallpaper decode failed", "path", p, "err", err)
		}
	} else {
		e.warnOnce("wall:"+p, "wallpaper not found", "path", p, "err", err)
	}
	e.walls[p] = img
	return img
}

// Step runs one engine iteration: rotate, sample, draw, flush.
func (e *Engine) Step(now time.Time) {
	scr := e.rot.Current()
	if scr == nil {
		return
	}
	if e.rot.Tick(now) || !e.ledDone {
		scr = e.rot.Current()
		e.full, e.dirty = true, nil
		e.applyLED(scr)
	}
	start := time.Now()
	in := e.sample()
	if e.full || !e.painted || e.lastIdx != e.rot.Index || now.Sub(e.lastPaint) >= maxSkip || !sameInputs(in, e.inputs) {
		e.draw(in)
		e.inputs, e.lastIdx, e.lastPaint, e.painted = in, e.rot.Index, now, true
	}
	drawn := time.Since(start)
	e.pollInactive(now)
	full, regions := e.full, len(e.dirty)
	e.flush()
	if took := time.Since(start); took > 50*time.Millisecond {
		e.o.Log.Debug("engine: slow step", "screen", scr.ID, "draw", drawn.Round(time.Millisecond), "total", took.Round(time.Millisecond), "full_redraw", full, "dirty", regions)
	}
}

func (e *Engine) applyLED(s *theme.Screen) {
	e.ledDone = true
	if e.o.LED == nil || s.LEDConfig == nil {
		return // no led_config keeps the current LEDs
	}
	e.o.LED.Apply(s.LEDConfig.Effective())
}

// Next jumps to the next enabled screen (API), with a full redraw and its led_config.
func (e *Engine) Next(now time.Time) bool {
	if !e.rot.Next(now) {
		return false
	}
	e.full, e.dirty = true, nil
	e.applyLED(e.rot.Current())
	return true
}

// SetPaused stops or resumes the rotation (the old screen_paused).
func (e *Engine) SetPaused(p bool) { e.rot.Paused = p }

// sample reads the inputs of every widget on the current screen.
func (e *Engine) sample() []widgets.Input {
	s := &e.o.Theme.Screens[e.rot.Index]
	out := make([]widgets.Input, len(s.Widgets))
	for j := range s.Widgets {
		w := &s.Widgets[j]
		in := widgets.Input{Value: w.ValueString(), Common: w}
		if n := w.SensorName(); n != "" && e.widgets[e.rot.Index][j] != nil {
			r := e.o.Sensors[n].Sample(w.RefreshDuration(), w.Format)
			in.Value, in.Min, in.Max = r.Value, r.Min, r.Max
		}
		out[j] = in
	}
	return out
}

func sameInputs(a, b []widgets.Input) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Value != b[i].Value || a[i].Min != b[i].Min || a[i].Max != b[i].Max {
			return false
		}
	}
	return true
}

func (e *Engine) draw(ins []widgets.Input) {
	idx := e.rot.Index
	s := &e.o.Theme.Screens[idx]
	e.canvas.Begin(render.MustColor(s.Background, color.NRGBA{A: 255}), e.wallpaper(s.Wallpaper))
	for j := range s.Widgets {
		w := &s.Widgets[j]
		inst := e.widgets[idx][j]
		if inst == nil {
			continue
		}
		if inst.Draw(e.canvas, ins[j]) && !e.full && !hasRect(e.dirty, w.Rect) {
			e.dirty = append(e.dirty, w.Rect)
		}
	}
	if len(e.dirty) > maxDirty {
		e.full, e.dirty = true, nil
	}
}

// hasRect: while the LCD is busy, dirty rects accumulate over several steps; the same
// widget must be sent once (its latest pixels), not once per step.
func hasRect(rs []theme.Rect, r theme.Rect) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}

// pollInactive keeps history-based sensors fed while their screen is hidden.
func (e *Engine) pollInactive(now time.Time) {
	for i := range e.o.Theme.Screens {
		if i == e.rot.Index {
			continue
		}
		for j := range e.o.Theme.Screens[i].Widgets {
			w := &e.o.Theme.Screens[i].Widgets[j]
			if n := w.SensorName(); n != "" && e.widgets[i][j] != nil {
				e.o.Sensors[n].Sample(w.RefreshDuration(), "")
			}
		}
	}
}

func (e *Engine) flush() {
	if e.o.LCD == nil || (!e.full && len(e.dirty) == 0) || e.o.LCD.Busy() {
		return // busy: keep accumulating
	}
	var job lcd.Job
	if !e.sentOrnt {
		p := e.o.Theme.Portrait()
		job.Orientation = &p
	}
	if e.full {
		chunks, err := lcd.Redraw(e.canvas.RGB565())
		if err != nil {
			e.o.Log.Error("redraw", "err", err)
			return
		}
		job.Redraw, job.Reports = true, chunks
	} else {
		img := e.canvas.Image()
		for _, r := range e.dirty {
			for _, d := range UpdateRegions(r, e.o.Theme.Portrait(), e.o.Width, e.o.Height) {
				px := render.ToRGB565(img, image.Rect(d.X, d.Y, d.X+d.W, d.Y+d.H))
				rep, err := lcd.Update(d.X, d.Y, d.W, d.H, px)
				if err != nil {
					e.o.Log.Error("update", "err", err)
					continue
				}
				job.Reports = append(job.Reports, rep)
			}
		}
	}
	if e.o.LCD.Submit(job) {
		e.sentOrnt = true
		e.full, e.dirty = false, nil
	}
}
