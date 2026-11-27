package led

import (
	"log/slog"
	"sync"
)

// Writer is a raw serial frame sink (*Port in production).
type Writer interface {
	Write([]byte) error
	Close() error
}

type setting struct {
	theme     int
	intensity int
	speed     int
}

// Worker sends LED frames from its own goroutine (each frame takes ~25 ms with the
// per-byte pacing) and skips frames identical to the last one sent. Apply never
// blocks; only the newest pending setting is kept (D24).
type Worker struct {
	port Writer
	log  *slog.Logger
	ch   chan setting
	wg   sync.WaitGroup
	once sync.Once
}

func NewWorker(port Writer, log *slog.Logger) *Worker {
	if log == nil {
		log = slog.Default()
	}
	w := &Worker{port: port, log: log, ch: make(chan setting, 1)}
	w.wg.Add(1)
	go w.loop()
	return w
}

// Apply implements engine.LEDSink.
func (w *Worker) Apply(theme, intensity, speed int) {
	s := setting{theme, intensity, speed}
	for {
		select {
		case w.ch <- s:
			return
		default:
			select {
			case <-w.ch: // drop the stale pending one
			default:
			}
		}
	}
}

func (w *Worker) loop() {
	defer w.wg.Done()
	var last *setting
	for s := range w.ch {
		if last != nil && *last == s {
			continue
		}
		f := Frame(Theme(s.theme), s.intensity, s.speed)
		if f == nil {
			continue // ignore theme: no write
		}
		if err := w.port.Write(f); err != nil {
			w.log.Error("led write failed", "err", err)
			continue
		}
		cp := s
		last = &cp
		w.log.Debug("led set", "theme", Theme(s.theme).String(), "intensity", s.intensity, "speed", s.speed)
	}
}

// Close drains the pending setting and closes the port.
func (w *Worker) Close() error {
	w.once.Do(func() { close(w.ch) })
	w.wg.Wait()
	return w.port.Close()
}
