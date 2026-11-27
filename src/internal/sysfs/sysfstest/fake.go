// Package sysfstest builds fake sysfs trees for discovery tests.
package sysfstest

import (
	"os"
	"path/filepath"
	"testing"

	"s1panel/internal/sysfs"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
}

// Setup points sysfs.Root at a fresh temp dir (restored on cleanup) and returns it.
func Setup(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := sysfs.Root
	sysfs.Root = root
	t.Cleanup(func() { sysfs.Root = old })
	return root
}

// USB creates a USB device dir and its bus/usb/devices link; returns the dir.
func USB(t *testing.T, root, port, vid, pid, removable string) string {
	t.Helper()
	dir := filepath.Join(root, "devices/pci0/usb1", port)
	write(t, filepath.Join(dir, "idVendor"), vid)
	write(t, filepath.Join(dir, "idProduct"), pid)
	write(t, filepath.Join(dir, "busnum"), "1")
	write(t, filepath.Join(dir, "devnum"), "7")
	if removable != "" {
		write(t, filepath.Join(dir, "removable"), removable)
	}
	link(t, dir, filepath.Join(root, "bus/usb/devices", port))
	return dir
}

// TTY creates a ttyUSB node under the device's first interface.
func TTY(t *testing.T, root, usbDir, name string) {
	t.Helper()
	iface := filepath.Join(usbDir, filepath.Base(usbDir)+":1.0")
	ttyDir := filepath.Join(iface, name)
	if err := os.MkdirAll(ttyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, iface, filepath.Join(ttyDir, "device"))
	link(t, ttyDir, filepath.Join(root, "class/tty", name))
}
