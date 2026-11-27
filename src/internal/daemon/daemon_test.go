package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"s1panel/internal/api"
)

const testTheme = `{"orientation":"landscape","screens":[{"id":1,"widgets":[
 {"id":1,"name":"text","sensor":true,"refresh":1000,"value":"clock","rect":{"x":0,"y":0,"width":50,"height":20}}]}]}`

func writeConfig(t *testing.T, dir, extra string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "t.json"), []byte(testTheme), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := "themes:\n  dirs: [" + dir + "]\n  default: t\nlcd:\n  enabled: false\nsensors:\n  - type: clock\n" + extra
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReload(t *testing.T) {
	dir := t.TempDir()
	p := writeConfig(t, dir, "")
	d, err := New(p, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer d.shutdown()
	before := d.sensors["clock"].s

	if err := d.reloadNow(); err != nil {
		t.Fatal(err)
	}
	if d.sensors["clock"].s != before {
		t.Error("unchanged sensor must survive reload")
	}

	// a broken config keeps the old state
	if err := os.WriteFile(p, []byte("nope: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d.reloadNow() == nil {
		t.Error("broken config must fail")
	}
	if d.sensors["clock"].s != before || d.eng == nil {
		t.Error("old state must keep running")
	}

	// adding a sensor keeps the existing one
	writeConfig(t, dir, "  - type: calendar\n")
	if err := d.reloadNow(); err != nil {
		t.Fatal(err)
	}
	if d.sensors["clock"].s != before || d.sensors["calendar"].s == nil {
		t.Errorf("diff: %v", d.sensors)
	}
}

func TestValidThemeName(t *testing.T) {
	for _, n := range []string{"", ".", "..", "../x", "/etc/passwd", "a/b", "x.json", `a\b`} {
		if validThemeName(n) {
			t.Errorf("%q accepted", n)
		}
	}
	if !validThemeName("system") {
		t.Error("plain name rejected")
	}
}

func TestAPI(t *testing.T) {
	dir, err := os.MkdirTemp("", "s1d") // short path: sun_path is ~104 bytes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "api.sock")
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(testTheme), 0o644); err != nil {
		t.Fatal(err)
	}
	extra := "led:\n  enabled: true\n  device: " + filepath.Join(dir, "no-tty") + "\n" +
		"api:\n  enabled: true\n  listen: " + sock + "\n"
	p := writeConfig(t, dir, extra)

	d, err := New(p, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()
	defer func() {
		cancel()
		<-done
		if _, err := os.Stat(sock); !os.IsNotExist(err) {
			t.Error("socket left behind")
		}
	}()

	c := api.NewUnixClient(sock)
	bg := context.Background()
	var st api.Status
	for i := 0; ; i++ {
		if err = c.Do(bg, "GET", "/v1/status", nil, &st); err == nil || i > 100 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil || st.Theme.Name != "t" || st.Theme.Source != "config" {
		t.Fatalf("status: %v %+v", err, st)
	}
	code := func(err error) int {
		var e *api.Error
		if errors.As(err, &e) {
			return e.Code
		}
		return 0
	}

	var ts []api.ThemeInfo
	if err := c.Do(bg, "GET", "/v1/themes", nil, &ts); err != nil || len(ts) != 2 {
		t.Errorf("themes: %v %+v", err, ts)
	}
	if err := c.Do(bg, "PUT", "/v1/theme", map[string]string{"name": "../etc"}, nil); code(err) != 400 {
		t.Errorf("path theme: %v", err)
	}
	if err := c.Do(bg, "PUT", "/v1/theme", map[string]string{"name": "nope"}, nil); code(err) != 404 {
		t.Errorf("missing theme: %v", err)
	}
	var tc api.ThemeChoice
	if err := c.Do(bg, "PUT", "/v1/theme", map[string]string{"name": "other"}, &tc); err != nil || tc.Name != "other" || tc.Source != "api" {
		t.Errorf("set theme: %v %+v", err, tc)
	}

	n := 9
	if err := c.Do(bg, "PUT", "/v1/led", api.LEDPatch{Intensity: &n}, nil); code(err) != 400 {
		t.Errorf("bad intensity: %v", err)
	}
	n = 4
	var ls api.LEDState
	if err := c.Do(bg, "PUT", "/v1/led", api.LEDPatch{Theme: "breathing", Intensity: &n}, &ls); err != nil || ls.Source != "api" || ls.Intensity != 4 {
		t.Errorf("set led: %v %+v", err, ls)
	}
	if err := c.Do(bg, "DELETE", "/v1/led", nil, &ls); err != nil || ls.Source == "api" {
		t.Errorf("reset led: %v %+v", err, ls)
	}
	if err := c.Do(bg, "PUT", "/v1/led", api.LEDPatch{Intensity: &n}, nil); err != nil {
		t.Errorf("set led again: %v", err)
	}

	var rot api.Rotation
	if err := c.Do(bg, "PUT", "/v1/screens/rotation", api.Rotation{Paused: true}, &rot); err != nil || !rot.Paused {
		t.Errorf("pause: %v", err)
	}
	if err := c.Do(bg, "POST", "/v1/screens/next", nil, nil); err != nil {
		t.Errorf("next: %v", err)
	}
	if err := c.Do(bg, "GET", "/v1/status", nil, &st); err != nil || st.Theme.Name != "other" || !st.Paused {
		t.Errorf("theme switch must keep the pause: %v %+v", err, st)
	}
	if err := c.Do(bg, "PUT", "/v1/theme", map[string]string{"name": "other"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(bg, "GET", "/v1/status", nil, &st); err != nil || !st.Paused {
		t.Errorf("pause lost on theme switch: %v %+v", err, st)
	}
	png, err := c.Raw(bg, "GET", "/v1/screen.png", nil)
	if err != nil || len(png) < 8 || string(png[1:4]) != "PNG" {
		t.Errorf("screenshot: %v", err)
	}
	var ri api.ReloadInfo
	if err := c.Do(bg, "POST", "/v1/reload", nil, &ri); err != nil || !ri.OK {
		t.Errorf("reload: %v %+v", err, ri)
	}
	if err := c.Do(bg, "GET", "/v1/status", nil, &st); err != nil || st.Theme.Name != "t" || st.Theme.Source != "config" || st.Paused {
		t.Errorf("reload must drop API choices: %v %+v", err, st)
	}
	if err := c.Do(bg, "GET", "/v1/led", nil, &ls); err != nil || ls.Source == "api" {
		t.Errorf("reload must drop the LED override: %v %+v", err, ls)
	}
	if err := c.Do(bg, "PUT", "/v1/theme", map[string]string{"name": "other"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Do(bg, "DELETE", "/v1/theme", nil, &tc); err != nil || tc.Name != "t" || tc.Source != "config" {
		t.Errorf("reset theme: %v %+v", err, tc)
	}
}
