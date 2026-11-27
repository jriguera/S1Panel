// Package config loads the native YAML daemon configuration (plan §3.5).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Themes struct {
	Dirs    []string `yaml:"dirs"`
	Default string   `yaml:"default"`
}

type Engine struct {
	Poll          time.Duration `yaml:"poll"`
	MinScreenTime time.Duration `yaml:"min_screen_time"`
}

type LCD struct {
	Enabled     bool          `yaml:"enabled"`
	Device      string        `yaml:"device"`
	VendorID    uint16        `yaml:"vendor_id"`
	ProductID   uint16        `yaml:"product_id"`
	Interface   int           `yaml:"interface"`
	Width       int           `yaml:"width"`
	Height      int           `yaml:"height"`
	Keepalive   time.Duration `yaml:"keepalive"` // max LCD silence before a time-sync packet
	DebugUpdate bool          `yaml:"debug_update"`
}

type LED struct {
	Enabled   bool   `yaml:"enabled"`
	Device    string `yaml:"device"`
	VendorID  uint16 `yaml:"vendor_id"`
	ProductID uint16 `yaml:"product_id"`
	USBPath   string `yaml:"usb_path"`
	// Optional. Each set field overrides the theme's led_config; the API overrides both.
	Theme     string `yaml:"theme"`
	Intensity int    `yaml:"intensity"`
	Speed     int    `yaml:"speed"`
}

type FontFiles struct {
	Regular    string `yaml:"regular"`
	Bold       string `yaml:"bold"`
	Italic     string `yaml:"italic"`
	BoldItalic string `yaml:"bold_italic"`
}

type Fonts struct {
	Dirs     []string             `yaml:"dirs"`
	Families map[string]FontFiles `yaml:"families"`
	Fallback string               `yaml:"fallback"`
}

type Icons struct {
	Dirs   []string `yaml:"dirs"`
	Cache  string   `yaml:"cache"`
	Online bool     `yaml:"online"`
}

type Reload struct {
	Watch    bool          `yaml:"watch"`
	Debounce time.Duration `yaml:"debounce"`
}

// API: listen is a Unix socket path (anything with a '/'), optionally followed by
// ":MODE" in octal (e.g. /run/s1panel/api.sock:0660), or host:port for TCP.
type API struct {
	Enabled bool   `yaml:"enabled"`
	Listen  string `yaml:"listen"`
	Token   string `yaml:"token"` // optional bearer token; empty = no auth
}

// DefaultSocketMode applies when listen is a socket path without ":MODE".
const DefaultSocketMode os.FileMode = 0o660

// Addr splits Listen into a net.Listen network ("unix" or "tcp") and address.
func (a API) Addr() (network, addr string, err error) {
	network, addr, _, err = a.Endpoint()
	return
}

// Endpoint is Addr plus the socket file mode (0 for TCP).
func (a API) Endpoint() (network, addr string, mode os.FileMode, err error) {
	l := strings.TrimSpace(a.Listen)
	if strings.Contains(l, "/") {
		path, mode := l, DefaultSocketMode
		// ":MODE" only when the suffix is 3-4 octal digits, so other colons in paths work.
		if i := strings.LastIndexByte(l, ':'); i >= 0 && !strings.Contains(l[i:], "/") {
			suf := l[i+1:]
			if m, err := strconv.ParseUint(suf, 8, 32); err == nil && len(suf) >= 3 && len(suf) <= 4 && m <= 0o777 {
				path, mode = l[:i], os.FileMode(m)
			}
		}
		if path == "" {
			return "", "", 0, fmt.Errorf("api.listen %q: empty socket path", a.Listen)
		}
		return "unix", path, mode, nil
	}
	if _, port, err := net.SplitHostPort(l); err == nil {
		if n, err := strconv.Atoi(port); err == nil && n >= 0 && n < 65536 { // 0 = any free port
			return "tcp", l, 0, nil
		}
	}
	return "", "", 0, fmt.Errorf("api.listen %q: use a socket path with optional mode (e.g. /run/s1panel/api.sock:0660, ./api.sock) or host:port", a.Listen)
}

// SensorEntry is one sensors[] item. Node keeps the full mapping so each sensor type
// decodes its own settings.
type SensorEntry struct {
	Type string
	Node yaml.Node
}

func (s *SensorEntry) UnmarshalYAML(n *yaml.Node) error {
	var head struct {
		Type string `yaml:"type"`
	}
	if err := n.Decode(&head); err != nil {
		return err
	}
	if head.Type == "" {
		return fmt.Errorf("line %d: sensor without type", n.Line)
	}
	s.Type, s.Node = head.Type, *n
	return nil
}

type Config struct {
	Themes     Themes        `yaml:"themes"`
	Engine     Engine        `yaml:"engine"`
	LCD        LCD           `yaml:"lcd"`
	LED        LED           `yaml:"led"`
	Fonts      Fonts         `yaml:"fonts"`
	Icons      Icons         `yaml:"icons"`
	ScriptsDir string        `yaml:"scripts_dir"`
	Reload     Reload        `yaml:"reload"`
	API        API           `yaml:"api"`
	Sensors    []SensorEntry `yaml:"sensors"`
	Path       string        `yaml:"-"`
}

// DefaultFamilies is the upstream register_fonts() table (plan §2.5).
func DefaultFamilies() map[string]FontFiles {
	ff := func(r, b, i, bi string) FontFiles {
		return FontFiles{r, b, i, bi}
	}
	return map[string]FontFiles{
		"Arial":           ff("LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"),
		"sans-serif":      ff("LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"),
		"Courier New":     ff("LiberationMono-Regular.ttf", "LiberationMono-Bold.ttf", "LiberationMono-Italic.ttf", "LiberationMono-BoldItalic.ttf"),
		"Times New Roman": ff("LiberationSerif-Regular.ttf", "LiberationSerif-Bold.ttf", "LiberationSerif-Italic.ttf", "LiberationSerif-BoldItalic.ttf"),
		"Verdana":         ff("DejaVuSans.ttf", "DejaVuSans-Bold.ttf", "DejaVuSans-Oblique.ttf", "DejaVuSans-BoldOblique.ttf"),
		"Georgia":         ff("DejaVuSerif.ttf", "DejaVuSerif-Bold.ttf", "DejaVuSerif-Italic.ttf", "DejaVuSerif-BoldItalic.ttf"),
		"Garamond":        ff("EBGaramond-Regular.otf", "EBGaramond-Bold.otf", "EBGaramond-Italic.otf", "EBGaramond-BoldItalic.otf"),
		"Helvetica":       ff("LiberationSans-Regular.ttf", "LiberationSans-Bold.ttf", "LiberationSans-Italic.ttf", "LiberationSans-BoldItalic.ttf"),
		"monospace":       ff("DejaVuSansMono.ttf", "DejaVuSansMono-Bold.ttf", "DejaVuSansMono-Oblique.ttf", "DejaVuSansMono-BoldOblique.ttf"),
	}
}

func defaults() Config {
	return Config{
		Themes: Themes{
			Dirs:    []string{"/etc/s1panel/themes"},
			Default: "portrait",
		},
		Engine: Engine{
			Poll:          time.Second,
			MinScreenTime: 10 * time.Second,
		},
		LCD: LCD{
			Enabled:   true,
			Device:    "auto",
			VendorID:  0x04d9,
			ProductID: 0xfd01,
			Interface: 1,
			Width:     320,
			Height:    170,
			Keepalive: 1600 * time.Millisecond,
		},
		LED: LED{
			Enabled:   true,
			Device:    "auto",
			VendorID:  0x1a86,
			ProductID: 0x7523,
		},
		Fonts: Fonts{
			Dirs:     []string{"/usr/share/fonts"},
			Fallback: "Arial",
		},
		Icons: Icons{
			Dirs:   []string{"/usr/share/s1panel/icons", "/etc/s1panel/icons"},
			Cache:  "/var/cache/s1panel/icons",
			Online: true,
		},
		ScriptsDir: "/usr/share/s1panel",
		Reload: Reload{
			Debounce: 2 * time.Second,
		},
		API: API{
			Enabled: true,
			Listen:  DefaultListen,
		},
	}
}

// DefaultListen is the API socket when there is no config.
const DefaultListen = "/run/s1panel/api.sock"

// DecodeStrict decodes a node rejecting unknown keys. yaml.Node.Decode ignores
// KnownFields, so custom unmarshalers and sensor factories must use this.
func DecodeStrict(n *yaml.Node, out any) error {
	b, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("line %d: %w", n.Line, err)
	}
	return nil
}

// Parse decodes strictly (unknown keys fail) on top of the defaults.
func Parse(b []byte) (*Config, error) {
	c := defaults()
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	fam := DefaultFamilies()
	for k, v := range c.Fonts.Families {
		fam[k] = v
	}
	c.Fonts.Families = fam
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c.Path = path
	return c, nil
}

func (c *Config) validate() error {
	var errs []error
	if c.Engine.Poll <= 0 {
		errs = append(errs, errors.New("engine.poll must be > 0"))
	}
	if c.LCD.Keepalive <= 0 {
		errs = append(errs, errors.New("lcd.keepalive must be > 0"))
	}
	if c.LED.Intensity < 0 || c.LED.Intensity > 5 || c.LED.Speed < 0 || c.LED.Speed > 5 {
		errs = append(errs, errors.New("led.intensity and led.speed must be 1..5 (or omitted)"))
	}
	if c.API.Enabled {
		if _, _, err := c.API.Addr(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
