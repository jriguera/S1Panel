package widgets

import (
	"encoding/json"
	"sort"
	"strings"

	"s1panel/internal/theme"
)

// ThemeIcons lists every icon slug ("<set>/<name>") a theme can draw (plan §6):
// static iconify values, service_row status icons and the weather_icon tables.
func ThemeIcons(th *theme.Theme) []string {
	seen := map[string]bool{}
	for si := range th.Screens {
		for wi := range th.Screens[si].Widgets {
			w := &th.Screens[si].Widgets[wi]
			switch w.Name {
			case "iconify":
				if w.Sensor {
					continue // dynamic name: unknown until runtime
				}
				var f struct {
					IconSet string `json:"iconSet"`
				}
				_ = json.Unmarshal(w.Raw, &f)
				if v := strings.TrimSpace(w.ValueString()); v != "" {
					seen[orStr(f.IconSet, "mdi")+"/"+v] = true
				}
			case "service_row":
				var f struct {
					IconSet string `json:"iconSet"`
					Icon    string `json:"icon"`
				}
				_ = json.Unmarshal(w.Raw, &f)
				set := orStr(f.IconSet, "mdi")
				if f.Icon != "" {
					seen[set+"/"+f.Icon] = true
					continue
				}
				for _, n := range serviceIcons {
					seen[set+"/"+n] = true
				}
			case "weather_icon":
				for _, s := range WeatherIconNames() {
					seen[s] = true
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
