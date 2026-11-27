package main

import (
	"flag"
	"fmt"
	"image/png"
	"io"
	"os"
	"time"

	"s1panel/internal/config"
	"s1panel/internal/daemon"
	"s1panel/internal/engine"
	"s1panel/internal/render"
	"s1panel/internal/sensors"
	"s1panel/internal/theme"
)

// buildSensors instantiates every configured sensor by instance name.
func buildSensors(cfg *config.Config) (map[string]sensors.Sensor, error) {
	out := map[string]sensors.Sensor{}
	env := sensors.Env{ScriptsDir: cfg.ScriptsDir}
	for i, e := range cfg.Sensors {
		node := e.Node
		s, err := sensors.New(e.Type, &node, env)
		if err != nil {
			return nil, fmt.Errorf("sensors[%d] (%s): %w", i, e.Type, err)
		}
		if out[s.Name()] != nil {
			return nil, fmt.Errorf("sensors[%d]: duplicate instance name %q", i, s.Name())
		}
		out[s.Name()] = s
	}
	return out, nil
}

// renderCmd draws one screen of the theme to a PNG (device-buffer layout, 320x170).
func renderCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "/etc/s1panel/config.yaml", "config file")
	themeArg := fs.String("theme", "", "theme name or path (default: themes.default)")
	screen := fs.Float64("screen", 0, "screen id (default: first enabled)")
	out := fs.String("out", "screen.png", "output PNG")
	logical := fs.Bool("logical", false, "write the logical (unrotated) view for portrait themes")
	wait := fs.Duration("wait", 2*time.Second, "time for icon downloads and async sensors before drawing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	die := func(f string, a ...any) int { fmt.Fprintf(stderr, "s1panel render: "+f+"\n", a...); return 1 }

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return die("%v", err)
	}
	path, err := resolveTheme(cfg, *themeArg)
	if err != nil {
		return die("%v", err)
	}
	th, err := theme.Load(path)
	if err != nil {
		return die("%v", err)
	}
	ss, err := buildSensors(cfg)
	if err != nil {
		return die("%v", err)
	}
	defer func() {
		for _, s := range ss {
			s.Stop()
		}
	}()
	now := time.Now()
	ic := daemon.NewIcons(cfg, nil)
	opts := engine.Options{Theme: th, Sensors: ss, Fonts: render.NewFonts(cfg.Fonts), Icons: ic}
	e := engine.New(opts, now)
	if *screen != 0 && !e.Rotation().SelectID(*screen, now) {
		return die("screen %v not found or disabled", *screen)
	}
	e.Rotation().Paused = true
	// a first pass starts icon downloads and async sensors; the second draws with them
	e.Step(now)
	time.Sleep(*wait)
	e = engine.New(opts, now)
	if *screen != 0 {
		e.Rotation().SelectID(*screen, now)
	}
	e.Rotation().Paused = true
	e.Step(time.Now())

	img := e.Canvas().Image()
	f, err := os.Create(*out)
	if err != nil {
		return die("%v", err)
	}
	defer f.Close()
	var src = render.Logical(img, th.Portrait() && *logical)
	if err := png.Encode(f, src); err != nil {
		return die("%v", err)
	}
	fmt.Fprintf(stdout, "wrote %s (screen %v)\n", *out, e.Rotation().Current().ID)
	return 0
}
