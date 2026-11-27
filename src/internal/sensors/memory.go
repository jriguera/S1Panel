package sensors

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("memory", newMemory)
}

// memory (plan §3.3), /proc/meminfo. Fixes upstream's zero first sample (U12).
type memory struct {
	env                                    Env
	th                                     Throttle
	fault                                  faultOnce
	total, swapTotal                       float64
	free, cache, active, usage, used, swap *History
	lastActive, lastUsedSwap               float64
}

func newMemory(node *yaml.Node, env Env) (Sensor, error) {
	var s historySettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 10
	}
	return &memory{
		env:    env,
		free:   NewHistory(n),
		cache:  NewHistory(n),
		active: NewHistory(n),
		usage:  NewHistory(n),
		used:   NewHistory(n),
		swap:   NewHistory(n),
	}, nil
}

func (m *memory) Name() string {
	return "memory"
}

func (m *memory) Stop() {
}

// parseMeminfo returns the kB values of the keys upstream reads.
func parseMeminfo(path string) (map[string]float64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]float64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		switch k {
		case "MemTotal", "MemFree", "Cached", "SwapTotal", "SwapFree":
			fs := strings.Fields(rest)
			if len(fs) > 0 {
				out[k], _ = strconv.ParseFloat(fs[0], 64)
			}
		}
	}
	return out, sc.Err()
}

// formatBytes is upstream format_bytes.
func formatBytes(b float64) string {
	kb := b / 1024
	mb := kb / 1024
	gb := mb / 1024
	switch {
	case gb >= 1:
		return fixed(gb, 2) + " GB"
	case mb >= 1:
		return fixed(mb, 2) + " MB"
	case kb >= 1:
		return fixed(kb, 2) + " KB"
	}
	return num(b) + " B"
}

func (m *memory) read() {
	mi, err := parseMeminfo(procPath("meminfo"))
	if err != nil {
		m.fault.fail(m.env, "memory: failed to read /proc/meminfo", err)
		return
	}
	m.fault.ok()
	total, free, cached := mi["MemTotal"], mi["MemFree"], mi["Cached"]
	swapTotal, swapFree := mi["SwapTotal"], mi["SwapFree"]
	active := total - free - cached
	swapUsed := swapTotal - swapFree
	if total*1024 != m.total {
		m.total = total * 1024
		m.env.log().Info("memory: total ram detected " + formatBytes(m.total))
	}
	if swapTotal*1024 != m.swapTotal {
		m.swapTotal = swapTotal * 1024
		m.env.log().Info("memory: total swap detected " + formatBytes(m.swapTotal))
	}
	m.lastActive, m.lastUsedSwap = active*1024, swapUsed*1024
	m.free.Push(num(free * 1024))
	m.cache.Push(num(cached * 1024))
	m.active.Push(num(m.lastActive))
	m.usage.Push(fixed(active/total*100, 2))
	m.used.Push(num(m.lastUsedSwap))
	m.swap.Push(fixed(swapUsed/swapTotal*100, 2)) // no swap: NaN -> "" (U7)
}

func (m *memory) Sample(rate time.Duration, format string) Reading {
	if m.th.Due(m.env.now(), rate) {
		m.read()
	}
	mx := 0.0
	out := FormatNumeric(format, func(n int) (string, bool) {
		var h *History
		switch n {
		case 0:
			return num(m.total), true
		case 1:
			return num(m.swapTotal), true
		case 2, 3:
			mx, h = 100, m.usage
		case 4, 5:
			mx, h = 100, m.swap
		case 6, 7:
			mx, h = m.total, m.free
		case 8, 9:
			mx, h = m.total, m.cache
		case 10, 11:
			mx, h = m.total, m.active
		case 12, 13:
			mx, h = m.swapTotal, m.used
		case 14:
			return formatBytes(m.lastActive), true
		case 15:
			return formatBytes(m.lastUsedSwap), true
		default:
			return "", false
		}
		if n%2 == 0 {
			return h.Last(), true
		}
		return h.Join(), true
	})
	return Reading{Value: out, Min: 0, Max: mx}
}
