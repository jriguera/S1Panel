package sensors

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("top_procs", newTopProcs)
}

type topProcsSettings struct {
	base  `yaml:",inline"`
	Count int `yaml:"count"` // rows kept (default 10)
}

// top_procs replaces top-procs.sh. Unlike `ps %cpu` (lifetime average) the CPU % is
// measured between two samples, like top. 100% = one full core.
//
//	{rows}            number of rows
//	{N.pid} {N.name} {N.cpu_pct} {N.mem_pct}   (one decimal)
type topProcs struct {
	env       Env
	th        Throttle
	count     int
	fault     faultOnce
	prevTicks map[int]float64
	prevAt    time.Time
	rows      []procRow
}

type procRow struct {
	pid      int
	name     string
	cpu, mem float64
}

// ClockTicks is USER_HZ; 100 on every Linux architecture Go supports.
var ClockTicks = 100.0

func newTopProcs(node *yaml.Node, env Env) (Sensor, error) {
	var s topProcsSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.Count <= 0 {
		s.Count = 10
	}
	return &topProcs{env: env, count: s.Count}, nil
}

func (t *topProcs) Name() string {
	return "top_procs"
}

func (t *topProcs) Stop() {
}

// parsePidStat returns comm, utime+stime (ticks) and rss (pages) from /proc/<pid>/stat.
func parsePidStat(s string) (string, float64, float64, bool) {
	l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if l < 0 || r < l {
		return "", 0, 0, false
	}
	f := strings.Fields(s[r+1:])
	// after ")": state(0) ... utime(11) stime(12) ... rss(21)
	if len(f) < 22 {
		return "", 0, 0, false
	}
	ut, _ := strconv.ParseFloat(f[11], 64)
	st, _ := strconv.ParseFloat(f[12], 64)
	rss, _ := strconv.ParseFloat(f[21], 64)
	return s[l+1 : r], ut + st, rss, true
}

func memTotalKB() float64 {
	s, err := readTrim(procPath("meminfo"))
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "MemTotal:") {
			if f := strings.Fields(l); len(f) >= 2 {
				v, _ := strconv.ParseFloat(f[1], 64)
				return v
			}
		}
	}
	return 0
}

func (t *topProcs) read(now time.Time) {
	ents, err := os.ReadDir(ProcRoot)
	if err != nil {
		t.fault.fail(t.env, "top_procs: failed to read /proc", err)
		return
	}
	t.fault.ok()
	memKB := memTotalKB()
	pageKB := float64(os.Getpagesize()) / 1024
	elapsed := now.Sub(t.prevAt).Seconds()
	first := t.prevTicks == nil
	ticks := make(map[int]float64, len(ents))
	var rows []procRow
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(procPath(e.Name(), "stat"))
		if err != nil {
			continue // process exited
		}
		name, tk, rss, ok := parsePidStat(string(b))
		if !ok {
			continue
		}
		ticks[pid] = tk
		r := procRow{pid: pid, name: name}
		if prev, seen := t.prevTicks[pid]; seen && elapsed > 0 && tk >= prev {
			r.cpu = (tk - prev) / ClockTicks / elapsed * 100
		}
		if memKB > 0 {
			r.mem = rss * pageKB / memKB * 100
		}
		rows = append(rows, r)
	}
	t.prevTicks, t.prevAt = ticks, now
	if first {
		// no CPU delta yet: rank by memory so the first frame is not empty
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].mem > rows[j].mem })
	} else {
		sort.SliceStable(rows, func(i, j int) bool {
			if rows[i].cpu != rows[j].cpu {
				return rows[i].cpu > rows[j].cpu
			}
			return rows[i].mem > rows[j].mem
		})
	}
	if len(rows) > t.count {
		rows = rows[:t.count]
	}
	t.rows = rows
}

func (t *topProcs) Sample(rate time.Duration, format string) Reading {
	if now := t.env.now(); t.th.Due(now, rate) {
		t.read(now)
	}
	out := Format(format, func(key string) (string, bool) {
		if key == "rows" {
			return strconv.Itoa(len(t.rows)), true
		}
		row, col, ok := strings.Cut(key, ".")
		i, err := strconv.Atoi(row)
		if !ok || err != nil || i < 0 || i >= len(t.rows) {
			return "", false
		}
		r := t.rows[i]
		switch col {
		case "pid":
			return strconv.Itoa(r.pid), true
		case "name":
			return r.name, true
		case "cpu_pct":
			return fixed(r.cpu, 1), true
		case "mem_pct":
			return fixed(r.mem, 1), true
		}
		return "", false
	})
	return Reading{Value: out, Min: 0, Max: 100}
}
