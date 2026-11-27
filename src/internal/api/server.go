package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"s1panel/internal/config"
)

const maxBody = 64 << 10

// Handler returns the HTTP handler for b. A non-empty token requires
// "Authorization: Bearer <token>" on every request.
func Handler(b Backend, token string) http.Handler {
	return withToken(token, routes(b))
}

// routes is the /v1 route table.
func routes(b Backend) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /v1/status", get(b.Status))
	mux.Handle("GET /v1/themes", get(b.Themes))
	mux.Handle("GET /v1/theme", get(b.Theme))
	mux.Handle("PUT /v1/theme", body(func(ctx context.Context, in themeRequest) (ThemeChoice, error) {
		return b.SetTheme(ctx, in.Name)
	}))
	mux.Handle("DELETE /v1/theme", get(b.ResetTheme))
	mux.Handle("POST /v1/reload", get(b.Reload))
	mux.Handle("GET /v1/led", get(b.LED))
	mux.Handle("PUT /v1/led", body(b.SetLED))
	mux.Handle("DELETE /v1/led", get(b.ResetLED))
	mux.Handle("POST /v1/screens/next", get(b.Next))
	mux.Handle("PUT /v1/screens/rotation", body(func(ctx context.Context, in Rotation) (Rotation, error) {
		return b.SetRotation(ctx, in.Paused)
	}))
	mux.Handle("GET /v1/screen.png", withTimeout(func(w http.ResponseWriter, r *http.Request) {
		png, err := b.Screenshot(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", strconv.Itoa(len(png)))
		_, _ = w.Write(png)
	}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, Errorf(http.StatusNotFound, "no route for %s %s", r.Method, r.URL.Path))
	})
	return mux
}

type themeRequest struct {
	Name string `json:"name"`
}

func (t themeRequest) Validate() error {
	if t.Name == "" {
		return Errorf(http.StatusBadRequest, "name is required")
	}
	return nil
}

// validator is implemented by request bodies that check their own fields.
type validator interface {
	Validate() error
}

// withTimeout bounds every request by Timeout.
func withTimeout(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), Timeout)
		defer cancel()
		next(w, r.WithContext(ctx))
	}
}

// reply writes v as JSON, or err as an API error.
func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// get serves a backend call without a request body.
func get[Out any](f func(context.Context) (Out, error)) http.HandlerFunc {
	return withTimeout(func(w http.ResponseWriter, r *http.Request) {
		v, err := f(r.Context())
		reply(w, v, err)
	})
}

// body decodes (and validates) a JSON body of type In, then calls f.
func body[In, Out any](f func(context.Context, In) (Out, error)) http.HandlerFunc {
	return withTimeout(func(w http.ResponseWriter, r *http.Request) {
		var in In
		if err := decode(r, &in); err != nil {
			writeError(w, err)
			return
		}
		if v, ok := any(in).(validator); ok {
			if err := v.Validate(); err != nil {
				writeError(w, err)
				return
			}
		}
		v, err := f(r.Context(), in)
		reply(w, v, err)
	})
}

// withToken requires "Authorization: Bearer <token>" when token is set.
func withToken(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeError(w, Errorf(http.StatusUnauthorized, "missing or invalid token"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return Errorf(http.StatusBadRequest, "invalid JSON body: %v", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var ae *Error
	switch {
	case errors.As(err, &ae):
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		ae = &Error{Code: http.StatusServiceUnavailable, Message: "daemon busy: " + err.Error()}
	default:
		ae = &Error{Code: http.StatusInternalServerError, Message: err.Error()}
	}
	if ae.Code == 0 {
		ae = &Error{Code: http.StatusInternalServerError, Message: ae.Message, Details: ae.Details}
	}
	writeJSON(w, ae.Code, ae)
}

// Server serves the API on a Unix socket or a TCP address (api.listen).
type Server struct {
	http *http.Server
	ln   net.Listener
	sock string // socket path to remove on shutdown, "" for TCP
}

// Listen starts the API described by cfg. It returns (nil, nil) when the API is disabled.
func Listen(cfg config.API, b Backend, log *slog.Logger) (*Server, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if log == nil {
		log = slog.Default()
	}
	network, addr, mode, err := cfg.Endpoint()
	if err != nil {
		return nil, err
	}
	s := &Server{http: &http.Server{Handler: Handler(b, cfg.Token), ReadHeaderTimeout: 5 * time.Second}}
	if network == "unix" {
		if s.ln, err = listenUnix(addr, mode); err != nil {
			return nil, err
		}
		s.sock = addr
		log.Info("api listening", "socket", addr, "mode", fmt.Sprintf("%04o", mode))
	} else {
		if s.ln, err = net.Listen("tcp", addr); err != nil {
			return nil, fmt.Errorf("api listen %s: %w", addr, err)
		}
		if cfg.Token == "" {
			log.Warn("api TCP listener has no token; anyone who can reach it can control the panel", "addr", addr)
		} else {
			log.Info("api listening", "addr", addr)
		}
	}
	go func() {
		if err := s.http.Serve(s.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("api server stopped", "err", err)
		}
	}()
	return s, nil
}

// Socket is the Unix socket path the server owns ("" for TCP).
func (s *Server) Socket() string {
	if s == nil {
		return ""
	}
	return s.sock
}

// listenUnix binds path and sets mode. Owner and group are those of the daemon
// process (or the directory's group if it is setgid).
func listenUnix(path string, mode os.FileMode) (net.Listener, error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("api socket %s exists and is not a socket", path)
		}
		if Probe("unix", path) {
			return nil, fmt.Errorf("api socket %s: another s1panel is already listening", path)
		}
		_ = os.Remove(path) // stale socket
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("api socket %s: %w", path, err)
	}
	// We remove the file ourselves so a restart doesn't race with a lingering close.
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := os.Chmod(path, mode); err != nil {
		ln.Close()
		return nil, fmt.Errorf("api socket %s mode: %w", path, err)
	}
	return ln, nil
}

// StopAccepting closes the listener now; call Close afterwards to drain requests.
func (s *Server) StopAccepting() {
	if s != nil {
		s.ln.Close()
	}
}

// Close shuts the server down, waiting up to 2 s for in-flight requests.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.ln.Close() // stop accepting now; Shutdown below waits for in-flight requests
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.http.Shutdown(ctx)
	if err != nil {
		err = s.http.Close()
	}
	return err
}

// RemoveSocket deletes a socket file left by Listen. Non-sockets are left alone.
func RemoveSocket(path string) {
	if path == "" {
		return
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
}
