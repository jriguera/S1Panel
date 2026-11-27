package sensors

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func withProcRoot(t *testing.T, files map[string]string) {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, files)
	old := ProcRoot
	ProcRoot = root
	t.Cleanup(func() { ProcRoot = old })
}

func TestUptime(t *testing.T) {
	withProcRoot(t, map[string]string{"uptime": "273125.42 1000.00\n"})
	c := newTestClock()
	s := mustNew(t, "uptime", "type: uptime", c.env())
	if got := s.Sample(time.Second, "{0}|{1}|{2}").Value; got != "3 days, 3 h, 52 min|3d 3h|273125" {
		t.Errorf("%q", got)
	}
	if uptimeShort(3700) != "1h 1m" || uptimeShort(59) != "0m" {
		t.Error("short")
	}
}

func TestLoad(t *testing.T) {
	withProcRoot(t, map[string]string{"loadavg": "0.5 1.25 2 1/200 300\n"})
	c := newTestClock()
	s := mustNew(t, "load", "type: load\nhistory: 3\ninterval: 1m", c.env())
	r := s.Sample(time.Second, "{0};{1};{2};{3}")
	if r.Value != "0.50;1.25;2.00;0,0,1.25" {
		t.Errorf("%q", r.Value)
	}
	if r.Max < 1.25 {
		t.Errorf("max %v", r.Max)
	}
	writeTree(t, ProcRoot, map[string]string{"loadavg": "0.5 3 2 1/200 300\n"})
	c.Add(30 * time.Second) // sampled, not yet pushed
	if got := s.Sample(time.Second, "{1} {3}").Value; got != "3.00 0,0,1.25" {
		t.Errorf("%q", got)
	}
	c.Add(31 * time.Second)
	if got := s.Sample(time.Second, "{3}").Value; got != "0,1.25,3.00" {
		t.Errorf("%q", got)
	}
	if _, err := New("load", yamlNode(t, "type: load\ninterval: x"), c.env()); err == nil {
		t.Error("bad interval accepted")
	}
}

func pidStat(comm string, ticks, rss int) string {
	// pid (comm) state ppid pgrp session tty tpgid flags minflt cminflt majflt cmajflt utime stime ... rss(24th)
	f := []string{"S", "1", "1", "1", "0", "-1", "0", "0", "0", "0", "0", itoa(ticks), "0",
		"0", "0", "20", "0", "1", "0", "100", "1000", itoa(rss), "0"}
	return "1 (" + comm + ") " + strings.Join(f, " ")
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestTopProcs(t *testing.T) {
	withProcRoot(t, map[string]string{
		"meminfo":  "MemTotal:       1000000 kB\n",
		"1/stat":   pidStat("init", 100, 1000),
		"20/stat":  pidStat("my proc) x", 100, 100),
		"300/stat": pidStat("busy", 100, 10),
		"self/x":   "",
	})
	c := newTestClock()
	s := mustNew(t, "top_procs", "type: top_procs\ncount: 2", c.env())
	// first sample ranks by memory
	if got := s.Sample(time.Second, "{rows} {0.name} {1.name}").Value; got != "2 init my proc) x" {
		t.Errorf("%q", got)
	}
	writeTree(t, ProcRoot, map[string]string{"300/stat": pidStat("busy", 300, 10)})
	c.Add(2 * time.Second)
	// 200 ticks in 2s = 100% of one core
	got := s.Sample(time.Second, "{0.pid} {0.name} {0.cpu_pct} {1.cpu_pct} {9.name}").Value
	if got != "300 busy 100.0 0.0 " {
		t.Errorf("%q", got)
	}
}

func TestParseJournal(t *testing.T) {
	out := `{"MESSAGE":"  hello\n","SYSLOG_IDENTIFIER":"a"}
{"MESSAGE":"skip","SYSLOG_IDENTIFIER":"podman"}
{"MESSAGE":[104,105],"SYSLOG_IDENTIFIER":"b"}
garbage
`
	got := parseJournal(out, []string{"podman"})
	if strings.Join(got, "|") != "hello|hi" {
		t.Errorf("%q", got)
	}
}

func TestJournal(t *testing.T) {
	old := journalctlCmd
	t.Cleanup(func() { journalctlCmd = old })
	journalctlCmd = func(ctx context.Context, n int, _ time.Duration) (string, error) {
		return `{"MESSAGE":"one"}` + "\n" + `{"MESSAGE":"two"}` + "\n" + `{"MESSAGE":"three"}`, nil
	}
	c := newTestClock()
	s := mustNew(t, "journal", "type: journal\nlines: 2", c.env())
	s.Sample(time.Second, "{0}")
	s.(*journal).wg.Wait()
	if got := s.Sample(time.Second, "{lines}:{0},{1},{2}").Value; got != "2:two,three," {
		t.Errorf("%q", got)
	}
}

func TestNetinfo(t *testing.T) {
	withProcRoot(t, map[string]string{
		"net/route": "Iface\tDestination\tGateway\tFlags\n" +
			"eth0\t0001A8C0\t00000000\t0001\n" +
			"eth0\t00000000\t0101A8C0\t0003\n",
	})
	sys := t.TempDir()
	writeTree(t, sys, map[string]string{
		"class/net/eth0/operstate": "up\n",
		"class/net/eth0/address":   "aa:bb:cc:dd:ee:ff\n",
		"class/net/eth0/mtu":       "1500\n",
	})
	oldSys, oldAddrs := SysRoot, ifaceAddrs
	SysRoot = sys
	t.Cleanup(func() { SysRoot, ifaceAddrs = oldSys, oldAddrs })
	ifaceAddrs = func(string) ([]net.Addr, error) {
		_, n4, _ := net.ParseCIDR("192.168.1.10/26")
		n4.IP = net.ParseIP("192.168.1.10")
		n6 := &net.IPNet{IP: net.ParseIP("fe80::1"), Mask: net.CIDRMask(64, 128)}
		g6 := &net.IPNet{IP: net.ParseIP("2001:db8::5"), Mask: net.CIDRMask(64, 128)}
		return []net.Addr{n6, n4, g6}, nil
	}
	i := readIfaceInfo("eth0", true, 2500)
	want := ifaceInfo{State: "up", MAC: "aa:bb:cc:dd:ee:ff", IPv4: "192.168.1.10", Prefix: "26",
		Netmask: "255.255.255.192", Gateway: "192.168.1.1", IPv6: "2001:db8::5", Speed: "2Gbps", MTU: "1500"}
	if i != want {
		t.Errorf("%+v", i)
	}
	if v, _ := i.field("cidr"); v != "192.168.1.10/26" {
		t.Error(v)
	}
	if formatLinkSpeed(false, 0) != "-" || formatLinkSpeed(true, 100) != "100Mbps" {
		t.Error("speed")
	}
}

func TestSystemdFailed(t *testing.T) {
	oldF, oldS := systemctlFailed, systemctlShow
	t.Cleanup(func() { systemctlFailed, systemctlShow = oldF, oldS })
	systemctlFailed = func(context.Context) (string, error) {
		return "● foo.service loaded failed failed Foo\nbar.timer loaded failed failed Bar\n", nil
	}
	systemctlShow = func(_ context.Context, svc string) (string, error) {
		if svc == "foo.service" {
			return "ActiveState=failed\nResult=exit-code\nExecMainStatus=2\nUnitFileState=enabled\n" +
				"InactiveEnterTimestamp=Mon 2026-11-23 10:30:45 CET\n", nil
		}
		return "ActiveState=failed\nResult=timeout\nStatusText=bad\nthing\nUnitFileState=static\n", nil
	}
	c := newTestClock()
	s := mustNew(t, "systemd", "type: systemd\nname: failed\nfailed: true", c.env())
	if s.Name() != "systemd_failed" {
		t.Fatal(s.Name())
	}
	got := s.Sample(time.Second,
		"{rows}|{0.service}|{0.code}|{0.message}|{0.unit_file_symbol}|{0.since}|{1.service}|{1.code}|{1.message}|{1.unit_file_symbol}|{2.service}|{14}").Value
	want := "2|foo|2|exit-code|✔|Mon 2026-11-23 10:30:45 CET|bar.timer|1|bad|◆||✗"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if _, err := New("systemd", yamlNode(t, "type: systemd\nfailed: true\nservices: [a]"), c.env()); err == nil {
		t.Error("failed+services accepted")
	}
}

func TestActiveIface(t *testing.T) {
	sys := t.TempDir()
	oldSys := SysRoot
	SysRoot = sys
	t.Cleanup(func() { SysRoot = oldSys })
	hdr := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n"

	// lowest-metric IPv4 default route wins; down routes and non-default ignored
	withProcRoot(t, map[string]string{"net/route": hdr +
		"wg0\t00000000\t00000000\t0000\t0\t0\t0\t00000000\t0\t0\t0\n" + // not RTF_UP
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n" +
		"enp1s0\t00000000\t01B2A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"vpnbr0\t00140A0A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"})
	if got := activeIface(); got != "enp1s0" {
		t.Errorf("ipv4: %q", got)
	}

	// no IPv4 default: IPv6 default route (lo skipped)
	withProcRoot(t, map[string]string{
		"net/route": hdr,
		"net/ipv6_route": "00000000000000000000000000000000 00 00000000000000000000000000000000 00 00000000000000000000000000000000 ffffffff 00000001 00000000 00200200 lo\n" +
			"00000000000000000000000000000000 00 00000000000000000000000000000000 00 fe800000000000000000000000000001 00000400 00000001 00000000 00450003 eth1\n"})
	if got := activeIface(); got != "eth1" {
		t.Errorf("ipv6: %q", got)
	}

	// no routes: first physical interface that is up
	withProcRoot(t, map[string]string{"net/route": hdr, "net/ipv6_route": ""})
	writeTree(t, sys, map[string]string{
		"class/net/br0/operstate":    "up\n", // virtual (no device)
		"class/net/eno1/operstate":   "down\n",
		"class/net/eno1/device/x":    "",
		"class/net/enp3s0/operstate": "up\n",
		"class/net/enp3s0/device/x":  "",
	})
	if got := activeIface(); got != "enp3s0" {
		t.Errorf("fallback: %q", got)
	}
}

func TestNetworkAutoName(t *testing.T) {
	c := newTestClock()
	for _, src := range []string{"type: network", "type: network\ninterface: auto"} {
		if n := mustNew(t, "network", src, c.env()).Name(); n != "network_auto" {
			t.Errorf("%q: %s", src, n)
		}
	}
	if n := mustNew(t, "network", "type: network\ninterface: wg0", c.env()).Name(); n != "network_wg0" {
		t.Error(n)
	}
}
