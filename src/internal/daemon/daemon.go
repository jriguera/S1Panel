package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"syscall"
	"time"

	"s1panel/internal/api"
	"s1panel/internal/config"
	"s1panel/internal/engine"
	"s1panel/internal/icons"
	"s1panel/internal/lcd"
	"s1panel/internal/led"
	"s1panel/internal/render"
	"s1panel/internal/theme"
)

// Version is reported by GET /v1/status (set by main).
var Version = "dev"

// Daemon is the running service. All fields are owned by the Run goroutine; the API
// reaches them only through cmds (plan §4.3 concurrency).
type Daemon struct {
	cfgPath   string
	themeArg  string // --theme flag
	log       *slog.Logger
	cfg       *config.Config
	th        *theme.Theme
	themeName string // name or path of the active theme
	sensors   map[string]sensorInst
	fonts     *render.Fonts
	icons     *icons.Resolver
	lcdWorker *lcd.Worker
	lcdPort   string
	ledWorker *led.Worker
	ledPath   string
	leds      ledMux
	eng       *engine.Engine
	apiTheme  string // theme chosen through the API; cleared by reload, lost on restart
	started   time.Time
	lastLoad  *api.ReloadInfo
	cmds      chan func()
	srv       *api.Server

	// ListenOverride replaces api.listen (the --listen flag); set before Run.
	ListenOverride string
}

// New loads everything; any error here is fatal (nothing is running yet).
func New(cfgPath, themeArg string, log *slog.Logger) (*Daemon, error) {
	if log == nil {
		log = slog.Default()
	}
	d := &Daemon{
		cfgPath:  cfgPath,
		themeArg: themeArg,
		log:      log,
		sensors:  map[string]sensorInst{},
		started:  time.Now(),
		cmds:     make(chan func()),
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	d.cfg = cfg
	th, name, err := d.loadTheme(cfg, d.pickTheme(cfg))
	if err != nil {
		return nil, err
	}
	if err := d.swapSensors(cfg); err != nil {
		return nil, err
	}
	d.th, d.themeName = th, name
	d.fonts = render.NewFonts(cfg.Fonts)
	d.icons = NewIcons(cfg, d.log)
	d.setLEDConfig()
	d.openDevices()
	d.buildEngine(nil, false)
	return d, nil
}

// NewIcons builds the icon resolver from config.icons (plan §6).
func NewIcons(cfg *config.Config, log *slog.Logger) *icons.Resolver {
	return &icons.Resolver{Dirs: cfg.Icons.Dirs, Cache: cfg.Icons.Cache, Online: cfg.Icons.Online, Log: log}
}

// pickTheme: --theme flag, then themes.default. API choices never survive a reload.
func (d *Daemon) pickTheme(cfg *config.Config) string {
	if d.themeArg != "" {
		return d.themeArg
	}
	return cfg.Themes.Default
}

func (d *Daemon) themeSource() string {
	switch {
	case d.apiTheme != "":
		return "api"
	case d.themeArg != "":
		return "flag"
	}
	return "config"
}

// loadTheme is the same validation as `s1panel check`.
func (d *Daemon) loadTheme(cfg *config.Config, name string) (*theme.Theme, string, error) {
	p, err := ResolveTheme(cfg, name)
	if err != nil {
		return nil, "", err
	}
	th, err := theme.Load(p)
	if err != nil {
		return nil, "", err
	}
	if errs, _ := th.Validate(); len(errs) > 0 {
		return nil, "", &api.Error{Code: 422, Message: "theme " + p + " is invalid", Details: errs}
	}
	return th, name, nil
}

// setLEDConfig loads the config layer; unset fields ("" / 0) defer to the theme.
func (d *Daemon) setLEDConfig() {
	s := ledSetting{Intensity: d.cfg.LED.Intensity, Speed: d.cfg.LED.Speed}
	if d.cfg.LED.Theme != "" {
		t, err := led.ParseTheme(d.cfg.LED.Theme)
		if err != nil {
			d.log.Error("led.theme ignored", "err", err)
		} else {
			s.Theme = int(t)
		}
	}
	d.leds.setConfig(s)
}

// buildEngine (re)creates the engine; keep is the screen id to stay on, if any.
// paused carries the API rotation pause over a theme switch.
func (d *Daemon) buildEngine(keep *float64, paused bool) {
	o := engine.Options{
		Theme:   d.th,
		Sensors: d.sensorMap(),
		Fonts:   d.fonts,
		MinTime: d.cfg.Engine.MinScreenTime,
		Width:   d.cfg.LCD.Width,
		Height:  d.cfg.LCD.Height,
		Log:     d.log,
		Icons:   d.icons,
	}
	if d.lcdWorker != nil {
		o.LCD = d.lcdWorker // avoid a typed-nil interface
	}
	if d.cfg.LED.Enabled {
		o.LED = &d.leds // screen led_config goes through the precedence mux
	}
	d.leds.clearScreen() // the new engine applies its first screen's led_config
	now := time.Now()
	d.eng = engine.New(o, now)
	d.eng.SetPaused(paused)
	if keep != nil {
		d.eng.Rotation().SelectID(*keep, now)
	}
}

func (d *Daemon) currentID() *float64 {
	if d.eng == nil {
		return nil
	}
	if s := d.eng.Rotation().Current(); s != nil {
		id := s.ID
		return &id
	}
	return nil
}

// Reload implements plan §4.2. On any error the old state keeps running.
// It must run on the engine goroutine (or before Run).
func (d *Daemon) reloadNow() error {
	info, err := d.reload()
	d.lastLoad = &info
	return err
}

func (d *Daemon) reload() (api.ReloadInfo, error) {
	info := api.ReloadInfo{Time: time.Now()}
	fail := func(err error) (api.ReloadInfo, error) {
		d.log.Error("reload failed, keeping current config", "err", err)
		info.Errors = errDetails(err)
		return info, err
	}
	cfg, err := config.Load(d.cfgPath)
	if err != nil {
		return fail(err)
	}
	th, name, err := d.loadTheme(cfg, d.pickTheme(cfg))
	if err != nil {
		return fail(err)
	}
	if err := d.swapSensors(cfg); err != nil {
		return fail(err)
	}
	keep := d.currentID()
	devChanged := !reflect.DeepEqual(d.cfg.LCD, cfg.LCD) || !reflect.DeepEqual(d.cfg.LED, cfg.LED)
	fontsChanged := !reflect.DeepEqual(d.cfg.Fonts, cfg.Fonts)
	d.cfg, d.th, d.themeName = cfg, th, name
	// A reload goes back to the config: API theme, LED and pause choices are dropped.
	d.apiTheme = ""
	d.leds.clearOverride()
	if fontsChanged {
		d.fonts = render.NewFonts(cfg.Fonts)
	}
	if !reflect.DeepEqual(d.icons.Dirs, cfg.Icons.Dirs) || d.icons.Cache != cfg.Icons.Cache || d.icons.Online != cfg.Icons.Online {
		d.icons = NewIcons(cfg, d.log)
	}
	d.setLEDConfig()
	if devChanged {
		d.closeDevices()
		d.openDevices()
	} else {
		d.leds.resend() // LED settings are re-sent
	}
	d.buildEngine(keep, false)
	info.OK = true
	info.Summary = fmt.Sprintf("%d sensors, %d screens, devices %s, fonts %s",
		len(d.sensors), len(th.Screens), changed(devChanged, "reopened"), changed(fontsChanged, "reset"))
	d.log.Info("reload ok", "summary", info.Summary)
	return info, nil
}

func changed(b bool, what string) string {
	if b {
		return what
	}
	return "unchanged"
}

// Run loops until ctx is done or SIGINT/SIGTERM; SIGHUP reloads.
func (d *Daemon) Run(ctx context.Context) error {
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGHUP, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sig)
	defer d.shutdown()

	if err := d.startAPI(); err != nil {
		d.log.Error("api not started, running without it", "err", err)
	}
	poll := time.NewTicker(d.cfg.Engine.Poll)
	defer poll.Stop()
	d.log.Info("running", "theme", d.th.Path, "poll", d.cfg.Engine.Poll)
	d.eng.Step(time.Now())
	for {
		old := d.cfg.Engine.Poll
		select {
		case <-ctx.Done():
			return nil
		case s := <-sig:
			if s != syscall.SIGHUP {
				d.log.Info("stopping", "signal", s.String())
				return nil
			}
			oldAPI := d.cfg.API
			if d.reloadNow() == nil && d.cfg.API != oldAPI {
				d.restartAPI()
			}
		case f := <-d.cmds:
			f()
		case now := <-poll.C:
			d.eng.Step(now)
		}
		if d.cfg.Engine.Poll != old {
			poll.Reset(d.cfg.Engine.Poll)
		}
	}
}

func (d *Daemon) startAPI() error {
	if !d.cfg.API.Enabled {
		d.log.Info("api disabled")
		return nil
	}
	acfg := d.cfg.API
	if d.ListenOverride != "" {
		acfg.Listen = d.ListenOverride
	}
	srv, err := api.Listen(acfg, d, d.log)
	if err != nil {
		return err
	}
	d.srv = srv
	return nil
}

// restartAPI is called from the Run goroutine after api.* changed on reload. The old
// server is shut down in the background: its in-flight handlers wait on d.cmds.
func (d *Daemon) restartAPI() {
	old := d.srv
	d.srv = nil
	if old != nil {
		old.StopAccepting()
		go old.Close()
		api.RemoveSocket(old.Socket())
	}
	if err := d.startAPI(); err != nil {
		d.log.Error("api restart failed", "err", err)
	}
}

func (d *Daemon) shutdown() {
	if d.srv != nil {
		go d.srv.Close() // handlers blocked on d.cmds get their context cancelled
		api.RemoveSocket(d.srv.Socket())
	}
	d.closeDevices()
	for _, s := range d.sensors {
		s.s.Stop()
	}
	d.sensors = map[string]sensorInst{}
}

// errDetails flattens an error into the API "details" list.
func errDetails(err error) []string {
	if e, ok := err.(*api.Error); ok {
		return append([]string{e.Message}, e.Details...)
	}
	return strings.Split(err.Error(), "\n")
}
