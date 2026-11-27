// Package widgets implements the theme widgets (plan §3.4, §4.1).
package widgets

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"s1panel/internal/render"
	"s1panel/internal/theme"
)

// Input is what a widget gets on every frame.
type Input struct {
	Value    string
	Min, Max float64
	Common   *theme.Widget // id, name, rect, format, refresh, debug_frame...
}

// Widget is one theme widget instance; it holds its own state (upstream `_private`).
type Widget interface {
	// Draw renders the widget and reports whether it changed (drives partial updates).
	Draw(c *render.Canvas, in Input) bool
}

// Env is what factories get.
type Env struct {
	Log      *slog.Logger
	Icons    IconSource // nil: icons are not drawn
	ThemeDir string     // relative image paths are resolved against it
	Now      func() time.Time
}

// IconSource returns the SVG of "<set>/<name>" (icons.Resolver).
type IconSource interface {
	Get(slug string) ([]byte, error)
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e Env) log() *slog.Logger {
	if e.Log != nil {
		return e.Log
	}
	return slog.Default()
}

// Factory builds a widget from its full JSON object.
type Factory func(raw json.RawMessage, env Env) (Widget, error)

var (
	regMu    sync.RWMutex
	registry = map[string]Factory{}
)

// Register is called from init() in each widget file; name is the theme widget "name".
func Register(name string, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[name]; dup {
		panic("widgets: duplicate " + name)
	}
	registry[name] = f
}

func Names() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func Known(name string) bool {
	regMu.RLock()
	defer regMu.RUnlock()
	_, ok := registry[name]
	return ok
}

// New builds the widget for a theme entry.
func New(w *theme.Widget, env Env) (Widget, error) {
	regMu.RLock()
	f, ok := registry[w.Name]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown widget %q", w.Name)
	}
	return f(w.Raw, env)
}

// begin clips to the rect (upstream start_draw); end draws the debug frame and restores.
func begin(c *render.Canvas, r theme.Rect) {
	c.Push(r.X, r.Y, r.Width, r.Height)
}

func end(c *render.Canvas, w *theme.Widget) {
	if w.DebugFrame {
		r := w.Rect
		c.DebugFrame(r.X, r.Y, r.Width, r.Height)
	}
	c.Pop()
}
