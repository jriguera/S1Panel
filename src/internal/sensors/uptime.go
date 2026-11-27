package sensors

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("uptime", newUptime)
}

// uptime replaces the `awk ... /proc/uptime` exec sensor.
//
//	{0} "3 days, 4 h, 12 min" (same text as the old awk one-liner)
//	{1} "3d 4h" (short)
//	{2} seconds
type uptimeSensor struct {
	env   Env
	th    Throttle
	secs  int64
	fault faultOnce
}

func newUptime(node *yaml.Node, env Env) (Sensor, error) {
	if err := decodeNone(node); err != nil {
		return nil, err
	}
	return &uptimeSensor{env: env}, nil
}

func (u *uptimeSensor) Name() string {
	return "uptime"
}

func (u *uptimeSensor) Stop() {
}

func (u *uptimeSensor) read() {
	s, err := readTrim(procPath("uptime"))
	if err != nil {
		u.fault.fail(u.env, "uptime: failed to read /proc/uptime", err)
		return
	}
	f, err := strconv.ParseFloat(strings.Fields(s + " 0")[0], 64)
	if err != nil {
		u.fault.fail(u.env, "uptime: unexpected /proc/uptime format", err)
		return
	}
	u.fault.ok()
	u.secs = int64(f)
}

func uptimeLong(s int64) string {
	return fmt.Sprintf("%d days, %d h, %d min", s/86400, (s%86400)/3600, (s%3600)/60)
}

func uptimeShort(s int64) string {
	d, h, m := s/86400, (s%86400)/3600, (s%3600)/60
	switch {
	case d > 0:
		return fmt.Sprintf("%dd %dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}

func (u *uptimeSensor) Sample(rate time.Duration, format string) Reading {
	if u.th.Due(u.env.now(), rate) {
		u.read()
	}
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return uptimeLong(u.secs), true
		case 1:
			return uptimeShort(u.secs), true
		case 2:
			return strconv.FormatInt(u.secs, 10), true
		}
		return "", false
	})
	return Reading{Value: out}
}
