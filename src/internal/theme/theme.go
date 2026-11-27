// Package theme parses s1panel theme files. This package is the compatibility contract
// (plan §3.1): theme JSON files from upstream must load unchanged.
package theme

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"
)

type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type LEDConfig struct {
	Theme     float64 `json:"theme"`
	Intensity float64 `json:"intensity"`
	Speed     float64 `json:"speed"`
}

// Effective applies the upstream `|| 4`, `|| 3`, `|| 3` defaults.
func (l LEDConfig) Effective() (theme, intensity, speed int) {
	return OrDefault(int(l.Theme), 4), OrDefault(int(l.Intensity), 3), OrDefault(int(l.Speed), 3)
}

// Widget holds the common widget fields. Raw is the full JSON object, so widget
// implementations can decode their own fields.
type Widget struct {
	ID         float64         `json:"id"`
	Group      any             `json:"group"`
	Name       string          `json:"name"`
	Rect       Rect            `json:"rect"`
	Sensor     bool            `json:"sensor"`
	Value      any             `json:"value"`
	Format     string          `json:"format"`
	Refresh    float64         `json:"refresh"`
	DebugFrame bool            `json:"debug_frame"`
	Raw        json.RawMessage `json:"-"`
}

// ValueString renders a static widget value like JS string coercion.
func (w *Widget) ValueString() string {
	switch v := w.Value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return FormatNumber(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

// SensorName is the sensor instance name the widget samples, or "" for a static value.
func (w *Widget) SensorName() string {
	if !w.Sensor || w.Refresh == 0 {
		return ""
	}
	s, _ := w.Value.(string)
	return s
}

func (w *Widget) RefreshDuration() time.Duration {
	return time.Duration(w.Refresh * float64(time.Millisecond))
}

func (w *Widget) UnmarshalJSON(b []byte) error {
	type plain Widget
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*w = Widget(p)
	w.Raw = append(json.RawMessage(nil), b...)
	return nil
}

type Screen struct {
	ID         float64    `json:"id"`
	Name       string     `json:"name"`
	Duration   float64    `json:"duration"`
	Enabled    *bool      `json:"enabled"`
	Background string     `json:"background"`
	Wallpaper  string     `json:"wallpaper"`
	LEDConfig  *LEDConfig `json:"led_config"`
	Widgets    []Widget   `json:"widgets"`
}

// IsEnabled: only an explicit false disables a screen.
func (s *Screen) IsEnabled() bool { return s.Enabled == nil || *s.Enabled }

// Rotates reports whether the screen ever rotates away (truthy duration).
func (s *Screen) Rotates() bool { return s.Duration != 0 }

// HoldTime is how long the screen stays, with the minimum applied.
func (s *Screen) HoldTime(min time.Duration) time.Duration {
	d := time.Duration(s.Duration * float64(time.Millisecond))
	if d > min {
		return d
	}
	return min
}

type Theme struct {
	Orientation string   `json:"orientation"`
	Refresh     string   `json:"refresh"`
	Screens     []Screen `json:"screens"`

	Path string `json:"-"`
}

func (t *Theme) Portrait() bool { return t.Orientation == "portrait" }

// Parse decodes a theme and sorts screens and their widgets by id (stable).
func Parse(b []byte) (*Theme, error) {
	var t Theme
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	sort.SliceStable(t.Screens, func(i, j int) bool { return t.Screens[i].ID < t.Screens[j].ID })
	for i := range t.Screens {
		w := t.Screens[i].Widgets
		sort.SliceStable(w, func(a, b int) bool { return w[a].ID < w[b].ID })
	}
	return &t, nil
}

func Load(path string) (*Theme, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	t.Path = path
	return t, nil
}

// Validate returns structural problems (fatal) and warnings.
func (t *Theme) Validate() (errs, warnings []string) {
	switch t.Orientation {
	case "portrait", "landscape":
	case "":
		warnings = append(warnings, "orientation missing, using landscape")
	default:
		errs = append(errs, fmt.Sprintf("unknown orientation %q", t.Orientation))
	}
	switch t.Refresh {
	case "update", "redraw":
	case "row", "column", "gridx", "gridy":
		warnings = append(warnings, fmt.Sprintf("refresh %q is not implemented (no-op)", t.Refresh))
	case "":
		warnings = append(warnings, "refresh missing")
	default:
		errs = append(errs, fmt.Sprintf("unknown refresh %q", t.Refresh))
	}
	if len(t.Screens) == 0 {
		errs = append(errs, "theme has no screens")
	}
	return errs, warnings
}
