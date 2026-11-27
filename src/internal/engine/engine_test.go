package engine

import (
	"testing"
	"time"

	"s1panel/internal/theme"
)

func TestClamp(t *testing.T) {
	if got := (Rect{-5, -3, 20, 10}).Clamp(170, 320); got != (Rect{0, 0, 15, 7}) {
		t.Errorf("negative %v", got)
	}
	if got := (Rect{160, 310, 20, 20}).Clamp(170, 320); got != (Rect{160, 310, 10, 10}) {
		t.Errorf("overflow %v", got)
	}
	if !(Rect{200, 0, 10, 10}).Clamp(170, 320).Empty() {
		t.Error("outside must be empty")
	}
}

func TestToDevice(t *testing.T) {
	got := ToDevice(Rect{X: 10, Y: 20, W: 30, H: 40}, true, 170)
	if got != (Rect{X: 20, Y: 130, W: 40, H: 30}) {
		t.Errorf("%v", got)
	}
	if ToDevice(Rect{1, 2, 3, 4}, false, 170) != (Rect{1, 2, 3, 4}) {
		t.Error("landscape must be identity")
	}
}

func covers(t *testing.T, r Rect, parts []Rect) {
	t.Helper()
	area := 0
	for _, p := range parts {
		if p.W*p.H > 2048 || p.W > 255 || p.H > 255 {
			t.Errorf("chunk too big %v", p)
		}
		if p.X < r.X || p.Y < r.Y || p.X+p.W > r.X+r.W || p.Y+p.H > r.Y+r.H {
			t.Errorf("chunk outside %v", p)
		}
		area += p.W * p.H
	}
	if area != r.W*r.H {
		t.Errorf("area %d != %d for %v", area, r.W*r.H, r)
	}
}

func TestSplit(t *testing.T) {
	small := Rect{0, 0, 40, 40}
	if p := Split(small); len(p) != 1 || p[0] != small {
		t.Errorf("small %v", p)
	}
	for _, r := range []Rect{
		{0, 0, 320, 6},
		{0, 0, 320, 170},
		{5, 7, 100, 30},
		{0, 0, 1, 300},
	} {
		covers(t, r, Split(r))
	}
	// portrait 170x60 chart = device 60x170: 5 strips of 34 rows, not an 8-cell grid
	if p := Split(Rect{0, 0, 60, 170}); len(p) != 5 {
		t.Errorf("60x170 split into %d reports, want 5", len(p))
	}
}

func TestUpdateRegions(t *testing.T) {
	p := UpdateRegions(theme.Rect{X: 0, Y: 300, Width: 170, Height: 40}, true, 320, 170)
	covers(t, Rect{X: 300, Y: 0, W: 20, H: 170}, p)
}

type spec struct {
	id, duration float64
	enabled      bool
}

func screens(specs ...spec) []theme.Screen {
	out := make([]theme.Screen, len(specs))
	for i, s := range specs {
		out[i].ID = s.id
		out[i].Duration = s.duration
		if !s.enabled {
			f := false
			out[i].Enabled = &f
		}
	}
	return out
}

func TestRotation(t *testing.T) {
	t0 := time.Unix(0, 0)
	r := NewRotation(screens(spec{1, 5000, false}, spec{2, 5000, true}, spec{3, 20000, true}, spec{4, 0, true}), 10*time.Second, t0)
	if r.Current().ID != 2 {
		t.Fatalf("first enabled %v", r.Current().ID)
	}
	if r.Tick(t0.Add(10 * time.Second)) {
		t.Error("min time is strict >")
	}
	t1 := t0.Add(10*time.Second + time.Millisecond)
	if !r.Tick(t1) || r.Current().ID != 3 {
		t.Errorf("rotate to 3, got %v", r.Current().ID)
	}
	if r.Tick(t1.Add(15 * time.Second)) {
		t.Error("20s duration")
	}
	if !r.Tick(t1.Add(21*time.Second)) || r.Current().ID != 4 {
		t.Error("rotate to 4")
	}
	if r.Tick(t1.Add(24 * time.Hour)) {
		t.Error("duration 0 must stay forever")
	}
	if !r.Next(t1) || r.Current().ID != 2 {
		t.Error("next skips disabled and wraps")
	}
	r.Paused = true
	if r.Tick(t1.Add(time.Hour)) {
		t.Error("paused")
	}
	if !r.SelectID(3, t1) || r.Current().ID != 3 {
		t.Error("select")
	}
	if r.SelectID(1, t1) || r.Current().ID != 2 {
		t.Error("select disabled falls back to first enabled")
	}
	single := NewRotation(screens(spec{1, 1000, true}), 10*time.Second, t0)
	if single.Tick(t0.Add(time.Hour)) {
		t.Error("single screen never rotates")
	}
}
