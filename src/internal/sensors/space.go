package sensors

import (
	"time"

	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

func init() {
	Register("space", newSpace)
}

type spaceSettings struct {
	base       `yaml:",inline"`
	History    int    `yaml:"history"`
	Name       string `yaml:"name"`
	MountPoint string `yaml:"mount_point"`
}

// space (plan §3.3), statfs. Instance space_<name>.
type space struct {
	env                    Env
	th                     Throttle
	name, mount            string
	free, used             *History
	freeMB, usedMB, sizeMB string
	sizeMBv                float64
	fault                  faultOnce
	statfs                 func(string, *unix.Statfs_t) error
}

func newSpace(node *yaml.Node, env Env) (Sensor, error) {
	var s spaceSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 300
	}
	mount := s.MountPoint
	if mount == "" {
		mount = "/"
	}
	name := s.Name
	if name == "" {
		// upstream: root when mount_point is unset or "/", else the mount point
		if mount == "/" {
			name = "root"
		} else {
			name = mount
		}
	}
	return &space{
		env: env, name: name, mount: mount, free: NewHistory(n), used: NewHistory(n),
		freeMB: "0", usedMB: "0", sizeMB: "0", statfs: unix.Statfs,
	}, nil
}

func (s *space) Name() string {
	return "space_" + s.name
}

func (s *space) Stop() {
}

func (s *space) read() {
	var st unix.Statfs_t
	var size, freeB float64
	if err := s.statfs(s.mount, &st); err != nil {
		// upstream reports zeros on error (-> NaN percentages); log once
		s.fault.fail(s.env, "space: statfs "+s.mount, err)
	} else {
		s.fault.ok()
		size = float64(st.Blocks) * float64(st.Bsize)
		freeB = float64(st.Bfree) * float64(st.Bsize)
	}
	usedB := size - freeB
	s.free.Push(fixed(freeB/size*100, 0))
	s.used.Push(fixed(usedB/size*100, 0))
	const mib = 1024 * 1024
	s.freeMB, s.usedMB, s.sizeMB = fixed(freeB/mib, 0), fixed(usedB/mib, 0), fixed(size/mib, 0)
	s.sizeMBv = size / mib
}

func (s *space) Sample(rate time.Duration, format string) Reading {
	if s.th.Due(s.env.now(), rate) {
		s.read()
	}
	mx := 100.0
	out := FormatNumeric(format, func(n int) (string, bool) {
		switch n {
		case 0:
			return s.mount, true
		case 1:
			return s.free.Join(), true
		case 2:
			return s.used.Join(), true
		case 3:
			return s.free.Last(), true
		case 4:
			return s.used.Last(), true
		case 5:
			mx = s.sizeMBv
			return s.freeMB, true
		case 6:
			mx = s.sizeMBv
			return s.usedMB, true
		case 7:
			mx = s.sizeMBv
			return s.sizeMB, true
		case 8:
			return "MiB", true
		}
		return "", false
	})
	return Reading{Value: out, Min: 0, Max: mx}
}
