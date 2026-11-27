package led

import (
	"bytes"
	"testing"
)

func TestFrame(t *testing.T) {
	for _, tc := range []struct {
		theme Theme
		i, s  int
		want  []byte
	}{
		{Rainbow, 3, 3, []byte{0xFA, 0x01, 0x03, 0x03, 0x01}},
		{Breathing, 5, 1, []byte{0xFA, 0x02, 0x01, 0x05, 0x02}},
		{Colors, 0, 9, []byte{0xFA, 0x03, 0x05, 0x01, 0x03}},
		{Off, 1, 1, []byte{0xFA, 0x04, 0x05, 0x05, 0x08}},
		{Auto, 4, 2, []byte{0xFA, 0x05, 0x02, 0x04, 0x05}},
	} {
		if got := Frame(tc.theme, tc.i, tc.s); !bytes.Equal(got, tc.want) {
			t.Errorf("%v: got % x want % x", tc.theme, got, tc.want)
		}
	}
	if Frame(Ignore, 3, 3) != nil || Frame(0, 3, 3) != nil {
		t.Error("ignore/unknown must not produce a frame")
	}
}

func TestParseTheme(t *testing.T) {
	for in, want := range map[string]Theme{"rainbow": 1, "Breathing": 2, "4": 4, "ignore": 6} {
		if got, err := ParseTheme(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	if _, err := ParseTheme("7"); err == nil {
		t.Error("7 accepted")
	}
}
