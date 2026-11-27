package sensors

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
	"s1panel/internal/config"
	"s1panel/internal/theme"
)

// Filesystem roots; tests point them at fake trees.
var (
	ProcRoot = "/proc"
	SysRoot  = "/sys"
)

func procPath(p ...string) string { return filepath.Join(append([]string{ProcRoot}, p...)...) }
func sysPath(p ...string) string  { return filepath.Join(append([]string{SysRoot}, p...)...) }

// base is inlined in every settings struct so strict decoding accepts `type`.
type base struct {
	Type string `yaml:"type"`
}

// decode strictly decodes a sensor's settings; a nil node leaves the defaults.
func decode(node *yaml.Node, out any) error {
	if node == nil {
		return nil
	}
	return config.DecodeStrict(node, out)
}

func readTrim(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func readFloat(p string) (float64, error) {
	s, err := readTrim(p)
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(s, 64)
}

// faultOnce logs the first error of a streak (upstream `_fault` flag); ok() ends the streak.
type faultOnce struct {
	mu     sync.Mutex
	failed bool
}

func (f *faultOnce) fail(env Env, msg string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.failed {
		f.failed = true
		env.log().Error(msg, "err", err)
	}
}

func (f *faultOnce) ok() {
	f.mu.Lock()
	f.failed = false
	f.mu.Unlock()
}

// num renders a number like JS String(n).
func num(v float64) string {
	return theme.FormatNumber(v)
}

// fixed renders like JS n.toFixed(d).
func fixed(v float64, d int) string {
	return theme.ToFixed(v, d)
}
