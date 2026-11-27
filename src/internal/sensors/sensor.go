// Package sensors implements the theme-visible sensors (plan §3.2, §3.3, §4.1).
package sensors

import (
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Reading is what a widget gets: an already formatted string plus min/max.
type Reading struct {
	Value    string
	Min, Max float64
}

// Sensor is one configured instance. Sample is only called from the engine goroutine.
type Sensor interface {
	Name() string
	Sample(rate time.Duration, format string) Reading
	Stop()
}

// Env is what factories get from the daemon.
type Env struct {
	Now        func() time.Time
	Log        *slog.Logger
	ScriptsDir string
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

// Factory decodes its own settings from the YAML node of its sensors[] entry.
type Factory func(node *yaml.Node, env Env) (Sensor, error)

var (
	regMu    sync.RWMutex
	registry = map[string]Factory{}
)

// Register is called from init() in each sensor file.
func Register(typ string, f Factory) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := registry[typ]; dup {
		panic("sensors: duplicate type " + typ)
	}
	registry[typ] = f
}

// Types lists the registered sensor types.
func Types() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// New creates a sensor of the given type.
func New(typ string, node *yaml.Node, env Env) (Sensor, error) {
	regMu.RLock()
	f, ok := registry[typ]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unknown sensor type %q", typ)
	}
	return f(node, env)
}

// Throttle implements the upstream `!last || now - last > rate` rule.
type Throttle struct {
	last time.Time
}

// Due reports whether a new read is needed and, if so, records now as the last read.
func (t *Throttle) Due(now time.Time, rate time.Duration) bool {
	if t.last.IsZero() || now.Sub(t.last) > rate {
		t.last = now
		return true
	}
	return false
}

// History is a fixed-size ring pre-filled with "0" on the first push (upstream behaviour).
type History struct {
	size int
	vals []string
}

func NewHistory(size int) *History {
	return &History{size: size}
}

func (h *History) Push(v string) {
	if h.size <= 0 {
		return
	}
	if h.vals == nil {
		h.vals = make([]string, h.size)
		for i := range h.vals {
			h.vals[i] = "0"
		}
	}
	h.vals = append(h.vals[1:], v)
}

// Last returns the newest value, or "" before the first push.
func (h *History) Last() string {
	if len(h.vals) == 0 {
		return ""
	}
	return h.vals[len(h.vals)-1]
}

// Join is JS Array.join(): comma separated.
func (h *History) Join() string {
	return strings.Join(h.vals, ",")
}

func (h *History) Values() []string {
	return h.vals
}

var (
	placeholder = regexp.MustCompile(`\{([A-Za-z0-9_.]+)\}`)
	numeric     = regexp.MustCompile(`\{(\d+)\}`)
)

// Format replaces {key} tokens (keys made of [A-Za-z0-9_.]). Unknown keys render as ""
func Format(format string, lookup func(key string) (string, bool)) string {
	return placeholder.ReplaceAllStringFunc(format, func(m string) string {
		if v, ok := lookup(m[1 : len(m)-1]); ok {
			return v
		}
		return ""
	})
}

// FormatNumeric only replaces {N} tokens, like the upstream sensors using /{(\d+)}/g.
func FormatNumeric(format string, lookup func(n int) (string, bool)) string {
	return numeric.ReplaceAllStringFunc(format, func(m string) string {
		n, err := strconv.Atoi(m[1 : len(m)-1])
		if err != nil {
			return ""
		}
		if v, ok := lookup(n); ok {
			return v
		}
		return ""
	})
}
