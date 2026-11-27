package sensors

import (
	"path/filepath"
	"sort"
	"time"

	"gopkg.in/yaml.v3"
)

func init() { Register("cpu_power", newCPUPower) }

// cpu_power (plan §3.3): sum of powercap energy_uj deltas / 1e6, divided by the
// elapsed seconds when > 1. {0} last, {1} history. min 0, max 28.
type cpuPower struct {
	env   Env
	th    Throttle
	hist  *History
	prev  map[string]float64
	last  time.Time
	fault faultOnce
}

func newCPUPower(node *yaml.Node, env Env) (Sensor, error) {
	var s historySettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 10
	}
	return &cpuPower{env: env, hist: NewHistory(n)}, nil
}

func (c *cpuPower) Name() string { return "cpu_power" }
func (c *cpuPower) Stop()        {}

func (c *cpuPower) read() (float64, bool) {
	files, err := filepath.Glob(sysPath("class/powercap/*/energy_uj"))
	if err != nil || len(files) == 0 {
		c.fault.fail(c.env, "cpu_power: no /sys/class/powercap/*/energy_uj", err)
		return 0, false
	}
	sort.Strings(files)
	cur := make(map[string]float64, len(files))
	for _, f := range files {
		if v, err := readFloat(f); err == nil {
			cur[f] = v
		}
	}
	watts := 0.0
	if c.prev != nil {
		// keyed by path (upstream pairs by index, which breaks if a zone disappears)
		for k, v := range cur {
			if p, ok := c.prev[k]; ok && v >= p {
				watts += (v - p) / 1e6
			}
		}
	}
	c.prev = cur
	return watts, true
}

func (c *cpuPower) Sample(rate time.Duration, format string) Reading {
	now := c.env.now()
	if c.th.Due(now, rate) {
		elapsed := 0.0
		if !c.last.IsZero() {
			elapsed = now.Sub(c.last).Seconds()
		}
		c.last = now
		if w, ok := c.read(); ok {
			if elapsed > 1 {
				w /= elapsed
			}
			c.hist.Push(fixed(w, 0))
		}
	}
	return Reading{Value: lastHistory(format, c.hist), Min: 0, Max: 28}
}
