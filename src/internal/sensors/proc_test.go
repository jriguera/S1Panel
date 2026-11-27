package sensors

import (
	"testing"
	"time"
)

func TestCPUUsage(t *testing.T) {
	root := t.TempDir()
	ProcRoot = root
	t.Cleanup(func() { ProcRoot = "/proc" })
	writeTree(t, root, map[string]string{"stat": "cpu  100 0 100 800 0 0 0 0 0 0\n"})
	c := newTestClock()
	s := mustNew(t, "cpu_usage", "type: cpu_usage", c.env())
	if r := s.Sample(time.Second, "{0}"); r.Value != "0" || r.Max != 100 {
		t.Fatalf("first sample: %+v", r)
	}
	writeTree(t, root, map[string]string{"stat": "cpu  150 0 150 900 0 0 0 0 0 0\n"})
	c.Add(2 * time.Second)
	if r := s.Sample(time.Second, "{0}|{1}"); r.Value != "50|0,0,0,0,0,0,0,0,0,50" {
		t.Fatalf("second sample: %q", r.Value)
	}
}

func TestMemory(t *testing.T) {
	root := t.TempDir()
	ProcRoot = root
	t.Cleanup(func() { ProcRoot = "/proc" })
	writeTree(t, root, map[string]string{"meminfo": "MemTotal: 1024 kB\nMemFree: 256 kB\nMemAvailable: 512 kB\nBuffers: 0 kB\nCached: 0 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n"})
	s := mustNew(t, "memory", "type: memory", newTestClock().env())
	if r := s.Sample(time.Second, "{0}"); r.Value == "" {
		t.Fatalf("empty first sample (U12): %+v", r)
	}
}
