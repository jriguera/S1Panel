package daemon

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"s1panel/internal/api"
	"s1panel/internal/led"
	"s1panel/internal/render"
	"s1panel/internal/theme"
)

var _ api.Backend = (*Daemon)(nil)

// call runs f in the Run goroutine, between two frames.
func call[T any](ctx context.Context, d *Daemon, f func() (T, error)) (T, error) {
	var zero T
	type result struct {
		v   T
		err error
	}
	reply := make(chan result, 1)
	select {
	case d.cmds <- func() { v, err := f(); reply <- result{v, err} }:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	select {
	case r := <-reply:
		return r.v, r.err
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

func (d *Daemon) Status(ctx context.Context) (api.Status, error) {
	return call(ctx, d, func() (api.Status, error) {
		up := time.Since(d.started).Truncate(time.Second)
		s := api.Status{
			Version:       Version,
			Uptime:        up.String(),
			UptimeSeconds: int64(up.Seconds()),
			Theme:         api.ThemeRef{Name: d.themeName, Path: d.th.Path, Orientation: d.th.Orientation, Source: d.themeSource()},
			Paused:        d.eng.Rotation().Paused,
			LCD:           api.Device{Enabled: d.cfg.LCD.Enabled, Device: d.lcdPort, Connected: d.lcdWorker != nil},
			LED:           api.LEDStatus{Device: api.Device{Enabled: d.cfg.LED.Enabled, Device: d.ledPath, Connected: d.ledWorker != nil}},
			LastReload:    d.lastLoad,
		}
		if scr := d.eng.Rotation().Current(); scr != nil {
			s.Screen = &api.ScreenRef{ID: scr.ID, Name: scr.Name}
		}
		if d.cfg.LED.Enabled {
			st := d.ledState()
			s.LED.Settings = &st
		}
		return s, nil
	})
}

// Themes lists *.json files in themes.dirs (first dir wins for duplicate names). Files
// are parsed outside the engine goroutine.
func (d *Daemon) Themes(ctx context.Context) ([]api.ThemeInfo, error) {
	type snap struct {
		dirs   []string
		active string
	}
	sn, err := call(ctx, d, func() (snap, error) {
		return snap{append([]string(nil), d.cfg.Themes.Dirs...), d.th.Path}, nil
	})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []api.ThemeInfo{}
	for _, dir := range sn.dirs {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		sort.Strings(files)
		for _, p := range files {
			name := strings.TrimSuffix(filepath.Base(p), ".json")
			if seen[name] {
				continue
			}
			seen[name] = true
			ti := api.ThemeInfo{Name: name, Path: p, Active: samePath(p, sn.active)}
			th, err := theme.Load(p)
			if err != nil {
				ti.Error = err.Error()
			} else {
				ti.Orientation, ti.Screens = th.Orientation, len(th.Screens)
				if errs, _ := th.Validate(); len(errs) > 0 {
					ti.Error = strings.Join(errs, "; ")
				}
			}
			out = append(out, ti)
		}
	}
	return out, nil
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && aa == bb
}

func (d *Daemon) Theme(ctx context.Context) (api.ThemeChoice, error) {
	return call(ctx, d, func() (api.ThemeChoice, error) {
		return api.ThemeChoice{Name: d.themeName, Source: d.themeSource()}, nil
	})
}

// validThemeName accepts only plain names from themes.dirs (no paths).
func validThemeName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.HasSuffix(name, ".json") {
		return false
	}
	return !strings.ContainsAny(name, `/\`) && filepath.Base(name) == name
}

func (d *Daemon) SetTheme(ctx context.Context, name string) (api.ThemeChoice, error) {
	if !validThemeName(name) {
		return api.ThemeChoice{}, api.Errorf(http.StatusBadRequest, "theme must be a name from themes.dirs, not a path: %q", name)
	}
	return call(ctx, d, func() (api.ThemeChoice, error) {
		if _, err := ResolveTheme(d.cfg, name); err != nil {
			return api.ThemeChoice{}, api.Errorf(http.StatusNotFound, "%v", err)
		}
		if err := d.switchTheme(name); err != nil {
			return api.ThemeChoice{}, err
		}
		d.apiTheme = name
		return api.ThemeChoice{Name: d.themeName, Source: d.themeSource()}, nil
	})
}

func (d *Daemon) ResetTheme(ctx context.Context) (api.ThemeChoice, error) {
	return call(ctx, d, func() (api.ThemeChoice, error) {
		if err := d.switchTheme(d.pickTheme(d.cfg)); err != nil {
			return api.ThemeChoice{}, err
		}
		d.apiTheme = ""
		return api.ThemeChoice{Name: d.themeName, Source: d.themeSource()}, nil
	})
}

// switchTheme loads and validates name; on error the current theme stays (plan §4.2
// steps 1 and 3 for the new theme only).
func (d *Daemon) switchTheme(name string) error {
	th, n, err := d.loadTheme(d.cfg, name)
	if err != nil {
		if _, ok := err.(*api.Error); ok {
			return err
		}
		return &api.Error{Code: http.StatusUnprocessableEntity, Message: "theme not loaded", Details: []string{err.Error()}}
	}
	keep := d.currentID()
	d.th, d.themeName = th, n
	d.buildEngine(keep, d.eng.Rotation().Paused)
	d.log.Info("theme switched", "theme", n, "path", th.Path)
	return nil
}

func (d *Daemon) Reload(ctx context.Context) (api.ReloadInfo, error) {
	return call(ctx, d, func() (api.ReloadInfo, error) {
		oldAPI := d.cfg.API
		info, err := d.reload()
		d.lastLoad = &info
		if err != nil {
			return info, &api.Error{Code: http.StatusUnprocessableEntity, Message: "reload failed, old config keeps running", Details: info.Errors}
		}
		if d.cfg.API != oldAPI {
			// Restarting here would make Shutdown wait on this very request; queue it.
			go func() { d.cmds <- d.restartAPI }()
		}
		return info, nil
	})
}

func (d *Daemon) ledState() api.LEDState {
	s, src := d.leds.effective()
	return api.LEDState{Theme: led.Theme(s.Theme).String(), Intensity: s.Intensity, Speed: s.Speed, Source: src}
}

func (d *Daemon) LED(ctx context.Context) (api.LEDState, error) {
	return call(ctx, d, func() (api.LEDState, error) {
		if !d.cfg.LED.Enabled {
			return api.LEDState{}, api.ErrLEDDisabled
		}
		return d.ledState(), nil
	})
}

// parseLEDTheme accepts a name or a number 1..5 (JSON numbers decode as float64).
func parseLEDTheme(v any) (int, error) {
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case float64:
		if t != float64(int(t)) {
			return 0, fmt.Errorf("theme %v is not an integer", t)
		}
		s = strconv.Itoa(int(t))
	default:
		return 0, fmt.Errorf("theme must be a name or a number")
	}
	th, err := led.ParseTheme(s)
	if err != nil || th < led.Rainbow || th > led.Auto {
		return 0, fmt.Errorf("theme %q: use rainbow, breathing, colors, off, auto or 1..5", s)
	}
	return int(th), nil
}

func (d *Daemon) SetLED(ctx context.Context, p api.LEDPatch) (api.LEDState, error) {
	var bad []string
	theme := 0
	if p.Theme != nil {
		t, err := parseLEDTheme(p.Theme)
		if err != nil {
			bad = append(bad, err.Error())
		}
		theme = t
	}
	for name, v := range map[string]*int{"intensity": p.Intensity, "speed": p.Speed} {
		if v != nil && (*v < 1 || *v > 5) {
			bad = append(bad, fmt.Sprintf("%s %d: must be 1..5", name, *v))
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return api.LEDState{}, &api.Error{Code: http.StatusBadRequest, Message: "invalid LED setting", Details: bad}
	}
	return call(ctx, d, func() (api.LEDState, error) {
		if !d.cfg.LED.Enabled {
			return api.LEDState{}, api.ErrLEDDisabled
		}
		s := ledSetting{Theme: theme} // only the given fields join the API layer
		if p.Intensity != nil {
			s.Intensity = *p.Intensity
		}
		if p.Speed != nil {
			s.Speed = *p.Speed
		}
		d.leds.patchOverride(s)
		d.leds.resend()
		return d.ledState(), nil
	})
}

func (d *Daemon) ResetLED(ctx context.Context) (api.LEDState, error) {
	return call(ctx, d, func() (api.LEDState, error) {
		if !d.cfg.LED.Enabled {
			return api.LEDState{}, api.ErrLEDDisabled
		}
		d.leds.clearOverride()
		d.leds.resend() // config values, then the screen led_config
		return d.ledState(), nil
	})
}

func (d *Daemon) Next(ctx context.Context) (api.ScreenRef, error) {
	return call(ctx, d, func() (api.ScreenRef, error) {
		now := time.Now()
		d.eng.Next(now)
		d.eng.Step(now)
		scr := d.eng.Rotation().Current()
		if scr == nil {
			return api.ScreenRef{}, api.Errorf(http.StatusConflict, "theme has no screens")
		}
		return api.ScreenRef{ID: scr.ID, Name: scr.Name}, nil
	})
}

func (d *Daemon) SetRotation(ctx context.Context, paused bool) (api.Rotation, error) {
	return call(ctx, d, func() (api.Rotation, error) {
		d.eng.SetPaused(paused)
		d.log.Info("rotation", "paused", paused)
		return api.Rotation{Paused: paused}, nil
	})
}

// Screenshot encodes the last frame in the logical (theme) orientation.
func (d *Daemon) Screenshot(ctx context.Context) ([]byte, error) {
	return call(ctx, d, func() ([]byte, error) {
		img := render.Logical(d.eng.Canvas().Image(), d.th.Portrait())
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	})
}
