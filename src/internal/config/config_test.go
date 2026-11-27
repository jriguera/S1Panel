package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestEmptyIsValid(t *testing.T) {
	c, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Engine.Poll != time.Second || c.LCD.Keepalive != 1600*time.Millisecond || !c.LCD.Enabled {
		t.Error("defaults")
	}
	if !c.LED.Enabled || c.LED.Theme != "" || c.LED.Intensity != 0 || c.LED.Speed != 0 || c.LED.VendorID != 0x1a86 {
		t.Errorf("led enabled, theme/intensity/speed unset (theme JSON decides): %+v", c.LED)
	}
	if c.Fonts.Families["Arial"].Regular != "LiberationSans-Regular.ttf" {
		t.Error("font defaults")
	}
}

func TestFull(t *testing.T) {
	c, err := Parse([]byte(`
engine:
  poll: 250ms
led:
  enabled: true
  device: /dev/s1panel-led
  intensity: 4
fonts:
  families:
    Arial: { regular: Custom.ttf }
sensors:
  - type: clock
  - type: exec
    name: uptime
    command: "cat /proc/uptime"
    timeout: 5s
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Engine.Poll != 250*time.Millisecond {
		t.Error("poll")
	}
	if !c.LED.Enabled || c.LED.Theme != "" || c.LED.Intensity != 4 || c.LED.Speed != 0 || c.LED.VendorID != 0x1a86 {
		t.Errorf("led: only intensity set %+v", c.LED)
	}
	if c.Fonts.Families["Arial"].Regular != "Custom.ttf" || c.Fonts.Families["monospace"].Regular == "" {
		t.Error("font merge")
	}
	if len(c.Sensors) != 2 || c.Sensors[1].Type != "exec" {
		t.Fatal("sensors")
	}
	var ex struct {
		Type    string        `yaml:"type"`
		Name    string        `yaml:"name"`
		Command string        `yaml:"command"`
		Timeout time.Duration `yaml:"timeout"`
	}
	if err := c.Sensors[1].Node.Decode(&ex); err != nil || ex.Timeout != 5*time.Second || ex.Name != "uptime" {
		t.Errorf("sensor node %v %+v", err, ex)
	}
}

func TestStrict(t *testing.T) {
	for _, in := range []string{"engine:\n  pol: 1s\n", "typo: 1\n", "led:\n  intensty: 3\n", "sensors:\n  - name: x\n", "led:\n  speed: 9\n"} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("accepted %q", strings.TrimSpace(in))
		}
	}
	c, err := Parse([]byte("led:\n  enabled: false\n"))
	if err != nil || c.LED.Enabled {
		t.Error("led.enabled: false must disable LED control")
	}
}

func TestAPIAddr(t *testing.T) {
	cases := []struct {
		listen, network, addr string
	}{
		{"/run/s1panel/api.sock", "unix", "/run/s1panel/api.sock"},
		{"./api.sock", "unix", "./api.sock"},
		{"127.0.0.1:8686", "tcp", "127.0.0.1:8686"},
		{":8686", "tcp", ":8686"},
		{"[::1]:8686", "tcp", "[::1]:8686"},
		{"localhost:8686", "tcp", "localhost:8686"},
		{"api.sock", "", ""},
		{"host:70000", "", ""},
		{"host:http", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		n, a, err := API{Listen: c.listen}.Addr()
		if c.network == "" {
			if err == nil {
				t.Errorf("%q: want error, got %s %s", c.listen, n, a)
			}
			continue
		}
		if err != nil || n != c.network || a != c.addr {
			t.Errorf("%q: got %s %s %v", c.listen, n, a, err)
		}
	}
}

func TestAPIValidate(t *testing.T) {
	if _, err := Parse([]byte("api:\n  listen: nope\n")); err == nil {
		t.Error("bad listen accepted")
	}
	if _, err := Parse([]byte("api:\n  socket_mode: \"0600\"\n")); err == nil {
		t.Error("removed socket_mode key accepted")
	}
	if _, err := Parse([]byte("api:\n  enabled: false\n  listen: nope\n")); err != nil {
		t.Errorf("disabled API must not be validated: %v", err)
	}
	c, err := Parse([]byte("api:\n  listen: 127.0.0.1:9000\n"))
	if err != nil || c.API.Listen != "127.0.0.1:9000" {
		t.Errorf("tcp: %+v %v", c.API, err)
	}
}

func TestAPIEndpointMode(t *testing.T) {
	cases := []struct {
		listen, path string
		mode         os.FileMode
	}{
		{"/run/s1panel/api.sock", "/run/s1panel/api.sock", 0o660},
		{"/run/s1panel/api.sock:0600", "/run/s1panel/api.sock", 0o600},
		{"/run/s1panel/api.sock:666", "/run/s1panel/api.sock", 0o666},
		{"./a.sock:0660", "./a.sock", 0o660},
		{"/tmp/a:b/x.sock", "/tmp/a:b/x.sock", 0o660},
		{"/tmp/x.sock:abc", "/tmp/x.sock:abc", 0o660},
		{"/tmp/x.sock:0999", "/tmp/x.sock:0999", 0o660},
		{"/tmp/x.sock:01777", "/tmp/x.sock:01777", 0o660},
	}
	for _, c := range cases {
		n, p, m, err := API{Listen: c.listen}.Endpoint()
		if err != nil || n != "unix" || p != c.path || m != c.mode {
			t.Errorf("%q: got %s %q %04o %v", c.listen, n, p, m, err)
		}
	}
	if _, _, m, _ := (API{Listen: "127.0.0.1:8686"}).Endpoint(); m != 0 {
		t.Errorf("tcp mode %o", m)
	}
}
