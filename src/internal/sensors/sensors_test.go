package sensors

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time { return f.t }

func TestThrottle(t *testing.T) {
	var th Throttle
	t0 := time.Unix(1000, 0)
	if !th.Due(t0, time.Second) {
		t.Error("first sample must be due")
	}
	if th.Due(t0.Add(time.Second), time.Second) {
		t.Error("exactly rate must not be due (strict >)")
	}
	if !th.Due(t0.Add(1001*time.Millisecond), time.Second) {
		t.Error("after rate must be due")
	}
}

func TestHistory(t *testing.T) {
	h := NewHistory(3)
	if h.Last() != "" || h.Join() != "" {
		t.Error("empty")
	}
	h.Push("5")
	if h.Join() != "0,0,5" || h.Last() != "5" {
		t.Errorf("prefill %q", h.Join())
	}
	h.Push("6")
	h.Push("7")
	h.Push("8")
	if h.Join() != "6,7,8" {
		t.Errorf("ring %q", h.Join())
	}
}

func TestFormat(t *testing.T) {
	got := FormatNumeric("a {0} b {1} c {99} {x}", func(n int) (string, bool) {
		switch n {
		case 0:
			return "zero", true
		case 1:
			return "one", true
		}
		return "", false
	})
	if got != "a zero b one c  {x}" {
		t.Errorf("%q", got)
	}
	got = Format("{0.name}/{rows}/{nope}", func(k string) (string, bool) {
		switch k {
		case "0.name":
			return "n", true
		case "rows":
			return "3", true
		}
		return "", false
	})
	if got != "n/3/" {
		t.Errorf("%q", got)
	}
}

func TestClockCalendar(t *testing.T) {
	fc := &fakeClock{time.Date(2026, 11, 2, 0, 7, 5, 0, time.UTC)}
	env := Env{Now: fc.now}
	c, err := New("clock", nil, env)
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Sample(time.Second, "{0}|{1}|{2}|{3}|{4}"); r.Value != "0:07|12:07|05|am|" {
		t.Errorf("clock %q", r.Value)
	}
	fc.t = fc.t.Add(13 * time.Hour)
	if r := c.Sample(time.Second, "{0} {1} {3}"); r.Value != "13:07 1:07 pm" {
		t.Errorf("clock %q", r.Value)
	}
	cal, _ := New("calendar", nil, env)
	r := cal.Sample(time.Second, "{0}|{1}|{2}|{3}|{4}|{5}|{6}|{7}|{8}|{9}|{10}|{11}|{12}")
	want := "11/2/26|2026-11-2|2|2nd|Monday|Mon|November|Nov|2026|11|26|2026.11.2|"
	if r.Value != want {
		t.Errorf("calendar\n got %q\nwant %q", r.Value, want)
	}
	for n, w := range map[int]string{1: "1st", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 22: "22nd", 23: "23rd", 30: "30th"} {
		if ordinal(n) != w {
			t.Errorf("ordinal %d", n)
		}
	}
}
