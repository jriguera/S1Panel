package sensors

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() { Register("cpu_temp", newCPUTemp) }

type cpuTempSettings struct {
	base       `yaml:",inline"`
	History    int  `yaml:"history"`
	Fahrenheit bool `yaml:"fahrenheit"`
}

// cpu_temp (plan §3.3): hwmon "coretemp", label "Package id 0".
// {0} last, {1} history, {2} C/F. min/max fixed after the first good read.
type cpuTemp struct {
	env      Env
	th       Throttle
	hist     *History
	f        bool
	min, max float64
	fault    faultOnce
}

func newCPUTemp(node *yaml.Node, env Env) (Sensor, error) {
	var s cpuTempSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 10
	}
	return &cpuTemp{env: env, hist: NewHistory(n), f: s.Fahrenheit}, nil
}

func (c *cpuTemp) Name() string { return "cpu_temp" }
func (c *cpuTemp) Stop()        {}

func toF(c float64) float64 { return c*9/5 + 32 }

// findPackageInput returns the tempN_ prefix path for coretemp "Package id 0".
func findPackageInput() (string, error) {
	mons, err := filepath.Glob(sysPath("class/hwmon/*"))
	if err != nil {
		return "", err
	}
	for _, m := range mons {
		name, _ := readTrim(filepath.Join(m, "name"))
		if !strings.HasPrefix(name, "coretemp") {
			continue
		}
		labels, _ := filepath.Glob(filepath.Join(m, "temp*_label"))
		for _, l := range labels {
			if v, _ := readTrim(l); strings.HasPrefix(v, "Package id 0") {
				return strings.TrimSuffix(l, "_label"), nil
			}
		}
	}
	return "", os.ErrNotExist
}

func (c *cpuTemp) read() (float64, bool) {
	prefix, err := findPackageInput()
	if err != nil {
		c.fault.fail(c.env, "cpu_temp: coretemp 'Package id 0' not found in hwmon", err)
		return 0, false
	}
	v, err := readFloat(prefix + "_input")
	if err != nil {
		c.fault.fail(c.env, "cpu_temp: read failed", err)
		return 0, false
	}
	c.fault.ok()
	v /= 1000
	if c.f {
		v = toF(v)
	}
	if c.max == 0 {
		// upstream requires tempN_max; we fall back to the default if it's missing (D30)
		if mx, err := readFloat(prefix + "_max"); err == nil && mx != 0 {
			c.max = mx / 1000
			if c.f {
				c.max = toF(c.max)
			}
		} else if c.f {
			c.max = 230
		} else {
			c.max = 105
		}
		if c.f {
			c.min = 70
		} else {
			c.min = 21
		}
		c.env.log().Info("cpu_temp: range", "min", c.min, "max", c.max)
	}
	return v, true
}

func (c *cpuTemp) Sample(rate time.Duration, format string) Reading {
	if c.th.Due(c.env.now(), rate) {
		if v, ok := c.read(); ok {
			c.hist.Push(fixed(v, 0))
		}
	}
	unit := "C"
	if c.f {
		unit = "F"
	}
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return c.hist.Last(), true
		case 1:
			return c.hist.Join(), true
		case 2:
			return unit, true
		}
		return "", false
	})
	return Reading{Value: out, Min: c.min, Max: c.max}
}
