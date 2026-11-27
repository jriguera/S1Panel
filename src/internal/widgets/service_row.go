package widgets

import (
	"encoding/json"
	"image/color"

	"s1panel/internal/render"
	"s1panel/internal/theme"
)

func init() { Register("service_row", newServiceRow) }

// Port of the fork's widgets/service_row.js. Value = systemd sensor {0} (JSON array).

var serviceColors = map[string]string{
	"running": "#00ff00", "failed": "#ff0000", "stopped": "#808080",
	"transitioning": "#ffff00", "unknown": "#ffffff",
}

var serviceIcons = map[string]string{
	"running": "check-circle", "failed": "close-circle", "stopped": "stop-circle",
	"transitioning": "loading", "unknown": "help-circle",
}

// ServiceRowIcons lists the default status icons (mdi set) for `icons fetch`.
func ServiceRowIcons() []string {
	out := make([]string, 0, len(serviceIcons))
	for _, v := range serviceIcons {
		out = append(out, "mdi/"+v)
	}
	return out
}

type serviceRow struct {
	env Env
	lv  lastValue
	ic  *iconCache
	f   serviceRowFields
}

type serviceRowFields struct {
	ServiceIndex        int       `json:"service_index"`
	Columns             int       `json:"columns"`
	ColWidths           []float64 `json:"col_widths"`
	ColGap              float64   `json:"col_gap"`
	IconSize            float64   `json:"icon_size"`
	Font                string    `json:"font"`
	IconSet             string    `json:"iconSet"`
	Icon                string    `json:"icon"`
	NameAlign           string    `json:"name_align"`
	ElapsedAlign        string    `json:"elapsed_align"`
	ColorRunning        string    `json:"color_running"`
	ColorFailed         string    `json:"color_failed"`
	ColorStopped        string    `json:"color_stopped"`
	ColorUnknown        string    `json:"color_unknown"`
	ColorTransitioning  string    `json:"color_transitioning"`
	ColorRecent         string    `json:"color_recent"`
	RecentlyThresholdMs float64   `json:"recently_threshold"`
	Background          string    `json:"background"`
	ExtraFields         []string  `json:"extra_fields"`
}

func newServiceRow(raw json.RawMessage, env Env) (Widget, error) {
	var f serviceRowFields
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return &serviceRow{env: env, ic: newIconCache(env), f: f}, nil
}

func (w *serviceRow) statusColor(status string, tsMs float64) string {
	f := w.f
	recent := false
	if tsMs > 0 {
		th := f.RecentlyThresholdMs
		if th == 0 {
			th = 5 * 60 * 1000
		}
		recent = float64(w.env.now().UnixMilli())-tsMs < th
	}
	switch status {
	case "active", "running":
		if recent {
			return orStr(f.ColorRecent, serviceColors["transitioning"])
		}
		return orStr(f.ColorRunning, serviceColors["running"])
	case "failed", "error":
		return orStr(f.ColorFailed, serviceColors["failed"])
	case "inactive", "stopped":
		if recent {
			return orStr(f.ColorRecent, serviceColors["transitioning"])
		}
		return orStr(f.ColorStopped, serviceColors["stopped"])
	case "activating", "deactivating", "reloading", "transitioning":
		return orStr(f.ColorTransitioning, serviceColors["transitioning"])
	}
	return orStr(f.ColorUnknown, serviceColors["unknown"])
}

func (w *serviceRow) statusIcon(status string) string {
	if w.f.Icon != "" {
		return w.f.Icon
	}
	switch status {
	case "activating", "deactivating", "reloading", "transitioning":
		return serviceIcons["transitioning"]
	case "active", "running":
		return serviceIcons["running"]
	case "inactive", "stopped":
		return serviceIcons["stopped"]
	case "failed", "error":
		return serviceIcons["failed"]
	}
	return serviceIcons["unknown"]
}

// drawTruncated is draw_text: aligned, or left-aligned and cut with "..." when too wide.
func drawTruncated(c *render.Canvas, s string, x, y, width float64, col color.NRGBA, align string, spec render.FontSpec) {
	face, err := c.SetFont(spec)
	if err != nil {
		return
	}
	tw := c.MeasureText(s)
	off := 0.0
	switch align {
	case "center":
		off = width/2 - tw/2
	case "right":
		off = width - tw
	}
	if tw > width {
		r := []rune(s)
		for len(r) > 0 && c.MeasureText(string(r)+"...") > width {
			r = r[:len(r)-1]
		}
		s, off = string(r)+"...", 0
	}
	c.FillTextTop(s, x+off, y, col, face)
}

func fieldString(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return theme.FormatNumber(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	}
	return ""
}

func (w *serviceRow) Draw(c *render.Canvas, in Input) bool {
	var services []map[string]any
	if json.Unmarshal([]byte(in.Value), &services) != nil {
		return false
	}
	f := w.f
	if f.ServiceIndex < 0 || f.ServiceIndex >= len(services) {
		return false
	}
	svc := services[f.ServiceIndex]
	r := in.Common.Rect
	begin(c, r)
	defer end(c, in.Common)

	columns := f.Columns
	if columns == 0 {
		columns = 3
		if len(f.ColWidths) > 0 {
			columns = len(f.ColWidths)
		}
	}
	gap := f.ColGap
	if gap == 0 {
		gap = 2
	}
	iconSize := f.IconSize
	if iconSize == 0 {
		iconSize = r.Height - 2
		if iconSize > 16 {
			iconSize = 16
		}
	}
	fontStr := orStr(f.Font, "12px Arial")
	spec, err := render.ParseFont(fontStr)
	if err != nil {
		spec, _ = render.ParseFont("12px Arial")
	}
	var widths []float64
	if len(f.ColWidths) >= columns {
		widths = f.ColWidths[:columns]
	} else {
		rest := r.Width - iconSize - gap*float64(columns-1)
		widths = []float64{iconSize}
		for i := 1; i < columns; i++ {
			widths = append(widths, rest/float64(columns-1))
		}
	}
	status := fieldString(svc, "status")
	ts, _ := svc["timestamp"].(float64)
	col := render.MustColor(w.statusColor(status, ts), render.White)

	if f.Background != "" {
		c.FillRect(r.X, r.Y, r.Width, r.Height, render.MustColor(f.Background, color.NRGBA{A: 255}))
	}
	x := r.X
	yIcon := r.Y + (r.Height-iconSize)/2
	yText := r.Y + (r.Height-spec.Size)/2 // parseInt(font) = px size
	if columns > 0 {
		set := orStr(f.IconSet, "mdi")
		drawIcon(c, w.ic.get(set+"/"+w.statusIcon(status), int(iconSize), int(iconSize), col), x, yIcon)
	}
	x += widths[0] + gap
	if columns > 1 {
		name := fieldString(svc, "display_name")
		if name == "" {
			name = fieldString(svc, "service")
		}
		drawTruncated(c, name, x, yText, widths[1], col, orStr(f.NameAlign, "left"), spec)
		x += widths[1] + gap
	}
	if columns > 2 {
		drawTruncated(c, orStr(fieldString(svc, "elapsed"), "-"), x, yText, widths[2], col, orStr(f.ElapsedAlign, "right"), spec)
		x += widths[2] + gap
	}
	if columns > 3 {
		extra := f.ExtraFields
		if extra == nil {
			extra = []string{"label"}
		}
		for i := 3; i < columns && i-3 < len(extra); i++ {
			drawTruncated(c, fieldString(svc, extra[i-3]), x, yText, widths[i], col, "left", spec)
			x += widths[i] + gap
		}
	}
	return w.lv.changed(in.Value)
}
