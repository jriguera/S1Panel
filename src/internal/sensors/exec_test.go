package sensors

import (
	"context"
	"strings"
	"testing"
	"time"
)

func waitValue(t *testing.T, s Sensor, c *testClock, format, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		c.Add(time.Second)
		if got = s.Sample(time.Millisecond, format).Value; got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("got %q want %q", got, want)
}

func TestExecRaw(t *testing.T) {
	c := newTestClock()
	env := c.env()
	env.ScriptsDir = t.TempDir()
	s := mustNew(t, "exec", "type: exec\nname: t\ncommand: printf 'a\\nb\\n'", env)
	waitValue(t, s, c, "{0}-{1}-{lines}-{success}", "a-b-2-true")
}

func TestExecCSV(t *testing.T) {
	c := newTestClock()
	s := mustNew(t, "exec", "type: exec\nname: t\ncsv: true\ncommand: printf 'h1;h2\\n1;\"x;y\"\\n'", c.env())
	waitValue(t, s, c, "{0.h2}|{0.h1}|{columns}|{headers}|{0}", "x;y|1|2|h1,h2|1;x;y")
}

func TestExecTimeout(t *testing.T) {
	start := time.Now()
	_, _, err := runCommand(context.Background(), "", "sleep 5 & sleep 5", 200*time.Millisecond)
	if err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("timeout not enforced: %v", err)
	}
}

func TestSystemd(t *testing.T) {
	old := systemctlShow
	t.Cleanup(func() { systemctlShow = old })
	systemctlShow = func(_ context.Context, svc string) (string, error) {
		if svc == "app-a.service" {
			return "ActiveState=active\nSubState=running\nLoadState=loaded\n", nil
		}
		return "ActiveState=failed\nSubState=failed\nLoadState=loaded\n", nil
	}
	s := mustNew(t, "systemd", "type: systemd\nstrip_prefix: app\nservices: [app-a.service, b.service]", newTestClock().env())
	got := s.Sample(time.Second, "{1} {2} {3} {8} {10} {16} {14} {5} {12} {99}").Value
	if got != "2 1 1 1/2 running, 1 failed a.service failed ● a.service:running,b.service:failed - undefined" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		9 * time.Second: "9s", 62 * time.Second: "1m 2s",
		2*time.Hour + 5*time.Minute: "2h 5m", 76 * time.Hour: "3d 4h",
	} {
		now := time.Unix(1700000000, 0)
		if got := formatElapsed(now, now.Add(-d).UnixMilli()); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
	if !strings.Contains(forecastLabel(3), "2nd") {
		t.Error("label")
	}
}
