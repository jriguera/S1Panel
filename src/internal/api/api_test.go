package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"s1panel/internal/config"
)

// testLog returns a logger that writes to the test log (shown on failure or with -v).
func testLog(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

type fake struct {
	Backend // unimplemented methods panic
	theme   string
	led     LEDState
	paused  bool
}

func (f *fake) Status(context.Context) (Status, error) {
	return Status{Version: "t", Theme: ThemeRef{Name: f.theme}}, nil
}

func (f *fake) Theme(context.Context) (ThemeChoice, error) {
	return ThemeChoice{Name: f.theme}, nil
}

func (f *fake) SetTheme(_ context.Context, n string) (ThemeChoice, error) {
	if n == "missing" {
		return ThemeChoice{}, Errorf(http.StatusNotFound, "theme %q not found", n)
	}
	if n == "broken" {
		return ThemeChoice{}, &Error{Code: http.StatusUnprocessableEntity, Message: "invalid", Details: []string{"a", "b"}}
	}
	f.theme = n
	return ThemeChoice{Name: n, Source: "api"}, nil
}

func (f *fake) LED(context.Context) (LEDState, error) {
	return LEDState{}, ErrLEDDisabled
}

func (f *fake) SetLED(_ context.Context, p LEDPatch) (LEDState, error) {
	if p.Intensity != nil {
		f.led.Intensity = *p.Intensity
	}
	return f.led, nil
}

func (f *fake) SetRotation(_ context.Context, p bool) (Rotation, error) {
	f.paused = p
	return Rotation{p}, nil
}

func (f *fake) Reload(context.Context) (ReloadInfo, error) {
	return ReloadInfo{}, errors.New("boom")
}

func (f *fake) Screenshot(context.Context) ([]byte, error) {
	return []byte("\x89PNG"), nil
}

func code(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return 0
}

func TestHandler(t *testing.T) {
	f := &fake{theme: "a"}
	srv := httptest.NewServer(Handler(f, ""))
	defer srv.Close()
	c := NewURLClient(srv.URL, "")
	ctx := context.Background()

	var tc ThemeChoice
	if err := c.Do(ctx, "PUT", "/v1/theme", map[string]string{"name": "b"}, &tc); err != nil || tc.Name != "b" || f.theme != "b" {
		t.Fatalf("set theme: %v %+v", err, tc)
	}
	cases := []struct {
		method, path string
		body         any
		want         int
	}{
		{"PUT", "/v1/theme", map[string]string{"name": "missing"}, 404},
		{"PUT", "/v1/theme", map[string]string{"nam": "x"}, 400},
		{"PUT", "/v1/theme", map[string]string{}, 400},
		{"PUT", "/v1/theme", map[string]string{"name": "broken"}, 422},
		{"GET", "/v1/led", nil, 409},
		{"POST", "/v1/reload", nil, 500},
		{"GET", "/v1/nope", nil, 404},
		{"DELETE", "/v1/status", nil, 404}, // catch-all route answers wrong methods too
	}
	for _, c2 := range cases {
		err := c.Do(ctx, c2.method, c2.path, c2.body, nil)
		if got := code(err); got != c2.want {
			t.Errorf("%s %s: got %d (%v), want %d", c2.method, c2.path, got, err, c2.want)
		}
	}
	err := c.Do(ctx, "PUT", "/v1/theme", map[string]string{"name": "broken"}, nil)
	var ae *Error
	if !errors.As(err, &ae) || len(ae.Details) != 2 {
		t.Errorf("details lost: %v", err)
	}

	n := 3
	var ls LEDState
	if err := c.Do(ctx, "PUT", "/v1/led", LEDPatch{Intensity: &n}, &ls); err != nil || ls.Intensity != 3 {
		t.Errorf("led: %v %+v", err, ls)
	}
	if err := c.Do(ctx, "PUT", "/v1/screens/rotation", Rotation{Paused: true}, nil); err != nil || !f.paused {
		t.Errorf("rotation: %v", err)
	}
	if b, err := c.Raw(ctx, "GET", "/v1/screen.png", nil); err != nil || !strings.HasPrefix(string(b), "\x89PNG") {
		t.Errorf("png: %v", err)
	}
}

func TestToken(t *testing.T) {
	srv := httptest.NewServer(Handler(&fake{theme: "a"}, "s3cret"))
	defer srv.Close()
	ctx := context.Background()
	if err := NewURLClient(srv.URL, "").Do(ctx, "GET", "/v1/status", nil, nil); code(err) != 401 {
		t.Errorf("no token: %v", err)
	}
	if err := NewURLClient(srv.URL, "wrong").Do(ctx, "GET", "/v1/status", nil, nil); code(err) != 401 {
		t.Errorf("bad token: %v", err)
	}
	if err := NewURLClient(srv.URL, "s3cret").Do(ctx, "GET", "/v1/status", nil, nil); err != nil {
		t.Errorf("good token: %v", err)
	}
}

func TestUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "s1") // t.TempDir paths can exceed the 104-byte sun_path
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "api.sock")
	if err := os.WriteFile(sock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.API{Enabled: true, Listen: sock + ":0600"}
	if _, err := Listen(cfg, &fake{}, testLog(t)); err == nil {
		t.Fatal("must refuse to replace a regular file")
	}
	os.Remove(sock)

	s, err := Listen(cfg, &fake{theme: "x"}, testLog(t))
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v %v", fi, err)
	}
	var st Status
	if err := NewUnixClient(sock).Do(context.Background(), "GET", "/v1/status", nil, &st); err != nil || st.Theme.Name != "x" {
		t.Errorf("status: %v %+v", err, st)
	}
	if !Probe("unix", sock) {
		t.Error("probe: live socket not seen")
	}
	if _, err := Listen(cfg, &fake{}, testLog(t)); err == nil {
		t.Error("must refuse a socket another daemon is serving")
	}
	// A restart replaces the stale socket file.
	s.Close()
	if Probe("unix", sock) {
		t.Error("probe: closed socket still answers")
	}
	s2, err := Listen(cfg, &fake{theme: "y"}, testLog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if err := NewClient("unix", sock, "").Do(context.Background(), "GET", "/v1/status", nil, &st); err != nil || st.Theme.Name != "y" {
		t.Errorf("after restart: %v %+v", err, st)
	}
	RemoveSocket(sock)
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Error("socket not removed")
	}
}

func TestTCPListen(t *testing.T) {
	s, err := Listen(config.API{Enabled: true, Listen: "127.0.0.1:0", Token: "k"}, &fake{theme: "z"}, testLog(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	addr := s.ln.Addr().String()
	if s.Socket() != "" || !Probe("tcp", addr) {
		t.Fatalf("tcp listener: %q", addr)
	}
	var st Status
	if err := NewClient("tcp", addr, "k").Do(context.Background(), "GET", "/v1/status", nil, &st); err != nil || st.Theme.Name != "z" {
		t.Errorf("status: %v %+v", err, st)
	}
}
