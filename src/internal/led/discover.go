package led

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"s1panel/internal/sysfs"
)

// TTY is an LED serial port candidate.
type TTY struct {
	Name  string // ttyUSB0
	USB   sysfs.USBDevice
	Hints []string
}

// Path is the /dev node.
func (t TTY) Path() string {
	return "/dev/" + t.Name
}

// Find resolves led.device. Explicit paths are returned as is. lcdPort ("" if unknown)
// feeds the same-hub hint.
func Find(device string, vid, pid uint16, usbPath, lcdPort string) (string, []TTY, error) {
	if device != "" && device != "auto" {
		return device, nil, nil
	}
	root := sysfs.Root
	ttys, _ := filepath.Glob(filepath.Join(root, "class/tty/ttyUSB*"))
	var cands []TTY
	for _, t := range ttys {
		dir, err := filepath.EvalSymlinks(filepath.Join(t, "device"))
		if err != nil {
			continue
		}
		for d := dir; len(d) > len(root); d = filepath.Dir(d) {
			u, ok := sysfs.ReadUSB(d)
			if !ok {
				continue
			}
			if u.Vendor == vid && u.Prod == pid && (usbPath == "" || u.Port == usbPath) {
				c := TTY{Name: filepath.Base(t), USB: u}
				if _, err := os.Stat(filepath.Join(d, "physical_location/panel")); err == nil {
					c.Hints = append(c.Hints, "panel")
				}
				if sysfs.ReadStr(filepath.Join(d, "removable")) == "fixed" {
					c.Hints = append(c.Hints, "fixed")
				}
				if lcdPort != "" && sysfs.HubOf(u.Port) == sysfs.HubOf(lcdPort) {
					c.Hints = append(c.Hints, "lcd-hub")
				}
				cands = append(cands, c)
			}
			break
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Name < cands[j].Name })
	left := cands
	for _, h := range []string{"panel", "fixed", "lcd-hub"} {
		if len(left) <= 1 {
			break
		}
		var k []TTY
		for _, c := range left {
			for _, ch := range c.Hints {
				if ch == h {
					k = append(k, c)
					break
				}
			}
		}
		if len(k) > 0 {
			left = k
		}
	}
	switch len(left) {
	case 0:
		return "", cands, fmt.Errorf("led %04x:%04x serial port not found", vid, pid)
	case 1:
		return left[0].Path(), cands, nil
	}
	desc := make([]string, len(left))
	for i, c := range left {
		desc[i] = fmt.Sprintf("%s (usb %s, hints %v)", c.Name, c.USB.Port, c.Hints)
	}
	return "", cands, fmt.Errorf("several led candidates: %s; set led.usb_path or led.device", strings.Join(desc, ", "))
}
