// Package sysfs reads USB device information from Linux sysfs. Shared by the lcd and led
// device discovery.
package sysfs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Root is the sysfs root; tests point it at a fake tree (see sysfstest).
var Root = "/sys"

// USBDevice is one USB device directory in /sys/bus/usb/devices.
type USBDevice struct {
	Port   string // e.g. "1-8"
	Dir    string // resolved sysfs path
	Bus    int
	Dev    int
	Vendor uint16
	Prod   uint16
}

// Node is the usbfs device node.
func (d USBDevice) Node() string {
	return fmt.Sprintf("/dev/bus/usb/%03d/%03d", d.Bus, d.Dev)
}

// ReadStr returns the trimmed content of a sysfs attribute, "" on error.
func ReadStr(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readHex(p string) (uint16, bool) {
	v, err := strconv.ParseUint(ReadStr(p), 16, 16)
	return uint16(v), err == nil
}

// ReadUSB reads a USB device directory; false if dir is not a USB device.
func ReadUSB(dir string) (USBDevice, bool) {
	v, ok1 := readHex(filepath.Join(dir, "idVendor"))
	p, ok2 := readHex(filepath.Join(dir, "idProduct"))
	if !ok1 || !ok2 {
		return USBDevice{}, false
	}
	bus, _ := strconv.Atoi(ReadStr(filepath.Join(dir, "busnum")))
	dev, _ := strconv.Atoi(ReadStr(filepath.Join(dir, "devnum")))
	return USBDevice{Port: filepath.Base(dir), Dir: dir, Bus: bus, Dev: dev, Vendor: v, Prod: p}, true
}

// FindUSB lists USB devices matching vid:pid, optionally pinned to a port path.
func FindUSB(vid, pid uint16, port string) ([]USBDevice, error) {
	root := filepath.Join(Root, "bus/usb/devices")
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []USBDevice
	for _, e := range ents {
		name := e.Name()
		if strings.Contains(name, ":") || strings.HasPrefix(name, "usb") {
			continue // interfaces and root hubs
		}
		dir, err := filepath.EvalSymlinks(filepath.Join(root, name))
		if err != nil {
			continue
		}
		d, ok := ReadUSB(dir)
		if !ok || d.Vendor != vid || d.Prod != pid || (port != "" && d.Port != port) {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out, nil
}

// HubOf is the parent hub port path: "1-4.2" -> "1-4", "1-8" -> "1".
func HubOf(port string) string {
	if i := strings.LastIndexByte(port, '.'); i >= 0 {
		return port[:i]
	}
	if i := strings.IndexByte(port, '-'); i >= 0 {
		return port[:i]
	}
	return port
}
