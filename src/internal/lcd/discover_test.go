package lcd

import (
	"strings"
	"testing"

	"s1panel/internal/sysfs/sysfstest"
)

func TestFind(t *testing.T) {
	root := sysfstest.Setup(t)
	sysfstest.USB(t, root, "1-8", "04d9", "fd01", "")
	sysfstest.USB(t, root, "1-2", "1234", "fd01", "")
	d, err := Find("auto", 0x04d9, 0xfd01)
	if err != nil || d.Port != "1-8" || d.Node() != "/dev/bus/usb/001/007" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := Find("2-1", 0x04d9, 0xfd01); err == nil {
		t.Error("pinned port must not match")
	}
	sysfstest.USB(t, root, "1-9", "04d9", "fd01", "")
	if _, err := Find("auto", 0x04d9, 0xfd01); err == nil || !strings.Contains(err.Error(), "several") {
		t.Errorf("expected several error, got %v", err)
	}
}
