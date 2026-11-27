package sensors

import (
	"fmt"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
	"s1panel/internal/config"
)

func init() {
	Register("clock", newClock)
	Register("calendar", newCalendar)
}

type noSettings struct {
	Type string `yaml:"type"`
}

func decodeNone(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	var s noSettings
	return config.DecodeStrict(node, &s)
}

// clock: {0} H:MM, {1} h:MM, {2} SS, {3} am/pm. min = max = 0.
type clock struct {
	env   Env
	th    Throttle
	value time.Time
}

func newClock(node *yaml.Node, env Env) (Sensor, error) {
	if err := decodeNone(node); err != nil {
		return nil, err
	}
	return &clock{env: env}, nil
}

func (c *clock) Name() string { return "clock" }
func (c *clock) Stop()        {}

func (c *clock) Sample(rate time.Duration, format string) Reading {
	if now := c.env.now(); c.th.Due(now, rate) {
		c.value = now
	}
	v := c.value
	h24 := v.Hour()
	h12, ampm := h24, "am"
	if h24 >= 12 {
		ampm = "pm"
		if h24 > 12 {
			h12 = h24 - 12
		}
	} else if h24 == 0 {
		h12 = 12
	}
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return fmt.Sprintf("%d:%02d", h24, v.Minute()), true
		case 1:
			return fmt.Sprintf("%d:%02d", h12, v.Minute()), true
		case 2:
			return fmt.Sprintf("%02d", v.Second()), true
		case 3:
			return ampm, true
		}
		return "", false
	})
	return Reading{Value: out}
}

// calendar: plan §3.3. English names, no padding.
type calendar struct {
	env   Env
	th    Throttle
	value time.Time
}

func newCalendar(node *yaml.Node, env Env) (Sensor, error) {
	if err := decodeNone(node); err != nil {
		return nil, err
	}
	return &calendar{env: env}, nil
}

func (c *calendar) Name() string { return "calendar" }
func (c *calendar) Stop()        {}

func ordinal(n int) string {
	s := strconv.Itoa(n)
	if n >= 11 && n <= 13 {
		return s + "th"
	}
	switch n % 10 {
	case 1:
		return s + "st"
	case 2:
		return s + "nd"
	case 3:
		return s + "rd"
	}
	return s + "th"
}

func (c *calendar) Sample(rate time.Duration, format string) Reading {
	if now := c.env.now(); c.th.Due(now, rate) {
		c.value = now
	}
	v := c.value
	m, d, y := int(v.Month()), v.Day(), v.Year()
	yy := strconv.Itoa(y)
	if len(yy) > 2 {
		yy = yy[2:]
	}
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return fmt.Sprintf("%d/%d/%s", m, d, yy), true
		case 1:
			return fmt.Sprintf("%d-%d-%d", y, m, d), true
		case 2:
			return strconv.Itoa(d), true
		case 3:
			return ordinal(d), true
		case 4:
			return v.Weekday().String(), true
		case 5:
			return v.Weekday().String()[:3], true
		case 6:
			return v.Month().String(), true
		case 7:
			return v.Month().String()[:3], true
		case 8:
			return strconv.Itoa(y), true
		case 9:
			return strconv.Itoa(m), true
		case 10:
			return yy, true
		case 11:
			return fmt.Sprintf("%d.%d.%d", y, m, d), true
		}
		return "", false
	})
	return Reading{Value: out}
}
