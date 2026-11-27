package sensors

import (
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ifaceInfo holds the named fields of the network sensor (replaces network-info.sh).
// Missing values are "-".
type ifaceInfo struct {
	State, MAC, IPv4, Prefix, Netmask, Gateway, IPv6, Speed, MTU string
}

func (i ifaceInfo) field(key string) (string, bool) {
	switch key {
	case "state":
		return i.State, true
	case "mac":
		return i.MAC, true
	case "ipv4":
		return i.IPv4, true
	case "prefix":
		return i.Prefix, true
	case "netmask":
		return i.Netmask, true
	case "cidr":
		if i.IPv4 == "-" {
			return "-", true
		}
		return i.IPv4 + "/" + i.Prefix, true
	case "gateway":
		return i.Gateway, true
	case "ipv6":
		return i.IPv6, true
	case "speed":
		return i.Speed, true
	case "mtu":
		return i.MTU, true
	}
	return "", false
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// formatLinkSpeed: 1000 -> "1Gbps", 100 -> "100Mbps", unknown -> "-" (like the script).
func formatLinkSpeed(ok bool, mbps float64) string {
	if !ok || mbps <= 0 {
		return "-"
	}
	if mbps >= 1000 {
		return strconv.Itoa(int(mbps)/1000) + "Gbps"
	}
	return strconv.Itoa(int(mbps)) + "Mbps"
}

// defaultGateway reads the IPv4 default route of iface from /proc/net/route.
func defaultGateway(iface string) string {
	s, err := readTrim(procPath("net/route"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(s, "\n")[1:] {
		f := strings.Fields(l)
		if len(f) < 3 || f[0] != iface || f[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		ip := make(net.IP, 4)
		binary.LittleEndian.PutUint32(ip, binary.BigEndian.Uint32(b))
		return ip.String()
	}
	return ""
}

// activeIface picks the interface for `interface: auto`:
//  1. IPv4 default route with the lowest metric (/proc/net/route, RTF_UP set);
//  2. else the IPv6 default route (/proc/net/ipv6_route, not lo);
//  3. else the first physical (has /sys/class/net/<if>/device), up interface.
//
// "" if nothing qualifies.
func activeIface() string {
	if s, err := readTrim(procPath("net/route")); err == nil {
		best, bestMetric := "", -1
		for _, l := range strings.Split(s, "\n")[1:] {
			f := strings.Fields(l)
			// Iface Destination Gateway Flags RefCnt Use Metric Mask ...
			if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
				continue
			}
			flags, err := strconv.ParseUint(f[3], 16, 32)
			if err != nil || flags&0x1 == 0 { // RTF_UP
				continue
			}
			m, _ := strconv.Atoi(f[6])
			if bestMetric < 0 || m < bestMetric {
				best, bestMetric = f[0], m
			}
		}
		if best != "" {
			return best
		}
	}
	if s, err := readTrim(procPath("net/ipv6_route")); err == nil {
		best, bestMetric := "", int64(-1)
		for _, l := range strings.Split(s, "\n") {
			// dst dstlen src srclen nexthop metric refcnt use flags iface
			f := strings.Fields(l)
			if len(f) < 10 || f[1] != "00" || strings.Trim(f[0], "0") != "" || f[9] == "lo" {
				continue
			}
			m, _ := strconv.ParseInt(f[5], 16, 64)
			if bestMetric < 0 || m < bestMetric {
				best, bestMetric = f[9], m
			}
		}
		if best != "" {
			return best
		}
	}
	ents, err := os.ReadDir(sysPath("class/net"))
	if err != nil {
		return ""
	}
	for _, e := range ents {
		base := sysPath("class/net", e.Name())
		if _, err := os.Stat(filepath.Join(base, "device")); err != nil {
			continue // virtual: lo, bridges, tunnels, ...
		}
		if st, _ := readTrim(filepath.Join(base, "operstate")); st == "up" {
			return e.Name()
		}
	}
	return ""
}

// ifaceAddrs is injectable for tests.
var ifaceAddrs = func(iface string) ([]net.Addr, error) {
	ifc, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, err
	}
	return ifc.Addrs()
}

func readIfaceInfo(iface string, speedOK bool, speed float64) ifaceInfo {
	base := sysPath("class/net", iface)
	state, _ := readTrim(filepath.Join(base, "operstate"))
	mac, _ := readTrim(filepath.Join(base, "address"))
	mtu, _ := readTrim(filepath.Join(base, "mtu"))
	info := ifaceInfo{
		State:   dash(state),
		MAC:     dash(mac),
		MTU:     dash(mtu),
		Speed:   formatLinkSpeed(speedOK, speed),
		Gateway: dash(defaultGateway(iface)),
		IPv4:    "-",
		Prefix:  "-",
		Netmask: "-",
		IPv6:    "-",
	}
	if state == "" {
		info.State = "unknown"
	}
	addrs, _ := ifaceAddrs(iface)
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ip4 := ipn.IP.To4(); ip4 != nil {
			if info.IPv4 == "-" {
				ones, _ := ipn.Mask.Size()
				info.IPv4 = ip4.String()
				info.Prefix = strconv.Itoa(ones)
				info.Netmask = net.IP(ipn.Mask).String()
			}
		} else if info.IPv6 == "-" && ipn.IP.IsGlobalUnicast() {
			info.IPv6 = ipn.IP.String()
		}
	}
	return info
}
