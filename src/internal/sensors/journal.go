package sensors

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("journal", newJournal)
}

type journalSettings struct {
	base    `yaml:",inline"`
	Lines   int      `yaml:"lines"`   // messages kept (default 33)
	Exclude []string `yaml:"exclude"` // SYSLOG_IDENTIFIERs to drop
	Timeout int      `yaml:"timeout"` // ms (default 5000)
}

// journal replaces journal-syslog.sh (journalctl | jq). It runs
// `journalctl -o json` in the background and parses the JSON itself.
//
//	{N}      message N (0 = oldest of the window)
//	{lines}  number of messages
type journal struct {
	env     Env
	s       journalSettings
	th      Throttle
	mu      sync.Mutex
	lines   []string
	running bool
	stopped bool
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	fault   faultOnce
}

// journalctlCmd is injectable for tests.
var journalctlCmd = func(ctx context.Context, n int, timeout time.Duration) (string, error) {
	out, code, err := runCommand(ctx, "", "journalctl -q -n "+strconv.Itoa(n)+" -o json", timeout)
	if err == nil && code != 0 {
		err = errors.New("journalctl exit code " + strconv.Itoa(code))
	}
	return out, err
}

func newJournal(node *yaml.Node, env Env) (Sensor, error) {
	var s journalSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.Lines <= 0 {
		s.Lines = 33
	}
	if s.Timeout <= 0 {
		s.Timeout = 5000
	}
	return &journal{env: env, s: s}, nil
}

func (j *journal) Name() string {
	return "journal"
}

func (j *journal) Stop() {
	j.mu.Lock()
	j.stopped = true
	if j.cancel != nil {
		j.cancel()
	}
	j.mu.Unlock()
	j.wg.Wait()
}

// cleanMessage mirrors the jq gsub("^\\s+|\\s+$|\\n"; "").
func cleanMessage(m string) string {
	return strings.ReplaceAll(strings.TrimSpace(m), "\n", "")
}

// parseJournal keeps the MESSAGE of entries whose identifier is not excluded.
// MESSAGE may be a byte array for binary data; those entries are decoded as text.
func parseJournal(out string, exclude []string) []string {
	ex := map[string]bool{}
	for _, e := range exclude {
		ex[e] = true
	}
	var res []string
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var e struct {
			Message json.RawMessage `json:"MESSAGE"`
			Ident   string          `json:"SYSLOG_IDENTIFIER"`
		}
		if json.Unmarshal([]byte(l), &e) != nil || ex[e.Ident] || len(e.Message) == 0 {
			continue
		}
		var msg string
		if json.Unmarshal(e.Message, &msg) != nil {
			var b []byte
			var ints []int
			if json.Unmarshal(e.Message, &ints) != nil {
				continue
			}
			for _, v := range ints {
				b = append(b, byte(v))
			}
			msg = string(b)
		}
		res = append(res, cleanMessage(msg))
	}
	return res
}

func (j *journal) run(ctx context.Context) {
	defer j.wg.Done()
	// read extra entries so the window stays full after exclusions
	out, err := journalctlCmd(ctx, j.s.Lines*(1+len(j.s.Exclude)), time.Duration(j.s.Timeout)*time.Millisecond)
	lines := parseJournal(out, j.s.Exclude)
	if len(lines) > j.s.Lines {
		lines = lines[len(lines)-j.s.Lines:]
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.running = false
	if j.stopped {
		return
	}
	if err != nil {
		j.fault.fail(j.env, "journal: journalctl failed", err)
		return
	}
	j.fault.ok()
	j.lines = lines
}

func (j *journal) Sample(rate time.Duration, format string) Reading {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.th.Due(j.env.now(), rate) && !j.running && !j.stopped {
		j.running = true
		ctx, cancel := context.WithCancel(context.Background())
		j.cancel = cancel
		j.wg.Add(1)
		go j.run(ctx)
	}
	out := Format(format, func(key string) (string, bool) {
		if key == "lines" {
			return strconv.Itoa(len(j.lines)), true
		}
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(j.lines) {
			return "", false
		}
		return j.lines[i], true
	})
	return Reading{Value: out, Min: 0, Max: float64(len(j.lines))}
}
