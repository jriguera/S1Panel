package lcd

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// usbfs structs (linux/usbdevice_fs.h).
type bulkTransfer struct {
	Ep      uint32
	Len     uint32
	Timeout uint32
	Data    unsafe.Pointer
}

type ctrlTransfer struct {
	RequestType uint8
	Request     uint8
	Value       uint16
	Index       uint16
	Length      uint16
	Timeout     uint32
	Data        unsafe.Pointer
}

type disconnectClaim struct {
	Interface uint32
	Flags     uint32
	Driver    [256]byte
}

func ioc(dir, nr, size uintptr) uintptr { return dir<<30 | size<<16 | 'U'<<8 | nr }

const (
	iocWrite = 1
	iocRead  = 2
)

var (
	usbdevfsControl          = ioc(iocRead|iocWrite, 0, unsafe.Sizeof(ctrlTransfer{}))
	usbdevfsBulk             = ioc(iocRead|iocWrite, 2, unsafe.Sizeof(bulkTransfer{}))
	usbdevfsReleaseInterface = ioc(iocRead, 16, 4)
	usbdevfsDisconnectClaim  = ioc(iocRead, 27, unsafe.Sizeof(disconnectClaim{}))
)

// TransferTimeoutMs bounds every USB write.
const TransferTimeoutMs = 1000

// USB is the LCD reached through usbfs (plan §5.1): interface claimed from usbhid,
// reports sent on the interrupt OUT endpoint, or SET_REPORT if there is none.
type USB struct {
	fd    int
	iface uint32
	ep    uint32 // 0 = control transfers
}

// outEndpoint reads the interface's OUT interrupt endpoint from sysfs (0 if none).
func outEndpoint(ifaceDir string) uint32 {
	eps, _ := filepath.Glob(filepath.Join(ifaceDir, "ep_*"))
	for _, e := range eps {
		dir, _ := os.ReadFile(filepath.Join(e, "direction"))
		typ, _ := os.ReadFile(filepath.Join(e, "type"))
		if strings.TrimSpace(string(dir)) == "out" && strings.TrimSpace(string(typ)) == "Interrupt" {
			v, err := strconv.ParseUint(strings.TrimPrefix(filepath.Base(e), "ep_"), 16, 8)
			if err == nil {
				return uint32(v)
			}
		}
	}
	return 0
}

// OpenUSB opens the usbfs node and claims iface (detaching the kernel driver).
// ifaceDir is the sysfs interface directory, e.g. /sys/bus/usb/devices/1-8:1.1.
func OpenUSB(node, ifaceDir string, iface int) (*USB, error) {
	fd, err := unix.Open(node, unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("lcd: open %s: %w", node, err)
	}
	dc := disconnectClaim{Interface: uint32(iface), Flags: 0}
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), usbdevfsDisconnectClaim, uintptr(unsafe.Pointer(&dc))); e != 0 {
		unix.Close(fd)
		return nil, fmt.Errorf("lcd: claim interface %d on %s: %w", iface, node, e)
	}
	return &USB{fd: fd, iface: uint32(iface), ep: outEndpoint(ifaceDir)}, nil
}

// Endpoint reports the OUT endpoint in use (0 = SET_REPORT control transfers).
func (u *USB) Endpoint() uint32 { return u.ep }

// Write sends one 4105-byte report: report id 0 is stripped like hidapi-libusb does.
func (u *USB) Write(report []byte) error {
	data := report
	if len(data) > 0 && data[0] == 0 {
		data = data[1:]
	}
	if len(data) == 0 {
		return nil
	}
	var req, arg uintptr
	if u.ep != 0 {
		bt := bulkTransfer{Ep: u.ep, Len: uint32(len(data)), Timeout: TransferTimeoutMs, Data: unsafe.Pointer(&data[0])}
		req, arg = usbdevfsBulk, uintptr(unsafe.Pointer(&bt))
		_, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(u.fd), req, arg)
		if e != 0 {
			return fmt.Errorf("lcd: interrupt out: %w", e)
		}
		return nil
	}
	ct := ctrlTransfer{
		RequestType: 0x21, Request: 0x09, Value: 0x0200, Index: uint16(u.iface),
		Length: uint16(len(data)), Timeout: TransferTimeoutMs, Data: unsafe.Pointer(&data[0]),
	}
	req, arg = usbdevfsControl, uintptr(unsafe.Pointer(&ct))
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(u.fd), req, arg); e != 0 {
		return fmt.Errorf("lcd: set_report: %w", e)
	}
	return nil
}

// Close releases the interface and closes the node.
func (u *USB) Close() error {
	iface := u.iface
	unix.Syscall(unix.SYS_IOCTL, uintptr(u.fd), usbdevfsReleaseInterface, uintptr(unsafe.Pointer(&iface)))
	return unix.Close(u.fd)
}
