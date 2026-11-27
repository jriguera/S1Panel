package theme

import (
	"math"
	"strconv"
)

// OrDefault implements the upstream `x || def` rule (plan §3.1): the zero value of T
// (0, "", false) means "use the default".
func OrDefault[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}
	return v
}

// FormatNumber renders a number like JS `String(n)` for the ranges used by themes and
// sensors (integers without decimals, otherwise the shortest round-trip form).
// NaN and infinities render as "" (plan §3.3: no "NaN"/"null" text on the panel).
func FormatNumber(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	if v == 0 {
		return "0" // also -0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ToFixed renders like JS `n.toFixed(d)` (round half away from zero on the decimal value).
func ToFixed(v float64, d int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	p := math.Pow(10, float64(d))
	r := math.Round(v*p) / p
	if r == 0 {
		r = 0 // avoid "-0"
	}
	return strconv.FormatFloat(r, 'f', d, 64)
}
