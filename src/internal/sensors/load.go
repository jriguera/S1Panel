package sensors

import (
	"errors"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("load", newLoad)
}

type loadSettings struct {
	base     `yaml:",inline"`
	History  int    `yaml:"history"`  // number of load5 samples kept (default 16)
	Interval string `yaml:"interval"` // time between history samples (default 5m)
}

// load replaces load-history.sh. History lives in memory (no state file / flock).
//
//	{0} load1  {1} load5  {2} load15  (two decimals)
//	{3} load5 history, comma separated, oldest first
//
// min 0, max = number of CPUs (or the highest load kept, if larger).
type loadSensor struct {
	env      Env
	th       Throttle
	interval time.Duration
	hist     *History
	lastPush time.Time
	cur      [3]float64
	fault    faultOnce
}

func newLoad(node *yaml.Node, env Env) (Sensor, error) {
	var s loadSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.History <= 0 {
		s.History = 16
	}
	iv := 5 * time.Minute
	if s.Interval != "" {
		d, err := time.ParseDuration(s.Interval)
		if err != nil || d <= 0 {
			return nil, errors.New("load: invalid interval " + strconv.Quote(s.Interval))
		}
		iv = d
	}
	return &loadSensor{env: env, interval: iv, hist: NewHistory(s.History)}, nil
}

func (l *loadSensor) Name() string {
	return "load"
}

func (l *loadSensor) Stop() {
}

func (l *loadSensor) read(now time.Time) {
	s, err := readTrim(procPath("loadavg"))
	if err != nil {
		l.fault.fail(l.env, "load: failed to read /proc/loadavg", err)
		return
	}
	f := strings.Fields(s)
	if len(f) < 3 {
		l.fault.fail(l.env, "load: unexpected /proc/loadavg format", nil)
		return
	}
	for i := 0; i < 3; i++ {
		l.cur[i], _ = strconv.ParseFloat(f[i], 64)
	}
	l.fault.ok()
	if l.lastPush.IsZero() || now.Sub(l.lastPush) >= l.interval {
		l.lastPush = now
		l.hist.Push(fixed(l.cur[1], 2))
	}
}

func (l *loadSensor) Sample(rate time.Duration, format string) Reading {
	if now := l.env.now(); l.th.Due(now, rate) {
		l.read(now)
	}
	mx := float64(runtime.NumCPU())
	if m := maxOf(l.hist); m > mx {
		mx = m
	}
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0, 1, 2:
			return fixed(l.cur[n], 2), true
		case 3:
			return l.hist.Join(), true
		}
		return "", false
	})
	return Reading{Value: out, Min: 0, Max: mx}
}
