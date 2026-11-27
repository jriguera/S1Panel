package theme

import (
	"testing"
	"time"
)

const sample = `{
  "orientation": "portrait",
  "refresh": "update",
  "unknown_top": 1,
  "screens": [
    {"id": 2, "name": "b", "duration": 0, "led_config": {"theme": 0, "intensity": 0, "speed": 5},
     "widgets": [
       {"id": 3, "name": "text", "rect": {"x": 0, "y": 0, "width": 10, "height": 10}, "value": "static", "font": "8px Arial"},
       {"id": 1, "name": "text", "sensor": true, "value": "clock", "format": "{0}", "refresh": 1000, "rect": {"x":1,"y":2,"width":3,"height":4}}
     ]},
    {"id": 1, "name": "a", "duration": 5000, "enabled": false, "widgets": []},
    {"id": 3, "name": "c", "duration": 20000, "enabled": null, "widgets": []}
  ]
}`

func TestParse(t *testing.T) {
	th, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if !th.Portrait() || th.Refresh != "update" {
		t.Error("top level")
	}
	if th.Screens[0].Name != "a" || th.Screens[1].Name != "b" || th.Screens[2].Name != "c" {
		t.Error("screens not sorted by id")
	}
	if th.Screens[0].IsEnabled() || !th.Screens[1].IsEnabled() || !th.Screens[2].IsEnabled() {
		t.Error("enabled")
	}
	b := th.Screens[1]
	if b.Rotates() {
		t.Error("duration 0 must not rotate")
	}
	if got := th.Screens[0].HoldTime(10 * time.Second); got != 10*time.Second {
		t.Errorf("min hold %v", got)
	}
	if got := th.Screens[2].HoldTime(10 * time.Second); got != 20*time.Second {
		t.Errorf("hold %v", got)
	}
	if lt, li, ls := b.LEDConfig.Effective(); lt != 4 || li != 3 || ls != 5 {
		t.Errorf("led || defaults %d %d %d", lt, li, ls)
	}
	if b.Widgets[0].ID != 1 || b.Widgets[1].ID != 3 {
		t.Error("widgets not sorted by id")
	}
	w := b.Widgets[0]
	if w.SensorName() != "clock" || w.RefreshDuration() != time.Second {
		t.Error("sensor widget")
	}
	if b.Widgets[1].SensorName() != "" || b.Widgets[1].ValueString() != "static" {
		t.Error("static widget")
	}
	if len(b.Widgets[1].Raw) == 0 || string(b.Widgets[1].Raw[:1]) != "{" {
		t.Error("raw json not kept")
	}
	if errs, _ := th.Validate(); len(errs) != 0 {
		t.Error(errs)
	}
}

func TestNumbers(t *testing.T) {
	for in, want := range map[float64]string{0: "0", 3: "3", 2.5: "2.5", -1: "-1", 1e6: "1000000"} {
		if got := FormatNumber(in); got != want {
			t.Errorf("FormatNumber(%v)=%q", in, got)
		}
	}
	if ToFixed(12.345, 0) != "12" || ToFixed(-0.4, 0) != "0" || ToFixed(33.333, 2) != "33.33" {
		t.Error("toFixed values")
	}
	if OrDefault(0, 225) != 225 || OrDefault("", "white") != "white" || OrDefault(7, 3) != 7 {
		t.Error("OrDefault")
	}
}
