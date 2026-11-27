// Command s1panel drives the AceMagic S1 LCD and LED strip.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"s1panel/internal/api"
	"s1panel/internal/config"
	"s1panel/internal/daemon"
	"s1panel/internal/lcd"
	"s1panel/internal/led"
	"s1panel/internal/render"
	"s1panel/internal/sensors"
	"s1panel/internal/theme"
)

var version = "dev"

func main() {
	daemon.Version = version
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = `usage: s1panel [flags] [COMMAND ...]

With no command s1panel runs the daemon, unless one already answers on api.listen:
then it acts as a client and prints the status. --server / --client force the mode.

flags:
  --config FILE    config file (default /etc/s1panel/config.yaml)
  --server         always run the daemon
  --client         always act as a client (error if no daemon answers)
  --listen ADDR    API address to use, socket path or host:port (default api.listen)
  --token T        bearer token for the client (default api.token, env S1PANEL_TOKEN)
  --theme NAME     daemon: theme name or path (default themes.default)
  --debug          daemon: debug logging
  --json           client: print raw JSON

tools: check | render | icons | version   (s1panel TOOL -h for flags)

` + clientUsage

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "version":
			fmt.Fprintln(stdout, "s1panel", version)
			return 0
		case "check":
			return check(args[1:], stdout, stderr)
		case "render":
			return renderCmd(args[1:], stdout, stderr)
		case "icons":
			return iconsCmd(args[1:], stdout, stderr)
		}
	}
	return mainCmd(args, stdout, stderr)
}

var resolveTheme = daemon.ResolveTheme

// mainCmd is the daemon or the client, chosen by flags or by probing api.listen.
func mainCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("s1panel", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	cfgPath := fs.String("config", "/etc/s1panel/config.yaml", "")
	server := fs.Bool("server", false, "")
	client := fs.Bool("client", false, "")
	listen := fs.String("listen", "", "")
	token := fs.String("token", os.Getenv("S1PANEL_TOKEN"), "")
	themeArg := fs.String("theme", "", "")
	debug := fs.Bool("debug", false, "")
	asJSON := fs.Bool("json", false, "")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if *server && *client {
		fmt.Fprintln(stderr, "s1panel: --server and --client are exclusive")
		return 2
	}
	if len(rest) > 0 && !clientCommands[rest[0]] {
		fmt.Fprintf(stderr, "s1panel: unknown command %q\n\n%s", rest[0], usage)
		return 2
	}
	if *server && len(rest) > 0 {
		fmt.Fprintf(stderr, "s1panel: %q is a client command; drop --server\n", rest[0])
		return 2
	}

	// The API address and token come from flags, else the config, else the default.
	acfg := config.API{Enabled: true, Listen: config.DefaultListen}
	cfg, cfgErr := config.Load(*cfgPath)
	if cfgErr == nil {
		acfg = cfg.API
	}
	if *listen != "" {
		acfg.Listen = *listen
	}
	if *token == "" {
		*token = acfg.Token
	}
	network, addr, err := acfg.Addr()
	if err != nil && !*server {
		fmt.Fprintln(stderr, "s1panel:", err)
		return 2
	}

	asClient := *client || len(rest) > 0
	if !*server && !*client && len(rest) == 0 {
		// auto: a live daemon makes us a client, anything else starts the daemon
		asClient = acfg.Enabled && err == nil && api.Probe(network, addr)
		if asClient {
			rest = []string{"status"}
		}
	}
	if asClient {
		if len(rest) == 0 {
			rest = []string{"status"}
		}
		return clientCmd(api.NewClient(network, addr, *token), rest, *asJSON, stdout, stderr)
	}
	return serverCmd(*cfgPath, *listen, *themeArg, *debug, stderr)
}

func serverCmd(cfgPath, listen, themeArg string, debug bool, stderr io.Writer) int {
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)
	d, err := daemon.New(cfgPath, themeArg, log)
	if err != nil {
		log.Error("startup failed", "err", err)
		return 1
	}
	d.ListenOverride = listen
	if err := d.Run(context.Background()); err != nil {
		log.Error("stopped", "err", err)
		return 1
	}
	return 0
}

func check(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "/etc/s1panel/config.yaml", "config file")
	themeArg := fs.String("theme", "", "theme name or path (default: themes.default)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	failed := false
	fail := func(f string, a ...any) { failed = true; fmt.Fprintf(stdout, "ERROR  "+f+"\n", a...) }
	warn := func(f string, a ...any) { fmt.Fprintf(stdout, "WARN   "+f+"\n", a...) }
	ok := func(f string, a ...any) { fmt.Fprintf(stdout, "OK     "+f+"\n", a...) }

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fail("config: %v", err)
		return 1
	}
	ok("config %s", cfg.Path)
	lcdPort := ""
	if cfg.LCD.Enabled {
		if dev, err := lcd.Find(cfg.LCD.Device, cfg.LCD.VendorID, cfg.LCD.ProductID); err != nil {
			warn("lcd: %v", err)
		} else {
			lcdPort = dev.Port
			ok("lcd: %s resolves to usb %s (%s)", cfg.LCD.Device, dev.Port, dev.Node())
		}
	} else {
		ok("lcd: disabled")
	}
	if cfg.LED.Enabled {
		path, cands, err := led.Find(cfg.LED.Device, cfg.LED.VendorID, cfg.LED.ProductID, cfg.LED.USBPath, lcdPort)
		for _, c := range cands {
			ok("led candidate: %s (usb %s, hints %v)", c.Name, c.USB.Port, c.Hints)
		}
		if err != nil {
			warn("led: %v", err)
		} else {
			ok("led: %s resolves to %s", cfg.LED.Device, path)
		}
	} else {
		ok("led: control disabled (led.enabled: false)")
	}

	names := map[string]bool{}
	env := sensors.Env{ScriptsDir: cfg.ScriptsDir}
	for i, e := range cfg.Sensors {
		node := e.Node
		s, err := sensors.New(e.Type, &node, env)
		if err != nil {
			fail("sensors[%d] (%s): %v", i, e.Type, err)
			continue
		}
		if names[s.Name()] {
			fail("sensors[%d]: duplicate instance name %q", i, s.Name())
		}
		names[s.Name()] = true
		s.Stop()
	}
	ok("%d sensors configured (types available: %s)", len(names), strings.Join(sensors.Types(), ", "))

	path, err := resolveTheme(cfg, *themeArg)
	if err != nil {
		fail("%v", err)
		return 1
	}
	th, err := theme.Load(path)
	if err != nil {
		fail("theme: %v", err)
		return 1
	}
	errs, warns := th.Validate()
	for _, e := range errs {
		fail("theme: %s", e)
	}
	for _, w := range warns {
		warn("theme: %s", w)
	}
	enabled := 0
	for _, s := range th.Screens {
		if s.IsEnabled() {
			enabled++
		}
		for _, w := range s.Widgets {
			if n := w.SensorName(); n != "" && !names[n] {
				warn("screen %v %q widget %v: sensor %q is not configured (widget skipped)", s.ID, s.Name, w.ID, n)
			}
		}
	}
	ok("theme %s: %s, %d screens (%d enabled)", path, th.Orientation, len(th.Screens), enabled)

	fams := map[string]bool{cfg.Fonts.Fallback: true}
	for _, s := range th.Screens {
		for _, w := range s.Widgets {
			var f struct {
				Font string `json:"font"`
			}
			if json.Unmarshal(w.Raw, &f) == nil && f.Font != "" {
				if spec, err := render.ParseFont(f.Font); err == nil {
					fams[spec.Family] = true
				}
			}
		}
	}
	list := make([]string, 0, len(fams))
	for k := range fams {
		if k != "" {
			list = append(list, k)
		}
	}
	fonts := render.NewFonts(cfg.Fonts)
	for _, fam := range list {
		p, err := fonts.Resolve(fam)
		switch {
		case err != nil:
			warn("font %q: %v", fam, err)
		case render.IsEmbedded(p):
			ok("font %q: %s (embedded, not found in fonts.dirs)", fam, p)
		default:
			ok("font %q: %s", fam, p)
		}
	}
	if failed {
		return 1
	}
	return 0
}
