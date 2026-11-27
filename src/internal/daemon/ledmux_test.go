package daemon

import "testing"

type rec struct{ last [3]int }

func (r *rec) Apply(t, i, s int) { r.last = [3]int{t, i, s} }

func TestLEDMux(t *testing.T) {
	r := &rec{}
	m := &ledMux{sink: r}

	// Nothing set anywhere: nothing is sent, the strip keeps its state.
	m.resend()
	if _, src := m.effective(); src != "none" || r.last != [3]int{} {
		t.Fatal("must not send without any layer", src, r.last)
	}

	// Theme JSON only.
	m.Apply(2, 2, 2)
	if s, src := m.effective(); r.last != [3]int{2, 2, 2} || src != "screen" || s.Theme != 2 {
		t.Error("screen only", s, src, r.last)
	}

	// Config overrides the theme field by field; unset config fields keep the theme's.
	m.setConfig(ledSetting{Intensity: 5})
	m.resend()
	if _, src := m.effective(); r.last != [3]int{2, 5, 2} || src != "config+screen" {
		t.Error("config intensity over screen", src, r.last)
	}
	m.Apply(4, 1, 4) // next screen: its intensity still loses to the config
	if r.last != [3]int{4, 5, 4} {
		t.Error("config must win over a new screen", r.last)
	}

	// API overrides both, also field by field, and patches accumulate.
	m.patchOverride(ledSetting{Theme: 1})
	m.patchOverride(ledSetting{Speed: 3})
	m.resend()
	if _, src := m.effective(); r.last != [3]int{1, 5, 3} || src != "api+config" {
		t.Error("api over config and screen", src, r.last)
	}
	m.Apply(2, 2, 2) // screen change while overridden: only screen-owned fields move
	if r.last != [3]int{1, 5, 3} {
		t.Error("api/config fields must not change on a screen change", r.last)
	}

	// Reset: config, then the latest screen.
	m.clearOverride()
	m.resend()
	if _, src := m.effective(); r.last != [3]int{2, 5, 2} || src != "config+screen" {
		t.Error("reset must fall back to config then screen", src, r.last)
	}

	// New theme without led_config: fields nobody sets keep the last value sent.
	m.clearScreen()
	m.resend()
	if s, src := m.effective(); r.last != [3]int{2, 5, 2} || src != "config" || s.Theme != 2 {
		t.Error("unset fields must keep the last value", s, src, r.last)
	}
}
