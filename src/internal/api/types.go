package api

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Timeout bounds every request (plan §4.3: handlers time out after 10 s).
const Timeout = 10 * time.Second

// Error is an API error. It is also the JSON error body:
// {"error": "...", "details": ["..."]}.
type Error struct {
	Code    int      `json:"-"`
	Message string   `json:"error"`
	Details []string `json:"details,omitempty"`
}

func (e *Error) Error() string {
	if len(e.Details) == 0 {
		return e.Message
	}
	return fmt.Sprintf("%s: %v", e.Message, e.Details)
}

// Errorf builds an *Error with an HTTP status code.
func Errorf(code int, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ErrLEDDisabled is returned by every LED endpoint when led.enabled is false.
var ErrLEDDisabled = &Error{Code: http.StatusConflict, Message: "LED control disabled"}

type ThemeRef struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Orientation string `json:"orientation"`
	Source      string `json:"source"` // "config", "flag" or "api"
}

type ScreenRef struct {
	ID   float64 `json:"id"`
	Name string  `json:"name"`
}

type Device struct {
	Enabled   bool   `json:"enabled"`
	Device    string `json:"device,omitempty"` // resolved port or path
	Connected bool   `json:"connected"`
}

type LEDStatus struct {
	Device
	Settings *LEDState `json:"settings,omitempty"`
}

type ReloadInfo struct {
	Time    time.Time `json:"time"`
	OK      bool      `json:"ok"`
	Summary string    `json:"summary,omitempty"`
	Errors  []string  `json:"errors,omitempty"`
}

type Status struct {
	Version       string      `json:"version"`
	Uptime        string      `json:"uptime"`
	UptimeSeconds int64       `json:"uptime_seconds"`
	Theme         ThemeRef    `json:"theme"`
	Screen        *ScreenRef  `json:"screen,omitempty"`
	Paused        bool        `json:"rotation_paused"`
	LCD           Device      `json:"lcd"`
	LED           LEDStatus   `json:"led"`
	LastReload    *ReloadInfo `json:"last_reload,omitempty"`
}

type ThemeInfo struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Orientation string `json:"orientation,omitempty"`
	Screens     int    `json:"screens"`
	Active      bool   `json:"active"`
	Error       string `json:"error,omitempty"`
}

type ThemeChoice struct {
	Name   string `json:"name"`
	Source string `json:"source"` // "config", "flag" or "api"
}

type LEDState struct {
	Theme     string `json:"theme"`
	Intensity int    `json:"intensity"`
	Speed     int    `json:"speed"`
	Source    string `json:"source"` // layers in use, highest first: "api", "config", "screen" joined by "+", or "none"
}

// LEDPatch is the PUT /v1/led body. Theme is a name or a number 1..5.
type LEDPatch struct {
	Theme     any  `json:"theme,omitempty"`
	Intensity *int `json:"intensity,omitempty"`
	Speed     *int `json:"speed,omitempty"`
}

type Rotation struct {
	Paused bool `json:"paused"`
}

// Backend is what the server exposes. Implementations must be safe for concurrent use
// (the daemon serialises calls through its engine goroutine) and return *Error for
// client errors; any other error is a 500.
type Backend interface {
	Status(ctx context.Context) (Status, error)
	Themes(ctx context.Context) ([]ThemeInfo, error)
	Theme(ctx context.Context) (ThemeChoice, error)
	SetTheme(ctx context.Context, name string) (ThemeChoice, error)
	ResetTheme(ctx context.Context) (ThemeChoice, error)
	Reload(ctx context.Context) (ReloadInfo, error)
	LED(ctx context.Context) (LEDState, error)
	SetLED(ctx context.Context, p LEDPatch) (LEDState, error)
	ResetLED(ctx context.Context) (LEDState, error)
	Next(ctx context.Context) (ScreenRef, error)
	SetRotation(ctx context.Context, paused bool) (Rotation, error)
	Screenshot(ctx context.Context) ([]byte, error) // PNG
}
