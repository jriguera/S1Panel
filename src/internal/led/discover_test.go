package led

import (
	"testing"

	"s1panel/internal/sysfs/sysfstest"
)

func TestFind(t *testing.T) {
	root := sysfstest.Setup(t)
	sysfstest.TTY(t, root, sysfstest.USB(t, root, "1-7", "1a86", "7523", "fixed"), "ttyUSB0")
	if p, _, err := Find("auto", 0x1a86, 0x7523, "", "1-8"); err != nil || p != "/dev/ttyUSB0" {
		t.Fatalf("single: %q %v", p, err)
	}
	// a second, removable adapter: the "fixed" hint picks the internal one
	sysfstest.TTY(t, root, sysfstest.USB(t, root, "2-3", "1a86", "7523", "removable"), "ttyUSB1")
	if p, c, err := Find("auto", 0x1a86, 0x7523, "", ""); err != nil || p != "/dev/ttyUSB0" || len(c) != 2 {
		t.Fatalf("hint: %q %v %v", p, c, err)
	}
	if p, _, err := Find("auto", 0x1a86, 0x7523, "2-3", ""); err != nil || p != "/dev/ttyUSB1" {
		t.Fatalf("usb_path: %q %v", p, err)
	}
	if p, _, _ := Find("/dev/s1panel-led", 0, 0, "", ""); p != "/dev/s1panel-led" {
		t.Error("explicit path")
	}
	// two identical candidates: refuse to guess
	sysfstest.TTY(t, root, sysfstest.USB(t, root, "3-1", "1a86", "7523", "fixed"), "ttyUSB2")
	if _, _, err := Find("auto", 0x1a86, 0x7523, "", ""); err == nil {
		t.Error("ambiguous must fail")
	}
}
