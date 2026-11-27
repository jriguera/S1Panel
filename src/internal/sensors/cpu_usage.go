package sensors

import (
	"regexp"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

func init() { Register("cpu_usage", newCPUUsage) }

type historySettings struct {
	base    `yaml:",inline"`
	History int `yaml:"history"`
}

// cpu_usage (plan §3.3): {0} last %, {1} history. min 0, max 100.
type cpuUsage struct {
	env   Env
	th    Throttle
	hist  *History
	prev  []float64
	fault faultOnce
}

func newCPUUsage(node *yaml.Node, env Env) (Sensor, error) {
	var s historySettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 10
	}
	return &cpuUsage{env: env, hist: NewHistory(n)}, nil
}

func (c *cpuUsage) Name() string { return "cpu_usage" }
func (c *cpuUsage) Stop()        {}

// upstream regex: "cpu" + two spaces + 10 numbers
var procStatCPU = regexp.MustCompile(`(?m)^cpu\s\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)\s(\d+)`)

// read returns the usage % and whether a reading was obtained.
func (c *cpuUsage) read() (float64, bool) {
	s, err := readTrim(procPath("stat"))
	if err != nil {
		c.fault.fail(c.env, "cpu_usage: failed to read /proc/stat", err)
		return 0, false
	}
	m := procStatCPU.FindStringSubmatch(s)
	if m == nil {
		c.fault.fail(c.env, "cpu_usage: unexpected /proc/stat format", nil)
		return 0, false
	}
	cur := make([]float64, 10)
	for i := range cur {
		cur[i], _ = strconv.ParseFloat(m[i+1], 64)
	}
	usage := 0.0
	if c.prev != nil {
		// upstream: fields 1..9 of the match (user..guest), major = user+nice+system
		var total, major float64
		for i := 0; i < 9; i++ {
			d := cur[i] - c.prev[i]
			total += d
			if i < 3 {
				major += d
			}
		}
		usage = major / total * 100
	}
	c.prev = cur
	return usage, true
}

func (c *cpuUsage) Sample(rate time.Duration, format string) Reading {
	if c.th.Due(c.env.now(), rate) {
		if v, ok := c.read(); ok {
			c.hist.Push(fixed(v, 0))
		}
	}
	return Reading{Value: lastHistory(format, c.hist), Min: 0, Max: 100}
}

// lastHistory implements the common {0} last, {1} history CSV placeholders.
func lastHistory(format string, h *History) string {
	return FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return h.Last(), true
		case 1:
			return h.Join(), true
		}
		return "", false
	})
}
