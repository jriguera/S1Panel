package sensors

import (
	"math"
	"net"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("network", newNetwork)
}

type networkSettings struct {
	base      `yaml:",inline"`
	History   int     `yaml:"history"`
	Interface string  `yaml:"interface"`
	Scaling   float64 `yaml:"scaling"`
}

// netSnap is what the collector publishes (plan §4.1: collectors publish under a mutex).
type netSnap struct {
	mtu, speed       float64
	rxB, txB         *History
	rxP, txP         *History
	rxBLast, txBLast float64
	rxPLast, txPLast float64
	maxRxB, maxTxB   float64
	maxRxP, maxTxP   float64
	ipv4, ipv6       string
	info             ifaceInfo
	iface            string // interface in use (differs from the setting with auto)
}

// network (plan §3.3). Values are per-interval deltas collected every `rate`.
// Simplified collector lifecycle (plan §7 #6): it runs from the first Sample until Stop,
// at the smallest rate requested so far.
type network struct {
	env     Env
	iface   string // collector goroutine only when auto
	auto    bool   // interface: auto (or empty): follow the default route
	scaling float64
	n       int
	mu      sync.Mutex
	snap    netSnap
	rate    time.Duration
	started bool
	stopped bool
	stop    chan struct{}
	done    chan struct{}
	fault   faultOnce
	// collector state
	last [4]float64 // rx bytes, tx bytes, rx packets, tx packets
}

func newNetwork(node *yaml.Node, env Env) (Sensor, error) {
	var s networkSettings
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	n := s.History
	if n == 0 {
		n = 300
	}
	iface := s.Interface
	auto := iface == "" || iface == "auto"
	if auto {
		iface = ""
	}
	sc := s.Scaling
	if sc == 0 {
		sc = 1.5
	}
	return &network{
		env: env, iface: iface, auto: auto, scaling: sc, n: n,
		snap: netSnap{
			iface: iface,
			mtu:   1500,
			speed: 1000,
			ipv4:  "n/a",
			ipv6:  "n/a",
			rxB:   NewHistory(n),
			txB:   NewHistory(n),
			rxP:   NewHistory(n),
			txP:   NewHistory(n),
		},
		stop: make(chan struct{}), done: make(chan struct{}),
	}, nil
}

// Name is fixed for auto so themes can refer to it; {0} shows the real interface.
func (s *network) Name() string {
	if s.auto {
		return "network_auto"
	}
	return "network_" + s.iface
}

func (s *network) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	started := s.started
	s.mu.Unlock()
	close(s.stop)
	if started {
		<-s.done
	}
}

// bytesToDataRate is upstream bytes_to_data_rate, unit strings kept as is (plan §3.3).
func bytesToDataRate(bytes float64, bits bool) string {
	v := bytes
	if bits {
		v *= 8
	}
	kb := v / 1024
	mb := kb / 1024
	gb := mb / 1024
	switch {
	case gb >= 1:
		if bits {
			return fixed(gb, 3) + " Gbit/s"
		}
		return fixed(gb, 3) + "Gb/s"
	case mb >= 1:
		if bits {
			return fixed(mb, 1) + " Mbit/s"
		}
		return fixed(mb, 2) + " Mb/s"
	case kb >= 1:
		if bits {
			return fixed(kb, 0) + " kbit/s"
		}
		return fixed(kb, 2) + " Kb/s"
	}
	// upstream prints the byte count even in bits mode
	if bits {
		return num(bytes) + " bit/s"
	}
	return num(bytes) + " B/s"
}

func maxOf(h *History) float64 {
	m := math.Inf(-1)
	for _, v := range h.Values() {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > m {
			m = f
		}
	}
	if math.IsInf(m, -1) {
		return 0
	}
	return m
}

// ipAddrs returns the first IPv4 and IPv6 addresses of the interface, "n/a" if none.
// Node's os.networkInterfaces "internal" means loopback.
func ipAddrs(iface string) (string, string) {
	v4, v6 := "n/a", "n/a"
	ifc, err := net.InterfaceByName(iface)
	if err != nil || ifc.Flags&net.FlagLoopback != 0 {
		return v4, v6
	}
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ip4 := ipn.IP.To4(); ip4 != nil {
			if v4 == "n/a" {
				v4 = ip4.String()
			}
		} else if v6 == "n/a" {
			v6 = ipn.IP.String()
		}
	}
	return v4, v6
}

// collect reads /sys/class/net/<if> once and publishes the deltas.
func (s *network) collect() {
	if s.auto {
		if cur := activeIface(); cur != s.iface {
			if s.iface != "" {
				s.env.log().Info("network_auto: interface changed", "from", s.iface, "to", cur)
			}
			s.iface = cur
			s.last = [4]float64{} // new counters: no fake spike
		}
		if s.iface == "" {
			s.fault.fail(s.env, "network_auto: no active interface", nil)
			return
		}
	}
	base := sysPath("class/net", s.iface)
	paths := []string{
		filepath.Join(base, "statistics/rx_bytes"), filepath.Join(base, "statistics/tx_bytes"),
		filepath.Join(base, "statistics/rx_packets"), filepath.Join(base, "statistics/tx_packets"),
	}
	var cur [4]float64
	for i, p := range paths {
		v, err := readFloat(p)
		if err != nil {
			s.fault.fail(s.env, "network: stats read error", err)
			return
		}
		cur[i] = v
	}
	mtu, errM := readFloat(filepath.Join(base, "mtu"))
	speed, errS := readFloat(filepath.Join(base, "speed")) // EINVAL on some links (wifi, down)
	s.fault.ok()
	var d [4]float64
	for i := range cur {
		if s.last[i] != 0 { // upstream: first delta is 0
			d[i] = cur[i] - s.last[i]
		}
		s.last[i] = cur[i]
	}
	v4, v6 := ipAddrs(s.iface)
	info := readIfaceInfo(s.iface, errS == nil, speed)
	s.mu.Lock()
	defer s.mu.Unlock()
	sn := &s.snap
	if errM == nil {
		sn.mtu = mtu
	}
	if errS == nil {
		sn.speed = speed
	}
	sn.rxB.Push(num(d[0]))
	sn.txB.Push(num(d[1]))
	sn.rxP.Push(num(d[2]))
	sn.txP.Push(num(d[3]))
	sn.rxBLast, sn.txBLast, sn.rxPLast, sn.txPLast = d[0], d[1], d[2], d[3]
	sn.maxRxB, sn.maxTxB = maxOf(sn.rxB), maxOf(sn.txB)
	sn.maxRxP, sn.maxTxP = maxOf(sn.rxP), maxOf(sn.txP)
	sn.ipv4, sn.ipv6 = v4, v6
	sn.info = info
	sn.iface = s.iface
}

func (s *network) run() {
	defer close(s.done)
	s.collect()
	for {
		s.mu.Lock()
		r := s.rate
		s.mu.Unlock()
		if r < 100*time.Millisecond {
			r = time.Second // upstream DEFAULT_RATE_MS when rate is 0
		}
		t := time.NewTimer(r)
		select {
		case <-s.stop:
			t.Stop()
			return
		case <-t.C:
			s.collect()
		}
	}
}

func (s *network) Sample(rate time.Duration, format string) Reading {
	s.mu.Lock()
	if s.rate == 0 || rate < s.rate {
		s.rate = rate
	}
	if !s.started && !s.stopped {
		s.started = true
		go s.run()
	}
	s.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	sn := &s.snap
	absMax := sn.speed * 0.125 * 1024 * 1024
	scaled := func(m float64) float64 {
		if s.scaling == 0 {
			return absMax
		}
		return math.Min(math.Ceil(m*s.scaling), absMax)
	}
	mx := absMax
	out := Format(format, func(key string) (string, bool) {
		n, err := strconv.Atoi(key)
		if err != nil {
			return sn.info.field(key)
		}
		switch n {
		case 0:
			return sn.iface, true
		case 1:
			mx = scaled(sn.maxRxB)
			return sn.rxB.Last(), true
		case 2:
			mx = scaled(sn.maxRxB)
			return sn.rxB.Join(), true
		case 3:
			mx = scaled(sn.maxRxB)
			return bytesToDataRate(sn.rxBLast, false), true
		case 4:
			mx = scaled(sn.maxTxB)
			return sn.txB.Last(), true
		case 5:
			mx = scaled(sn.maxTxB)
			return sn.txB.Join(), true
		case 6:
			mx = scaled(sn.maxTxB)
			return bytesToDataRate(sn.txBLast, false), true
		case 7:
			mx = sn.maxRxP
			return sn.rxP.Last(), true
		case 8:
			mx = sn.maxRxP
			return sn.rxP.Last() + " rx/pps", true
		case 9:
			mx = sn.maxRxP
			return sn.rxP.Join(), true
		case 10:
			mx = sn.maxTxP
			return sn.txP.Last(), true
		case 11:
			mx = sn.maxTxP
			return sn.txP.Last() + " tx/pps", true
		case 12:
			mx = sn.maxTxP
			return sn.txP.Join(), true
		case 13:
			return num(sn.speed), true
		case 14:
			return num(sn.mtu), true
		case 15:
			return bytesToDataRate(sn.rxBLast, true), true
		case 16:
			return bytesToDataRate(sn.txBLast, true), true
		case 17:
			return sn.ipv4, true
		case 18:
			return sn.ipv6, true
		}
		return "", false
	})
	return Reading{Value: out, Min: 0, Max: mx}
}
