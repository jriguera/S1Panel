package engine

import (
	"testing"
	"time"

	"s1panel/internal/config"
	"s1panel/internal/lcd"
	"s1panel/internal/render"
	"s1panel/internal/theme"
)

type fakeLCD struct {
	busy bool
	jobs []lcd.Job
}

func (f *fakeLCD) Busy() bool { return f.busy }
func (f *fakeLCD) Submit(j lcd.Job) bool {
	if f.busy {
		return false
	}
	f.jobs = append(f.jobs, j)
	return true
}

type fakeLED struct{ calls [][3]int }

func (f *fakeLED) Apply(t, i, s int) { f.calls = append(f.calls, [3]int{t, i, s}) }

func testFonts(t *testing.T) *render.Fonts {
	t.Helper()
	return render.NewFonts(config.Fonts{Families: config.DefaultFamilies(), Fallback: "Arial"}) // embedded
}

const engineTheme = `{"orientation":"landscape","screens":[
 {"id":1,"duration":1000,"led_config":{"theme":3,"intensity":2,"speed":0},
  "widgets":[{"id":1,"name":"text","rect":{"x":0,"y":0,"width":50,"height":20},"value":"hi"},
             {"id":2,"name":"nope","rect":{"x":0,"y":0,"width":5,"height":5}},
             {"id":3,"name":"text","sensor":true,"refresh":1000,"value":"missing","rect":{"x":0,"y":0,"width":5,"height":5}}]},
 {"id":2,"duration":1000,"widgets":[]}]}`

func TestEngineFlow(t *testing.T) {
	th, err := theme.Parse([]byte(engineTheme))
	if err != nil {
		t.Fatal(err)
	}
	l, led := &fakeLCD{}, &fakeLED{}
	t0 := time.Unix(1000, 0)
	e := New(Options{Theme: th, Fonts: testFonts(t), LCD: l, LED: led}, t0)

	e.Step(t0)
	if len(l.jobs) != 1 || !l.jobs[0].Redraw || l.jobs[0].Orientation == nil || len(l.jobs[0].Reports) != lcd.ChunkCount {
		t.Fatalf("first step must be oriented full redraw: %+v", len(l.jobs))
	}
	if len(led.calls) != 1 || led.calls[0] != [3]int{3, 2, 3} {
		t.Errorf("led at startup: %v", led.calls)
	}

	e.Step(t0.Add(100 * time.Millisecond))
	if len(l.jobs) != 1 {
		t.Error("unchanged screen must not submit")
	}

	l.busy = true
	e.Step(t0.Add(1500 * time.Millisecond)) // rotates to screen 2 while busy
	l.busy = false
	if len(led.calls) != 1 {
		t.Error("screen without led_config must keep LEDs")
	}
	e.Step(t0.Add(1600 * time.Millisecond))
	if len(l.jobs) != 2 || !l.jobs[1].Redraw || l.jobs[1].Orientation != nil {
		t.Error("pending redraw must flush once device is free, without orientation")
	}
}

func TestSkipUnchangedFrames(t *testing.T) {
	th, err := theme.Parse([]byte(`{"orientation":"landscape","screens":[{"id":1,"widgets":[
		{"id":1,"name":"text","rect":{"x":0,"y":0,"width":50,"height":20},"value":"hi"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1000, 0)
	e := New(Options{Theme: th, Fonts: testFonts(t), LCD: &fakeLCD{}}, t0)
	e.Step(t0)
	first := e.lastPaint
	e.Step(t0.Add(time.Second))
	if !e.lastPaint.Equal(first) {
		t.Error("unchanged inputs must not repaint")
	}
	e.Step(t0.Add(maxSkip))
	if e.lastPaint.Equal(first) {
		t.Error("must repaint after maxSkip")
	}
}
