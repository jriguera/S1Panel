package sensors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"
)

func init() { Register("exec", newExec) }

type execSettings struct {
	base      `yaml:",inline"`
	Name      string `yaml:"name"`
	Command   string `yaml:"command"`
	Timeout   int    `yaml:"timeout"` // milliseconds, like exec.js
	CSV       bool   `yaml:"csv"`
	Separator string `yaml:"separator"`
	Lines     *int   `yaml:"lines"` // 0 = all lines (raw mode)
}

// ExecOutputLimit caps the captured stdout (plan §3.3).
const ExecOutputLimit = 1 << 20

// execData is the parsed result of the last successful run.
type execData struct {
	success  bool
	exitCode int
	headers  []string
	rows     [][]string // CSV rows (without headers)
	lines    []string   // raw mode
}

// exec (plan §3.3). The command runs in a goroutine so a slow script never blocks the
// engine; Sample formats the latest data.
type execSensor struct {
	env   Env
	s     execSettings
	th    Throttle
	fault faultOnce

	mu      sync.Mutex
	data    execData
	running bool
	stopped bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func newExec(node *yaml.Node, env Env) (Sensor, error) {
	var s execSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.Name == "" {
		return nil, errors.New("exec: name is required")
	}
	if s.Command == "" {
		return nil, errors.New("exec: command is required")
	}
	if s.Timeout <= 0 {
		s.Timeout = 5000
	}
	if s.Separator == "" {
		s.Separator = ";"
	}
	if s.Lines == nil {
		n := 100
		s.Lines = &n
	}
	mode := "raw"
	if s.CSV {
		mode = "csv"
	}
	env.log().Info("exec_"+s.Name+": "+s.Command, "mode", mode, "separator", s.Separator, "timeout_ms", s.Timeout)
	return &execSensor{env: env, s: s}, nil
}

func (e *execSensor) Name() string { return "exec_" + e.s.Name }

func (e *execSensor) Stop() {
	e.mu.Lock()
	e.stopped = true
	if e.cancel != nil {
		e.cancel()
	}
	e.mu.Unlock()
	e.wg.Wait()
}

// limitedBuffer keeps at most n bytes and drops the rest.
type limitedBuffer struct {
	buf bytes.Buffer
	n   int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := l.n - l.buf.Len(); room > 0 {
		if len(p) > room {
			l.buf.Write(p[:room])
		} else {
			l.buf.Write(p)
		}
	}
	return len(p), nil
}

// runCommand runs sh -c in scripts_dir with a timeout, killing the process group.
func runCommand(ctx context.Context, dir, command string, timeout time.Duration) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if dir != "" {
		// exec reports a bad Dir as "fork/exec /bin/sh: no such file", which misleads.
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return "", -1, fmt.Errorf("scripts_dir %s is not a directory", dir)
		}
	}
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out := &limitedBuffer{n: ExecOutputLimit}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return "", -1, err
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()
	var err error
	select {
	case err = <-waitErr:
	case <-ctx.Done():
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-waitErr
		return out.buf.String(), -1, ctx.Err()
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			return out.buf.String(), -1, err
		}
	}
	return out.buf.String(), code, nil
}

// splitCSVLine splits on sep; `"` toggles quoting; fields are trimmed (plan §3.3).
func splitCSVLine(line, sep string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for i := 0; i < len(line); {
		if line[i] == '"' {
			quoted = !quoted
			i++
			continue
		}
		if !quoted && strings.HasPrefix(line[i:], sep) {
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
			i += len(sep)
			continue
		}
		cur.WriteByte(line[i])
		i++
	}
	return append(out, strings.TrimSpace(cur.String()))
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func (e *execSensor) parse(out string, code int) execData {
	d := execData{success: code == 0, exitCode: code}
	lines := nonEmptyLines(out)
	if e.s.CSV {
		if len(lines) > 0 {
			d.headers = splitCSVLine(lines[0], e.s.Separator)
			for _, l := range lines[1:] {
				d.rows = append(d.rows, splitCSVLine(l, e.s.Separator))
			}
		}
		return d
	}
	if n := *e.s.Lines; n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	d.lines = lines
	return d
}

func (e *execSensor) run(ctx context.Context) {
	defer e.wg.Done()
	out, code, err := runCommand(ctx, e.env.ScriptsDir, e.s.Command, time.Duration(e.s.Timeout)*time.Millisecond)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running = false
	if err != nil && e.stopped {
		return
	}
	if err != nil {
		// keep the previous data, flag the failure (plan §3.3)
		e.fault.fail(e.env, "exec_"+e.s.Name+": command failed", err)
		e.data.success = false
		e.data.exitCode = code
		return
	}
	if code != 0 {
		// exec.js: a failed run only updates success/exit_code, data is kept
		e.fault.fail(e.env, "exec_"+e.s.Name+": exit code "+strconv.Itoa(code), nil)
		e.data.success = false
		e.data.exitCode = code
		return
	}
	e.fault.ok()
	e.data = e.parse(out, code)
}

func (e *execSensor) json() string {
	var v any
	if e.s.CSV {
		rows := make([]map[string]string, 0, len(e.data.rows))
		for _, r := range e.data.rows {
			m := map[string]string{}
			for i, h := range e.data.headers {
				if i < len(r) {
					m[h] = r[i]
				} else {
					m[h] = ""
				}
			}
			rows = append(rows, m)
		}
		v = rows
	} else {
		v = e.data.lines
		if e.data.lines == nil {
			v = []string{}
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func (e *execSensor) Sample(rate time.Duration, format string) Reading {
	if e.th.Due(e.env.now(), rate) {
		e.mu.Lock()
		if !e.running && !e.stopped {
			e.running = true
			ctx, cancel := context.WithCancel(context.Background())
			e.cancel = cancel
			e.wg.Add(1)
			go e.run(ctx)
		}
		e.mu.Unlock()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	d := e.data
	out := Format(format, func(key string) (string, bool) {
		switch key {
		case "success":
			return strconv.FormatBool(d.success), true
		case "exit_code":
			return strconv.Itoa(d.exitCode), true
		case "json":
			return e.json(), true
		}
		if e.s.CSV {
			switch key {
			case "columns":
				return strconv.Itoa(len(d.headers)), true
			case "rows":
				return strconv.Itoa(len(d.rows)), true
			case "headers":
				return strings.Join(d.headers, ","), true
			}
			row, col, hasCol := strings.Cut(key, ".")
			i, err := strconv.Atoi(row)
			if err != nil || i < 0 || i >= len(d.rows) {
				return "", false
			}
			cell := func(j int) string {
				if j < len(d.rows[i]) {
					return d.rows[i][j]
				}
				return ""
			}
			if !hasCol {
				vals := make([]string, len(d.headers))
				for j := range d.headers {
					vals[j] = cell(j)
				}
				return strings.Join(vals, e.s.Separator), true
			}
			for j, h := range d.headers {
				if h == col {
					return cell(j), true
				}
			}
			return "", false
		}
		switch key {
		case "lines":
			return strconv.Itoa(len(d.lines)), true
		case "all":
			return strings.Join(d.lines, "\n"), true
		}
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(d.lines) {
			return "", false
		}
		return d.lines[i], true
	})
	// CSV max = number of columns (kept, plan §7 #3); raw max = line count
	mx := float64(len(d.lines))
	if e.s.CSV {
		mx = float64(len(d.headers))
	}
	return Reading{Value: out, Min: 0, Max: mx}
}
