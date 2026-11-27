package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"s1panel/internal/config"
)

// ResolveTheme maps themes.default (a name in themes.dirs or a path) to a file.
func ResolveTheme(c *config.Config, override string) (string, error) {
	name := c.Themes.Default
	if override != "" {
		name = override
	}
	if strings.ContainsRune(name, os.PathSeparator) || strings.HasSuffix(name, ".json") {
		return name, nil
	}
	for _, d := range c.Themes.Dirs {
		p := filepath.Join(d, name+".json")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("theme %q not found in %v", name, c.Themes.Dirs)
}
