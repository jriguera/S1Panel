// Package lcd implements the S1 LCD HID protocol (plan §2.3).
//
// Every report is ReportSize bytes: report ID 0x00 + 8-byte header + 4096-byte payload.
// Pixels are RGB565 big-endian.
package lcd

import (
	"encoding/binary"
	"errors"
	"time"
)

const (
	HeaderSize = 8
	DataSize   = 4096
	ReportSize = 1 + HeaderSize + DataSize // 4105

	Width  = 320
	Height = 170

	ChunkCount     = 27
	FinalChunkSize = 2304 // 320*170*2 - 26*4096

	MaxUpdatePixels = DataSize / 2 // 2048
	MaxUpdateSide   = 255          // w/h are u8

	signature   = 0x55
	cmdConfig   = 0xA1
	cmdRefresh  = 0xA2
	cmdRedraw   = 0xA3
	cfgOrient   = 0xF1
	cfgSetTime  = 0xF2
	redrawStart = 0xF0
	redrawCont  = 0xF1
	redrawEnd   = 0xF2
)

func newReport() []byte {
	b := make([]byte, ReportSize)
	b[1] = signature
	return b
}

// Orientation builds the orientation report.
func Orientation(portrait bool) []byte {
	b := newReport()
	b[2] = cmdConfig
	b[3] = cfgOrient
	if portrait {
		b[4] = 0x02
	} else {
		b[4] = 0x01
	}
	return b
}

// Heartbeat builds the heartbeat / set time report (local time).
func Heartbeat(t time.Time) []byte {
	b := newReport()
	b[2] = cmdConfig
	b[3] = cfgSetTime
	b[4] = byte(t.Hour())
	b[5] = byte(t.Minute())
	b[6] = byte(t.Second())
	return b
}

// Redraw builds the 27 reports of a full frame. frame holds Width*Height RGB565 pixels in
// physical (landscape) order. The u16 offset wraps for chunk >= 16, as upstream.
func Redraw(frame []uint16) ([][]byte, error) {
	if len(frame) != Width*Height {
		return nil, errors.New("lcd: frame must be 320x170 pixels")
	}
	out := make([][]byte, ChunkCount)
	for i := 0; i < ChunkCount; i++ {
		b := newReport()
		b[2] = cmdRedraw
		switch i {
		case 0:
			b[3] = redrawStart
		case ChunkCount - 1:
			b[3] = redrawEnd
		default:
			b[3] = redrawCont
		}
		length := DataSize
		if i == ChunkCount-1 {
			length = FinalChunkSize
		}
		b[4] = byte(i + 1)
		binary.BigEndian.PutUint16(b[6:], uint16(i*DataSize)) // wraps mod 65536
		// Upstream quirk: the length's low byte lands on payload byte 0 and is overwritten by
		// the first pixel. Both lengths (0x1000, 0x0900) have a zero low byte anyway.
		binary.BigEndian.PutUint16(b[8:], uint16(length))
		start := i * DataSize / 2
		putPixels(b[1+HeaderSize:], frame[start:start+length/2])
		out[i] = b
	}
	return out, nil
}

// Update builds a partial update report for a w*h region (device coordinates).
func Update(x, y, w, h int, pixels []uint16) ([]byte, error) {
	if w <= 0 || h <= 0 || w > MaxUpdateSide || h > MaxUpdateSide || w*h > MaxUpdatePixels {
		return nil, errors.New("lcd: invalid update region size")
	}
	if len(pixels) != w*h {
		return nil, errors.New("lcd: pixel count does not match region")
	}
	b := newReport()
	b[2] = cmdRefresh
	binary.LittleEndian.PutUint16(b[3:], uint16(x))
	binary.LittleEndian.PutUint16(b[5:], uint16(y))
	b[7] = byte(w)
	b[8] = byte(h)
	putPixels(b[1+HeaderSize:], pixels)
	return b, nil
}

func putPixels(dst []byte, px []uint16) {
	for i, p := range px {
		binary.BigEndian.PutUint16(dst[2*i:], p)
	}
}
