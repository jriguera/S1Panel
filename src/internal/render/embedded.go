package render

import (
	"embed"
	"strings"

	"s1panel/internal/config"
)

// Embedded fonts: one regular face per default family plus all Liberation Sans styles
// (Arial, the most used family). Used only when fonts.dirs has no file (D45).
// Licences: embedded/LICENSE.* (SIL OFL 1.1, Bitstream Vera).
//
//go:embed embedded/*.ttf embedded/*.otf
var embeddedFS embed.FS

const embedPrefix = "embed:"

var (
	embSans = config.FontFiles{
		Regular:    "LiberationSans-Regular.ttf",
		Bold:       "LiberationSans-Bold.ttf",
		Italic:     "LiberationSans-Italic.ttf",
		BoldItalic: "LiberationSans-BoldItalic.ttf",
	}
	embMono = config.FontFiles{
		Regular: "LiberationMono-Regular.ttf",
	}
	embSerif = config.FontFiles{
		Regular: "LiberationSerif-Regular.ttf",
	}
	embVerdana = config.FontFiles{
		Regular: "DejaVuSans.ttf",
	}
	embGeorgia = config.FontFiles{
		Regular: "DejaVuSerif.ttf",
	}
	embMonospace = config.FontFiles{
		Regular: "DejaVuSansMono.ttf",
	}
	embGaramond = config.FontFiles{
		Regular: "EBGaramond12-Regular.otf",
	}
)

// embeddedFamilies maps lower-case family names to embedded files.
var embeddedFamilies = map[string]config.FontFiles{
	"arial":           embSans,
	"sans-serif":      embSans,
	"helvetica":       embSans,
	"courier new":     embMono,
	"times new roman": embSerif,
	"verdana":         embVerdana,
	"georgia":         embGeorgia,
	"monospace":       embMonospace,
	"garamond":        embGaramond,
}

// EmbeddedFamilies lists the families with an embedded fallback.
func EmbeddedFamilies() []string {
	out := make([]string, 0, len(embeddedFamilies))
	for k := range embeddedFamilies {
		out = append(out, k)
	}
	return out
}

// IsEmbedded reports whether a resolved font path is an embedded font.
func IsEmbedded(path string) bool { return strings.HasPrefix(path, embedPrefix) }

func readEmbedded(path string) ([]byte, error) {
	return embeddedFS.ReadFile("embedded/" + strings.TrimPrefix(path, embedPrefix))
}
