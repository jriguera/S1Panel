package daemon

import (
	"strings"
	"sync"

	"s1panel/internal/led"
)

type ledApplier interface {
	Apply(theme, intensity, speed int)
}

// ledSetting is an LED setting; a 0 field is "not set" by that layer.
type ledSetting struct {
	Theme     int
	Intensity int
	Speed     int
}

// fallbackLED fills fields no layer sets when nothing was sent yet.
var fallbackLED = ledSetting{int(led.Breathing), 3, 3}

// ledMux decides what the LED strip shows. Each field (theme, intensity, speed) is
// taken from the first layer that sets it:
//
//  1. API override  (PUT /v1/led; dropped by DELETE /v1/led, reload, restart)
//  2. config led.theme / led.intensity / led.speed (each optional)
//  3. theme JSON: the current screen's led_config
//
// A field no layer sets keeps the value last sent to the strip. If no layer sets
// anything, nothing is sent and the strip keeps its state. ledMux is the engine's
// LEDSink, so screen changes go through it.
type ledMux struct {
	mu       sync.Mutex
	sink     ledApplier // nil: strip not connected
	override ledSetting
	cfg      ledSetting
	screen   ledSetting
	last     *ledSetting // last value sent
}

// setSink connects the worker (nil-safe for a nil *led.Worker).
func (m *ledMux) setSink(w *led.Worker) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sink = nil
	if w != nil {
		m.sink = w
	}
}

// Apply is called by the engine with a screen led_config.
func (m *ledMux) Apply(theme, intensity, speed int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.screen = ledSetting{theme, intensity, speed}
	m.sendLocked()
}

// pick returns the first non-zero value and the index of its layer (-1: none).
func pick(vals ...int) (int, int) {
	for i, v := range vals {
		if v != 0 {
			return v, i
		}
	}
	return 0, -1
}

var layerNames = []string{"api", "config", "screen"}

// effectiveLocked merges the layers. ok is false when no layer sets any field.
func (m *ledMux) effectiveLocked() (s ledSetting, source string, ok bool) {
	base := fallbackLED
	if m.last != nil {
		base = *m.last
	}
	used := [3]bool{}
	field := func(o, c, sc, b int) int {
		v, i := pick(o, c, sc)
		if i < 0 {
			return b
		}
		used[i] = true
		return v
	}
	s.Theme = field(m.override.Theme, m.cfg.Theme, m.screen.Theme, base.Theme)
	s.Intensity = field(m.override.Intensity, m.cfg.Intensity, m.screen.Intensity, base.Intensity)
	s.Speed = field(m.override.Speed, m.cfg.Speed, m.screen.Speed, base.Speed)
	var names []string
	for i, u := range used {
		if u {
			names = append(names, layerNames[i])
		}
	}
	if len(names) == 0 {
		return s, "none", false
	}
	return s, strings.Join(names, "+"), true
}

func (m *ledMux) sendLocked() {
	s, _, ok := m.effectiveLocked()
	if !ok || m.sink == nil {
		return
	}
	m.sink.Apply(s.Theme, s.Intensity, s.Speed)
	m.last = &s
}

// effective returns the merged setting and its sources, e.g. "api+config".
func (m *ledMux) effective() (ledSetting, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, src, _ := m.effectiveLocked()
	return s, src
}

// setConfig replaces the config layer (startup, reload).
func (m *ledMux) setConfig(s ledSetting) {
	m.mu.Lock()
	m.cfg = s
	m.mu.Unlock()
}

// clearScreen forgets the screen layer (new engine: the new theme's screens apply).
func (m *ledMux) clearScreen() {
	m.mu.Lock()
	m.screen = ledSetting{}
	m.mu.Unlock()
}

// patchOverride sets the non-zero fields of p in the API layer.
func (m *ledMux) patchOverride(p ledSetting) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.Theme != 0 {
		m.override.Theme = p.Theme
	}
	if p.Intensity != 0 {
		m.override.Intensity = p.Intensity
	}
	if p.Speed != 0 {
		m.override.Speed = p.Speed
	}
}

// clearOverride drops the API layer.
func (m *ledMux) clearOverride() {
	m.mu.Lock()
	m.override = ledSetting{}
	m.mu.Unlock()
}

// resend sends the merged setting again (if any layer sets something).
func (m *ledMux) resend() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sendLocked()
}
