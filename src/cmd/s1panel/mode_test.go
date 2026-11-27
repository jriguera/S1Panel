package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"s1panel/internal/api"
	"s1panel/internal/config"
)

type stub struct{ api.Backend }

func (stub) Status(context.Context) (api.Status, error) {
	return api.Status{Version: "stub", Theme: api.ThemeRef{Name: "t"}}, nil
}

func TestModeSelection(t *testing.T) {
	dir, err := os.MkdirTemp("", "s1m")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "a.sock")
	cfgPath := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(cfgPath, []byte("api:\n  listen: "+sock+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runIt := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := run(append([]string{"--config", cfgPath}, args...), &o, &e)
		return code, o.String(), e.String()
	}

	if code, _, e := runIt("--client"); code != 1 || !strings.Contains(e, "not reachable") {
		t.Errorf("--client without daemon: %d %s", code, e)
	}
	if code, _, _ := runIt("status"); code != 1 {
		t.Errorf("status without daemon: %d", code)
	}
	if code, _, _ := runIt("--server", "--client"); code != 2 {
		t.Errorf("exclusive flags: %d", code)
	}
	if code, _, _ := runIt("--server", "status"); code != 2 {
		t.Errorf("--server with command: %d", code)
	}
	if code, _, e := runIt("bogus"); code != 2 || !strings.Contains(e, "unknown command") {
		t.Errorf("unknown: %d %s", code, e)
	}

	s, err := api.Listen(config.API{Enabled: true, Listen: sock}, stub{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if code, o, e := runIt(); code != 0 || !strings.Contains(o, "s1panel stub") {
		t.Errorf("auto client: %d %q %q", code, o, e)
	}
	if code, o, _ := runIt("--json", "status"); code != 0 || !strings.Contains(o, `"version": "stub"`) {
		t.Errorf("json status: %d %q", code, o)
	}
	if code, _, _ := runIt("--listen", filepath.Join(dir, "none.sock"), "--client"); code != 1 {
		t.Errorf("--listen override: %d", code)
	}
	if code, _, e := runIt("--listen", "nonsense", "status"); code != 2 || !strings.Contains(e, "api.listen") {
		t.Errorf("bad --listen: %d %s", code, e)
	}
}
