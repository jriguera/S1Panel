package sensors

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("systemd", newSystemd)
}

// Port of the fork's sensors/systemd.js.
type systemdSettings struct {
	base        `yaml:",inline"`
	Name        string   `yaml:"name"`
	Services    []string `yaml:"services"`
	StripPrefix string   `yaml:"strip_prefix"`
	// Failed lists the units `systemctl --failed` reports instead of Services
	Failed bool `yaml:"failed"`
}

var systemdLabels = map[string]string{
	"active": "running", "failed": "failed", "inactive": "stopped",
	"activating": "starting", "deactivating": "stopping", "reloading": "reloading",
	"unknown": "unknown",
}

var systemdSymbols = map[string]string{
	"active": "●", "failed": "✗", "inactive": "○",
	"activating": "◐", "deactivating": "◑", "reloading": "↻", "unknown": "?",
}

const systemdProps = "ActiveState,SubState,StateChangeTimestamp,ActiveEnterTimestamp," +
	"ActiveExitTimestamp,InactiveEnterTimestamp,InactiveExitTimestamp,Description," +
	"LoadState,Result,ExecMainStatus,ExecMainCode,UnitFileState,StatusText"

// systemctlShow is injectable for tests; output of `systemctl show <svc> --property=...`.
var systemctlShow = func(ctx context.Context, service string) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "show", service, "--property="+systemdProps).Output()
	return string(out), err
}

// systemctlFailed is injectable for tests; output of `systemctl --failed --plain --no-legend`.
var systemctlFailed = func(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "list-units", "--failed", "--plain", "--no-legend", "--no-pager").Output()
	return string(out), err
}

// parseFailedUnits takes the first column of `systemctl --failed` output.
func parseFailedUnits(out string) []string {
	var units []string
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) > 0 && (f[0] == "●" || f[0] == "*") {
			f = f[1:] // status bullet printed by some systemd versions
		}
		if len(f) > 0 {
			units = append(units, f[0])
		}
	}
	return units
}

// same icons as the old systemd-failed.sh
var unitFileSymbols = map[string]string{
	"enabled":         "✔",
	"disabled":        "○",
	"static":          "◆",
	"masked":          "⊘",
	"linked":          "⤤",
	"transient":       "∿",
	"indirect":        "↪",
	"generated":       "⚙",
	"enabled-runtime": "▶",
	"bad":             "⚠",
}

type serviceStatus struct {
	Service        string `json:"service"`
	DisplayName    string `json:"display_name"`
	Description    string `json:"description"`
	Status         string `json:"status"`
	SubState       string `json:"sub_state"`
	LoadState      string `json:"load_state"`
	Result         string `json:"result"`
	ExecMainStatus string `json:"exec_main_status"`
	ExecMainCode   string `json:"exec_main_code"`
	Label          string `json:"label"`
	Symbol         string `json:"symbol"`
	Elapsed        string `json:"elapsed"`
	Timestamp      int64  `json:"timestamp"`
	UnitFile       string `json:"unit_file"`
	UnitFileSymbol string `json:"unit_file_symbol"`
	Code           string `json:"code"`
	Message        string `json:"message"`
	Since          string `json:"since"`
}

// field implements the named {N.field} keys.
func (s serviceStatus) field(name string) (string, bool) {
	switch name {
	case "service":
		return s.DisplayName, true
	case "unit":
		return s.Service, true
	case "description":
		return s.Description, true
	case "status":
		return s.Status, true
	case "sub_state":
		return s.SubState, true
	case "label":
		return s.Label, true
	case "symbol":
		return s.Symbol, true
	case "elapsed":
		return s.Elapsed, true
	case "since":
		return s.Since, true
	case "result":
		return s.Result, true
	case "code":
		return s.Code, true
	case "message":
		return s.Message, true
	case "unit_file":
		return s.UnitFile, true
	case "unit_file_symbol":
		return s.UnitFileSymbol, true
	}
	return "", false
}

type systemdSensor struct {
	env   Env
	s     systemdSettings
	th    Throttle
	cache []serviceStatus
}

func newSystemd(node *yaml.Node, env Env) (Sensor, error) {
	var s systemdSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.Name == "" {
		s.Name = "default"
	}
	if s.Failed {
		if len(s.Services) > 0 {
			return nil, fmt.Errorf("systemd_%s: services and failed are exclusive", s.Name)
		}
		env.log().Info("systemd_" + s.Name + ": monitoring failed units")
	} else if len(s.Services) == 0 {
		env.log().Warn("systemd: no services configured to monitor")
	} else {
		env.log().Info("systemd: monitoring " + strconv.Itoa(len(s.Services)) + " services: " + strings.Join(s.Services, ", "))
	}
	return &systemdSensor{env: env, s: s}, nil
}

func (d *systemdSensor) Name() string {
	return "systemd_" + d.s.Name
}

func (d *systemdSensor) Stop() {
}

func parseShowProps(out string) map[string]string {
	p := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if i := strings.IndexByte(l, '='); i > 0 {
			p[l[:i]] = l[i+1:]
		}
	}
	return p
}

// parseSystemdTimestamp parses "Tue 2025-12-02 22:14:21 CET" as local time, in ms
// (JS new Date("YYYY-MM-DD HH:MM:SS") is local). 0 if unset.
func parseSystemdTimestamp(s string) int64 {
	if s == "" || s == "n/a" {
		return 0
	}
	if parts := strings.Split(s, " "); len(parts) >= 3 {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", parts[1]+" "+parts[2], time.Local); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

// formatElapsed matches format_elapsed_time; "-" when unknown or in the future.
func formatElapsed(now time.Time, tsMs int64) string {
	if tsMs == 0 {
		return "-"
	}
	sec := (now.UnixMilli() - tsMs) / 1000
	if sec < 0 {
		return "-"
	}
	days, h, m, s := sec/86400, (sec%86400)/3600, (sec%3600)/60, sec%60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm %ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func (d *systemdSensor) status(service string, now time.Time) serviceStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	out, _ := systemctlShow(ctx, service) // like upstream: errors leave props empty
	cancel()
	p := parseShowProps(out)
	state := orDefault(p["ActiveState"], "unknown")
	var ts string
	switch state {
	case "active":
		ts = p["ActiveEnterTimestamp"]
	case "failed":
		ts = orDefault(p["InactiveEnterTimestamp"], p["StateChangeTimestamp"])
	case "inactive":
		ts = p["InactiveEnterTimestamp"]
	default:
		ts = p["StateChangeTimestamp"]
	}
	ms := parseSystemdTimestamp(ts)
	display := service
	if d.s.StripPrefix != "" && strings.HasPrefix(service, d.s.StripPrefix) {
		display = strings.TrimPrefix(service[len(d.s.StripPrefix):], "-")
	}
	if d.s.Failed {
		display = strings.TrimSuffix(display, ".service") // like systemd-failed.sh
	}
	label, ok := systemdLabels[state]
	if !ok {
		label = systemdLabels["unknown"]
	}
	sym, ok := systemdSymbols[state]
	if !ok {
		sym = systemdSymbols["unknown"]
	}
	ufs := orDefault(p["UnitFileState"], "-")
	ufSym, ok := unitFileSymbols[ufs]
	if !ok {
		ufSym = "?"
	}
	msg := strings.ReplaceAll(orDefault(p["StatusText"], orDefault(p["Result"], "-")), "\n", " ")
	since := "-"
	if ts != "" && ts != "n/a" {
		since = ts
	}
	return serviceStatus{
		Service: service, DisplayName: display, Description: orDefault(p["Description"], service),
		Status: state, SubState: p["SubState"], LoadState: p["LoadState"], Result: p["Result"],
		ExecMainStatus: p["ExecMainStatus"], ExecMainCode: p["ExecMainCode"],
		Label: label, Symbol: sym, Elapsed: formatElapsed(now, ms), Timestamp: ms,
		UnitFile: ufs, UnitFileSymbol: ufSym, Code: orDefault(p["ExecMainStatus"], "1"),
		Message: msg, Since: since,
	}
}

func (d *systemdSensor) Sample(rate time.Duration, format string) Reading {
	now := d.env.now()
	if d.th.Due(now, rate) {
		services := d.s.Services
		if d.s.Failed {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, _ := systemctlFailed(ctx)
			cancel()
			services = parseFailedUnits(out)
		}
		res := make([]serviceStatus, len(services))
		for i, svc := range services {
			res[i] = d.status(svc, now)
		}
		d.cache = res
	}
	r := d.cache
	count := func(state string) int {
		n := 0
		for _, s := range r {
			if s.Status == state {
				n++
			}
		}
		return n
	}
	join := func(sep string, f func(serviceStatus) string) string {
		parts := make([]string, len(r))
		for i, s := range r {
			parts[i] = f(s)
		}
		return strings.Join(parts, sep)
	}
	out := Format(format, func(key string) (string, bool) {
		if key == "rows" {
			return strconv.Itoa(len(r)), true
		}
		if row, col, named := strings.Cut(key, "."); named {
			n, err := strconv.Atoi(row)
			if err != nil || n < 0 || n >= len(r) {
				return "", true
			}
			return r[n].field(col)
		}
		i, err := strconv.Atoi(key)
		if err != nil {
			return "", false
		}
		switch i {
		case 0:
			if r == nil {
				return "[]", true
			}
			b, _ := json.Marshal(r)
			return string(b), true
		case 1:
			return strconv.Itoa(len(r)), true
		case 2:
			return strconv.Itoa(count("active")), true
		case 3:
			return strconv.Itoa(count("failed")), true
		case 4:
			return strconv.Itoa(count("inactive")), true
		case 5:
			return join(",", func(s serviceStatus) string { return s.DisplayName + ":" + s.Label }), true
		case 6:
			return join(",", func(s serviceStatus) string { return s.DisplayName + ":" + s.Elapsed }), true
		case 7:
			return join(", ", func(s serviceStatus) string { return s.Symbol + " " + s.DisplayName }), true
		case 8:
			sum := fmt.Sprintf("%d/%d running", count("active"), len(r))
			if f := count("failed"); f > 0 {
				sum += fmt.Sprintf(", %d failed", f)
			}
			return sum, true
		}
		if i >= 10 {
			if n := (i - 10) / 5; n < len(r) {
				s := r[n]
				switch (i - 10) % 5 {
				case 0:
					return s.DisplayName, true
				case 1:
					return s.Status, true
				case 2:
					return s.Elapsed, true
				case 3:
					return s.Label, true
				case 4:
					return s.Symbol, true
				}
			}
		}
		return "undefined", true
	})
	return Reading{Value: out, Min: 0, Max: float64(len(r))}
}
