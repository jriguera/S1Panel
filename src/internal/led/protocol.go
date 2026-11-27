// Package led implements the S1 LED strip serial protocol (plan §2.4).
package led

import (
	"fmt"
	"strconv"
	"strings"
)

// Theme is the LED strip theme number.
type Theme int

const (
	Rainbow   Theme = 1
	Breathing Theme = 2
	Colors    Theme = 3
	Off       Theme = 4
	Auto      Theme = 5
	Ignore    Theme = 6
)

var themeNames = map[string]Theme{
	"rainbow": Rainbow, "breathing": Breathing, "colors": Colors,
	"off": Off, "auto": Auto, "ignore": Ignore,
}

// ParseTheme accepts a name or a number 1..6.
func ParseTheme(s string) (Theme, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if t, ok := themeNames[s]; ok {
		return t, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 6 {
		return 0, fmt.Errorf("led: unknown theme %q", s)
	}
	return Theme(n), nil
}

func (t Theme) String() string {
	for k, v := range themeNames {
		if v == t {
			return k
		}
	}
	return strconv.Itoa(int(t))
}

func fix(n int) byte {
	v := 6 - n
	if v < 1 {
		v = 1
	}
	if v > 5 {
		v = 5
	}
	return byte(v)
}

// Frame builds the 5-byte frame. It returns nil for Ignore and unknown themes (no write).
func Frame(theme Theme, intensity, speed int) []byte {
	var b []byte
	switch theme {
	case Rainbow, Breathing, Colors, Auto:
		b = []byte{0xFA, byte(theme), fix(intensity), fix(speed), 0}
	case Off:
		b = []byte{0xFA, byte(Off), 0x05, 0x05, 0}
	default:
		return nil
	}
	b[4] = b[0] + b[1] + b[2] + b[3]
	return b
}
