package lcd

import (
	"fmt"

	"s1panel/internal/sysfs"
)

// Find resolves lcd.device ("auto" or a USB port path like "1-8").
func Find(device string, vid, pid uint16) (sysfs.USBDevice, error) {
	port := ""
	if device != "" && device != "auto" {
		port = device
	}
	ds, err := sysfs.FindUSB(vid, pid, port)
	if err != nil {
		return sysfs.USBDevice{}, err
	}
	switch len(ds) {
	case 0:
		return sysfs.USBDevice{}, fmt.Errorf("lcd %04x:%04x not found (device %q)", vid, pid, device)
	case 1:
		return ds[0], nil
	}
	ports := make([]string, len(ds))
	for i, d := range ds {
		ports[i] = d.Port
	}
	return sysfs.USBDevice{}, fmt.Errorf("several lcd devices %v: set lcd.device to one of them", ports)
}
