package icons

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// BaseURL is overridable for tests.
var BaseURL = "https://api.iconify.design"

// ErrPending means the icon is being downloaded; try again on a later frame.
var ErrPending = errors.New("icon download pending")

// Resolver looks icons up in order: Dirs, Cache, online (written to Cache).
// Online downloads run in the background so a frame never waits on the network.
type Resolver struct {
	Dirs   []string
	Cache  string
	Online bool
	Log    *slog.Logger
	Client *http.Client

	mu      sync.Mutex
	mem     map[string][]byte
	pending map[string]bool
	failed  map[string]time.Time
}

// RetryAfter is how long a failed download is not retried.
const RetryAfter = 5 * time.Minute

func (r *Resolver) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// ValidSlug accepts "<set>/<name>" with [a-z0-9-] parts.
func ValidSlug(slug string) bool {
	set, name, ok := strings.Cut(slug, "/")
	return ok && validPart(set) && validPart(name)
}

func validPart(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Local returns the icon from Dirs or Cache without touching the network.
func (r *Resolver) Local(slug string) ([]byte, bool) {
	_, b, ok := r.local(slug)
	return b, ok
}

func (r *Resolver) local(slug string) (string, []byte, bool) {
	dirs := append(append([]string{}, r.Dirs...), r.Cache)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		p := filepath.Join(d, slug+".svg")
		if b, err := os.ReadFile(p); err == nil {
			return p, b, true
		}
	}
	return "", nil, false
}

// Get returns the SVG for slug, ErrPending while a download runs, or an error.
func (r *Resolver) Get(slug string) ([]byte, error) {
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("invalid icon name %q", slug)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.mem == nil {
		r.mem, r.pending, r.failed = map[string][]byte{}, map[string]bool{}, map[string]time.Time{}
	}
	if b, ok := r.mem[slug]; ok {
		return b, nil
	}
	if p, b, ok := r.local(slug); ok {
		r.log().Debug("icons: loaded from disk", "icon", slug, "path", p, "bytes", len(b))
		r.mem[slug] = b
		return b, nil
	}
	if !r.Online {
		return nil, fmt.Errorf("icon %q not found locally and icons.online is off", slug)
	}
	if t, ok := r.failed[slug]; ok && time.Since(t) < RetryAfter {
		return nil, fmt.Errorf("icon %q download failed recently", slug)
	}
	if !r.pending[slug] {
		r.pending[slug] = true
		r.log().Info("icons: not found locally, downloading", "icon", slug, "url", BaseURL+"/"+slug+".svg", "queued", len(r.pending))
		go r.download(slug)
	}
	return nil, ErrPending
}

func (r *Resolver) download(slug string) {
	start := time.Now()
	b, err := Fetch(context.Background(), r.Client, slug)
	took := time.Since(start).Round(time.Millisecond)
	if err == nil && r.Cache != "" {
		if werr := Save(r.Cache, slug, b); werr != nil {
			r.log().Warn("icons: cannot write cache", "icon", slug, "cache", r.Cache, "err", werr)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pending, slug)
	if err != nil {
		r.log().Error("icons: download failed", "icon", slug, "took", took, "retry_in", RetryAfter, "err", err)
		r.failed[slug] = time.Now()
		return
	}
	r.log().Info("icons: downloaded", "icon", slug, "bytes", len(b), "took", took, "cached_in", r.Cache, "still_pending", len(r.pending))
	r.mem[slug] = b
}

// Fetch downloads one icon from BaseURL.
func Fetch(ctx context.Context, c *http.Client, slug string) ([]byte, error) {
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("invalid icon name %q", slug)
	}
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL+"/"+slug+".svg", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %d for %s", resp.StatusCode, slug)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if !strings.Contains(string(b), "<svg") {
		return nil, fmt.Errorf("%s: not an SVG", slug)
	}
	return b, nil
}

// Save writes an icon atomically as dir/<set>/<name>.svg.
func Save(dir, slug string, b []byte) error {
	p := filepath.Join(dir, slug+".svg")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
