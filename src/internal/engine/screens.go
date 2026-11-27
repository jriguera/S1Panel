package engine

import (
	"time"

	"s1panel/internal/theme"
)

// Rotation picks the active screen (plan §2.1 step 1). Screens are already sorted by id.
type Rotation struct {
	Screens []theme.Screen
	MinTime time.Duration

	Index  int
	Start  time.Time
	Paused bool
}

// NewRotation starts on the first enabled screen.
func NewRotation(screens []theme.Screen, minTime time.Duration, now time.Time) *Rotation {
	r := &Rotation{Screens: screens, MinTime: minTime, Start: now}
	r.Index = r.firstEnabled()
	return r
}

func (r *Rotation) firstEnabled() int {
	for i := range r.Screens {
		if r.Screens[i].IsEnabled() {
			return i
		}
	}
	return 0
}

func (r *Rotation) nextEnabled(from int) int {
	n := len(r.Screens)
	for i := 1; i <= n; i++ {
		j := (from + i) % n
		if r.Screens[j].IsEnabled() {
			return j
		}
	}
	return from
}

// Current returns the active screen, or nil if there are none.
func (r *Rotation) Current() *theme.Screen {
	if len(r.Screens) == 0 {
		return nil
	}
	return &r.Screens[r.Index]
}

// Tick advances the rotation and reports whether the screen changed.
func (r *Rotation) Tick(now time.Time) bool {
	if len(r.Screens) == 0 {
		return false
	}
	old := r.Index
	if !r.Screens[r.Index].IsEnabled() {
		r.Index = r.firstEnabled()
	}
	if len(r.Screens) > 1 {
		s := &r.Screens[r.Index]
		if s.Rotates() && now.Sub(r.Start) > s.HoldTime(r.MinTime) {
			if r.Paused {
				r.Start = now
			} else {
				r.Index = r.nextEnabled(r.Index)
			}
		}
	} else {
		r.Start = now
	}
	if r.Index != old {
		r.Start = now
		return true
	}
	return false
}

// Next jumps to the next enabled screen (API), reporting whether it changed.
func (r *Rotation) Next(now time.Time) bool {
	if len(r.Screens) == 0 {
		return false
	}
	old := r.Index
	r.Index = r.nextEnabled(r.Index)
	r.Start = now
	return r.Index != old
}

// SelectID makes the screen with the given id current (used on reload). It returns false
// if the id no longer exists or is disabled, leaving the first enabled screen selected.
func (r *Rotation) SelectID(id float64, now time.Time) bool {
	for i := range r.Screens {
		if r.Screens[i].ID == id && r.Screens[i].IsEnabled() {
			r.Index, r.Start = i, now
			return true
		}
	}
	r.Index, r.Start = r.firstEnabled(), now
	return false
}
