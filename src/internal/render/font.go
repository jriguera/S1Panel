package render

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"

	"s1panel/internal/config"
)

// FontSpec is a parsed CSS font shorthand ("bold 12px Arial").
type FontSpec struct {
	Size   float64 // px
	Bold   bool
	Italic bool
	Family string
}

// ParseFont parses the CSS `font` shorthand subset used by canvas themes:
// [style] [variant] [weight] size[/line-height] family[, fallback...].
// Only the first family is used. Invalid fonts return an error (canvas keeps the
// previous font; widgets fall back to their default).
func ParseFont(s string) (FontSpec, error) {
	f := FontSpec{}
	fields := strings.Fields(s)
	i := 0
	for ; i < len(fields); i++ {
		w := strings.ToLower(fields[i])
		switch w {
		case "normal", "small-caps":
			continue
		case "italic", "oblique":
			f.Italic = true
			continue
		case "bold", "bolder":
			f.Bold = true
			continue
		case "lighter":
			continue
		}
		if n, err := strconv.Atoi(w); err == nil && n >= 100 && n <= 900 {
			f.Bold = n >= 600
			continue
		}
		break
	}
	if i >= len(fields) {
		return f, fmt.Errorf("font %q: missing size", s)
	}
	sz := strings.ToLower(fields[i])
	if j := strings.IndexByte(sz, '/'); j >= 0 {
		sz = sz[:j]
	}
	var mult float64 = 1
	switch {
	case strings.HasSuffix(sz, "px"):
		sz = strings.TrimSuffix(sz, "px")
	case strings.HasSuffix(sz, "pt"):
		sz, mult = strings.TrimSuffix(sz, "pt"), 4.0/3.0
	default:
		return f, fmt.Errorf("font %q: unsupported size unit", s)
	}
	v, err := strconv.ParseFloat(sz, 64)
	if err != nil || v <= 0 {
		return f, fmt.Errorf("font %q: bad size", s)
	}
	f.Size = v * mult
	fam := strings.Join(fields[i+1:], " ")
	if k := strings.IndexByte(fam, ','); k >= 0 {
		fam = fam[:k]
	}
	f.Family = strings.Trim(strings.TrimSpace(fam), `"'`)
	if f.Family == "" {
		return f, fmt.Errorf("font %q: missing family", s)
	}
	return f, nil
}

// Fonts resolves CSS families to font files and caches faces per (file, size).
type Fonts struct {
	dirs     []string
	families map[string]config.FontFiles // lower-case family -> files
	fallback string

	mu      sync.Mutex
	index   map[string]string // base file name -> path (lazy scan of dirs)
	parsed  map[string]*opentype.Font
	faces   map[faceKey]font.Face
	missing map[string]bool
}

type faceKey struct {
	path string
	size float64
}

func NewFonts(c config.Fonts) *Fonts {
	fam := make(map[string]config.FontFiles, len(c.Families))
	for k, v := range c.Families {
		fam[strings.ToLower(k)] = v
	}
	return &Fonts{
		dirs: c.Dirs, families: fam, fallback: strings.ToLower(c.Fallback),
		parsed: map[string]*opentype.Font{}, faces: map[faceKey]font.Face{}, missing: map[string]bool{},
	}
}

func (f *Fonts) scan() {
	if f.index != nil {
		return
	}
	f.index = map[string]string{}
	for _, d := range f.dirs {
		_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".ttf" || ext == ".otf" {
				if _, dup := f.index[e.Name()]; !dup {
					f.index[e.Name()] = p
				}
			}
			return nil
		})
	}
}

// styleOrder is the bold-italic -> bold/italic -> regular degradation.
func styleOrder(s FontSpec, ff config.FontFiles) []string {
	switch {
	case s.Bold && s.Italic:
		return []string{ff.BoldItalic, ff.Bold, ff.Italic, ff.Regular}
	case s.Bold:
		return []string{ff.Bold, ff.Regular}
	case s.Italic:
		return []string{ff.Italic, ff.Regular}
	}
	return []string{ff.Regular}
}

// fileFor picks the file for a spec: configured family in fonts.dirs, then the
// fallback family in fonts.dirs, then the embedded family, then the embedded fallback.
func (f *Fonts) fileFor(s FontSpec) (string, error) {
	f.scan()
	try := func(fam string) string {
		ff, ok := f.families[fam]
		if !ok {
			return ""
		}
		for _, name := range styleOrder(s, ff) {
			if name == "" {
				continue
			}
			if filepath.IsAbs(name) {
				if _, err := os.Stat(name); err == nil {
					return name
				}
				continue
			}
			if p, ok := f.index[name]; ok {
				return p
			}
		}
		return ""
	}
	if p := try(strings.ToLower(s.Family)); p != "" {
		return p, nil
	}
	if p := try(f.fallback); p != "" {
		return p, nil
	}
	emb := func(fam string) string {
		if ff, ok := embeddedFamilies[fam]; ok {
			for _, name := range styleOrder(s, ff) {
				if name != "" {
					return embedPrefix + name
				}
			}
		}
		return ""
	}
	if p := emb(strings.ToLower(s.Family)); p != "" {
		return p, nil
	}
	if p := emb(f.fallback); p != "" {
		return p, nil
	}
	if p := emb("arial"); p != "" {
		return p, nil
	}
	return "", fmt.Errorf("no font file for %q (fallback %q) in %v", s.Family, f.fallback, f.dirs)
}

// Face returns a cached face for the spec.
func (f *Fonts) Face(s FontSpec) (font.Face, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path, err := f.fileFor(s)
	if err != nil {
		return nil, err
	}
	k := faceKey{path, s.Size}
	if face, ok := f.faces[k]; ok {
		return face, nil
	}
	otf, ok := f.parsed[path]
	if !ok {
		var b []byte
		var err error
		if IsEmbedded(path) {
			b, err = readEmbedded(path)
		} else {
			b, err = os.ReadFile(path)
		}
		if err != nil {
			return nil, err
		}
		if otf, err = opentype.Parse(b); err != nil {
			// .ttc collections are not supported by Parse; report clearly
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		f.parsed[path] = otf
	}
	face, err := opentype.NewFace(otf, &opentype.FaceOptions{Size: s.Size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	f.faces[k] = face
	return face, nil
}

// Resolve returns the font file a family resolves to ("embed:..." for embedded).
func (f *Fonts) Resolve(family string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fileFor(FontSpec{Family: family, Size: 10})
}

// Check reports which configured families resolve (for `s1panel check`).
func (f *Fonts) Check(families ...string) map[string]error {
	out := map[string]error{}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, fam := range families {
		_, err := f.fileFor(FontSpec{Family: fam, Size: 10})
		out[fam] = err
	}
	return out
}
