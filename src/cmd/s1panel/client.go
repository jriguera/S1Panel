package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"

	"s1panel/internal/api"
)

// clientCommands are the commands sent to a running daemon.
var clientCommands = map[string]bool{
	"status": true, "themes": true, "theme": true, "reload": true, "led": true,
	"next": true, "pause": true, "resume": true, "screenshot": true,
}

const clientUsage = `client commands (sent to the running daemon):
  status                         daemon, theme, screen, devices
  themes                         list installed themes
  theme [get]                    current theme
  theme set NAME                 switch theme (until reload/restart)
  theme reset                    back to themes.default
  reload                         re-read config and theme
  led [get]                      effective LED setting
  led set [--theme T] [--intensity N] [--speed N]
  led reset                      drop the API override
  next                           show the next screen
  pause | resume                 stop/start screen rotation
  screenshot [-o FILE]           save the current frame (default panel.png)
`

// clientCmd runs one client command (rest[0]) against c.
func clientCmd(c *api.Client, rest []string, asJSON bool, stdout, stderr io.Writer) int {
	ctx := context.Background()
	out := ctlOut{w: stdout, json: asJSON}

	err := func() error {
		cmd, sub := rest[0], rest[1:]
		switch cmd {
		case "status":
			var s api.Status
			if err := c.Do(ctx, "GET", "/v1/status", nil, &s); err != nil {
				return err
			}
			return out.print(s, func() { printStatus(stdout, s) })
		case "themes":
			var ts []api.ThemeInfo
			if err := c.Do(ctx, "GET", "/v1/themes", nil, &ts); err != nil {
				return err
			}
			return out.print(ts, func() {
				for _, t := range ts {
					mark := " "
					if t.Active {
						mark = "*"
					}
					line := fmt.Sprintf("%s %-24s %-9s %d screens", mark, t.Name, t.Orientation, t.Screens)
					if t.Error != "" {
						line += "  INVALID: " + t.Error
					}
					fmt.Fprintln(stdout, line)
				}
			})
		case "theme":
			var tc api.ThemeChoice
			var err error
			switch {
			case len(sub) == 0 || sub[0] == "get":
				err = c.Do(ctx, "GET", "/v1/theme", nil, &tc)
			case sub[0] == "set" && len(sub) == 2:
				err = c.Do(ctx, "PUT", "/v1/theme", map[string]string{"name": sub[1]}, &tc)
			case sub[0] == "reset":
				err = c.Do(ctx, "DELETE", "/v1/theme", nil, &tc)
			default:
				return usageErr("theme [get|set NAME|reset]")
			}
			if err != nil {
				return err
			}
			return out.print(tc, func() { fmt.Fprintf(stdout, "%s (%s)\n", tc.Name, tc.Source) })
		case "reload":
			var ri api.ReloadInfo
			if err := c.Do(ctx, "POST", "/v1/reload", nil, &ri); err != nil {
				return err
			}
			return out.print(ri, func() { fmt.Fprintln(stdout, "reloaded:", ri.Summary) })
		case "led":
			return ledCtl(ctx, c, out, sub)
		case "next":
			var sr api.ScreenRef
			if err := c.Do(ctx, "POST", "/v1/screens/next", nil, &sr); err != nil {
				return err
			}
			return out.print(sr, func() { fmt.Fprintf(stdout, "screen %v %s\n", sr.ID, sr.Name) })
		case "pause", "resume":
			var r api.Rotation
			if err := c.Do(ctx, "PUT", "/v1/screens/rotation", api.Rotation{Paused: cmd == "pause"}, &r); err != nil {
				return err
			}
			return out.print(r, func() {
				if r.Paused {
					fmt.Fprintln(stdout, "rotation paused")
				} else {
					fmt.Fprintln(stdout, "rotation running")
				}
			})
		case "screenshot":
			sfs := flag.NewFlagSet("screenshot", flag.ContinueOnError)
			sfs.SetOutput(stderr)
			o := sfs.String("o", "panel.png", "output file")
			if err := sfs.Parse(sub); err != nil {
				return usageErr("screenshot [-o FILE]")
			}
			png, err := c.Raw(ctx, "GET", "/v1/screen.png", nil)
			if err != nil {
				return err
			}
			if err := os.WriteFile(*o, png, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "wrote %s (%d bytes)\n", *o, len(png))
			return nil
		default:
			return usageErr("unknown command " + strconv.Quote(cmd))
		}
	}()
	if err == nil {
		return 0
	}
	var ue usageErr
	if errors.As(err, &ue) {
		fmt.Fprintf(stderr, "s1panel: %s\n\n%s", string(ue), clientUsage)
		return 2
	}
	var ae *api.Error
	if errors.As(err, &ae) {
		fmt.Fprintln(stderr, "s1panel:", ae.Message)
		for _, d := range ae.Details {
			fmt.Fprintln(stderr, "  -", d)
		}
		return 1
	}
	fmt.Fprintln(stderr, "s1panel:", err)
	return 1
}

func ledCtl(ctx context.Context, c *api.Client, out ctlOut, sub []string) error {
	var st api.LEDState
	var err error
	switch {
	case len(sub) == 0 || sub[0] == "get":
		err = c.Do(ctx, "GET", "/v1/led", nil, &st)
	case sub[0] == "reset":
		err = c.Do(ctx, "DELETE", "/v1/led", nil, &st)
	case sub[0] == "set":
		fs := flag.NewFlagSet("led set", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		th := fs.String("theme", "", "rainbow|breathing|color|off|automatic or 1..5")
		in := fs.Int("intensity", 0, "1..5")
		sp := fs.Int("speed", 0, "1..5")
		if err := fs.Parse(sub[1:]); err != nil {
			return usageErr("led set [--theme T] [--intensity N] [--speed N]: " + err.Error())
		}
		var p api.LEDPatch
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "theme":
				if n, err := strconv.Atoi(*th); err == nil {
					p.Theme = n
				} else {
					p.Theme = *th
				}
			case "intensity":
				p.Intensity = in
			case "speed":
				p.Speed = sp
			}
		})
		if p.Theme == nil && p.Intensity == nil && p.Speed == nil {
			return usageErr("led set needs at least one of --theme, --intensity, --speed")
		}
		err = c.Do(ctx, "PUT", "/v1/led", p, &st)
	default:
		return usageErr("led [get|set ...|reset]")
	}
	if err != nil {
		return err
	}
	return out.print(st, func() {
		fmt.Fprintf(out.w, "%s intensity=%d speed=%d (%s)\n", st.Theme, st.Intensity, st.Speed, st.Source)
	})
}

func printStatus(w io.Writer, s api.Status) {
	fmt.Fprintf(w, "s1panel %s, up %s\n", s.Version, s.Uptime)
	fmt.Fprintf(w, "theme   %s (%s, %s) %s\n", s.Theme.Name, s.Theme.Orientation, s.Theme.Source, s.Theme.Path)
	if s.Screen != nil {
		state := "rotating"
		if s.Paused {
			state = "paused"
		}
		fmt.Fprintf(w, "screen  %v %s (%s)\n", s.Screen.ID, s.Screen.Name, state)
	}
	dev := func(name string, d api.Device) {
		switch {
		case !d.Enabled:
			fmt.Fprintf(w, "%-7s disabled\n", name)
		case d.Connected:
			fmt.Fprintf(w, "%-7s connected %s\n", name, d.Device)
		default:
			fmt.Fprintf(w, "%-7s not connected %s\n", name, d.Device)
		}
	}
	dev("lcd", s.LCD)
	dev("led", s.LED.Device)
	if l := s.LED.Settings; l != nil {
		fmt.Fprintf(w, "        %s intensity=%d speed=%d (%s)\n", l.Theme, l.Intensity, l.Speed, l.Source)
	}
	if r := s.LastReload; r != nil {
		res := "ok"
		if !r.OK {
			res = "FAILED"
		}
		fmt.Fprintf(w, "reload  %s %s %s\n", r.Time.Format("2006-01-02 15:04:05"), res, r.Summary)
		for _, e := range r.Errors {
			fmt.Fprintln(w, "        -", e)
		}
	}
}

type usageErr string

func (u usageErr) Error() string { return string(u) }

type ctlOut struct {
	w    io.Writer
	json bool
}

func (o ctlOut) print(v any, text func()) error {
	if o.json {
		enc := json.NewEncoder(o.w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	text()
	return nil
}
