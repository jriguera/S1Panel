package lcd

import (
	"bytes"
	"testing"
	"time"
)

func TestOrientation(t *testing.T) {
	if b := Orientation(false); len(b) != ReportSize || !bytes.Equal(b[:6], []byte{0x00, 0x55, 0xA1, 0xF1, 0x01, 0x00}) {
		t.Errorf("landscape % x", b[:6])
	}
	if b := Orientation(true); !bytes.Equal(b[:6], []byte{0x00, 0x55, 0xA1, 0xF1, 0x02, 0x00}) {
		t.Errorf("portrait % x", b[:6])
	}
}

func TestHeartbeat(t *testing.T) {
	b := Heartbeat(time.Date(2026, 1, 1, 13, 5, 59, 0, time.Local))
	if want := []byte{0x00, 0x55, 0xA1, 0xF2, 13, 5, 59}; !bytes.Equal(b[:7], want) {
		t.Errorf("got % x", b[:7])
	}
}

func TestRedraw(t *testing.T) {
	frame := make([]uint16, Width*Height)
	for i := range frame {
		frame[i] = uint16(i)
	}
	r, err := Redraw(frame)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != ChunkCount {
		t.Fatalf("chunks %d", len(r))
	}
	check := func(i int, want []byte) {
		t.Helper()
		if !bytes.Equal(r[i][:9], want) {
			t.Errorf("chunk %d header got % x want % x", i, r[i][:9], want)
		}
	}
	check(0, []byte{0x00, 0x55, 0xA3, 0xF0, 0x01, 0x00, 0x00, 0x00, 0x10})
	check(1, []byte{0x00, 0x55, 0xA3, 0xF1, 0x02, 0x00, 0x10, 0x00, 0x10})
	check(16, []byte{0x00, 0x55, 0xA3, 0xF1, 0x11, 0x00, 0x00, 0x00, 0x10}) // offset wraps
	check(26, []byte{0x00, 0x55, 0xA3, 0xF2, 0x1B, 0x00, 0xA0, 0x00, 0x09}) // 0xA000, len 0x0900
	// The length's low byte (header[8]) overlaps the first payload byte, as upstream:
	// it holds the high byte of the first pixel (26*2048 = 0xD000).
	if r[26][9] != 0xD0 {
		t.Errorf("first pixel byte % x", r[26][9])
	}
	// chunk 1 starts at pixel 2048 = 0x0800, big-endian
	if !bytes.Equal(r[1][9:13], []byte{0x08, 0x00, 0x08, 0x01}) {
		t.Errorf("pixels % x", r[1][9:13])
	}
	for _, v := range r[26][9+FinalChunkSize:] {
		if v != 0 {
			t.Fatal("padding not zero")
		}
	}
}

func TestUpdate(t *testing.T) {
	b, err := Update(0x0102, 0x0304, 2, 1, []uint16{0xABCD, 0x1234})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x00, 0x55, 0xA2, 0x02, 0x01, 0x04, 0x03, 0x02, 0x01, 0xAB, 0xCD, 0x12, 0x34}
	if !bytes.Equal(b[:13], want) {
		t.Errorf("got % x", b[:13])
	}
	if _, err := Update(0, 0, 256, 1, make([]uint16, 256)); err == nil {
		t.Error("w > 255 accepted")
	}
	if _, err := Update(0, 0, 50, 50, make([]uint16, 2500)); err == nil {
		t.Error("> 2048 px accepted")
	}
}
