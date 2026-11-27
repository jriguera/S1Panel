package led

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// ByteDelay is the pause between bytes (upstream DELAY = 5 ms).
const ByteDelay = 5 * time.Millisecond

// Baud is the non-standard CH340 rate used by the LED controller.
const Baud = 10000

// Port is the LED serial port, opened once and kept (like upstream _port_cache).
type Port struct {
	f *os.File
}

// Open opens path raw 8N1 at 10000 baud using termios2 BOTHER.
func Open(path string) (*Port, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("led: open %s: %w", path, err)
	}
	t, err := unix.IoctlGetTermios(fd, unix.TCGETS2)
	if err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("led: TCGETS2 %s: %w", path, err)
	}
	t.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON | unix.IXOFF
	t.Oflag &^= unix.OPOST
	t.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	t.Cflag &^= unix.CSIZE | unix.PARENB | unix.CSTOPB | unix.CRTSCTS | unix.CBAUD
	t.Cflag |= unix.CS8 | unix.CREAD | unix.CLOCAL | unix.BOTHER
	t.Ispeed, t.Ospeed = Baud, Baud
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 0, 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS2, t); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("led: TCSETS2 %s: %w", path, err)
	}
	return &Port{f: os.NewFile(uintptr(fd), path)}, nil
}

// Write sends b one byte at a time with ByteDelay between bytes.
func (p *Port) Write(b []byte) error {
	for i := range b {
		if _, err := p.f.Write(b[i : i+1]); err != nil {
			return err
		}
		time.Sleep(ByteDelay)
	}
	return nil
}

func (p *Port) Close() error { return p.f.Close() }
