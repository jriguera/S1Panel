package lcd

import (
	"log/slog"
	"sync"
	"time"
)

// Device is a raw HID report sink.
type Device interface {
	Write(report []byte) error
	Close() error
}

// Job is one unit of work for the LCD: either a full redraw (Redraw chunks)
// or a batch of partial updates. Orientation, if set, is sent first.
type Job struct {
	Orientation *bool
	Redraw      bool
	Reports     [][]byte
}

// WorkerConfig holds the timing parameters.
type WorkerConfig struct {
	StartDelay time.Duration // cool-down before first write (1000ms)
	Keepalive  time.Duration // max silence before a time-sync packet (lcd.keepalive)
	Log        *slog.Logger
	Now        func() time.Time
}

// ClockSync is how often the panel clock is resynced while updates stream non-stop
// (the idle keepalive already resyncs it otherwise).
const ClockSync = time.Minute

// RedrawDelay is the pause after a full redraw before the next job (upstream used refresh).
const RedrawDelay = 1600 * time.Millisecond

// Worker serialises all writes to the device. Submit never blocks: while a
// job is running, Busy() reports true and the engine accumulates dirty
// rects instead of queueing (D-dirty).
type Worker struct {
	dev  Device
	cfg  WorkerConfig
	jobs chan Job
	done chan struct{}
	wg   sync.WaitGroup

	mu       sync.Mutex
	busy     bool
	lastBeat time.Time
	lastIO   time.Time
}

func NewWorker(dev Device, cfg WorkerConfig) *Worker {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	w := &Worker{dev: dev, cfg: cfg, jobs: make(chan Job, 1), done: make(chan struct{})}
	w.wg.Add(1)
	go w.loop()
	return w
}

// Busy reports whether a job is pending or running.
func (w *Worker) Busy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.busy
}

// Submit hands a job to the worker; returns false if busy (job dropped).
func (w *Worker) Submit(j Job) bool {
	w.mu.Lock()
	if w.busy {
		w.mu.Unlock()
		return false
	}
	w.busy = true
	w.mu.Unlock()
	w.jobs <- j
	return true
}

// Close stops the worker and closes the device.
func (w *Worker) Close() error {
	close(w.done)
	w.wg.Wait()
	return w.dev.Close()
}

func (w *Worker) write(b []byte) {
	if err := w.dev.Write(b); err != nil {
		w.cfg.Log.Debug("lcd write failed", "err", err) // swallowed, like upstream
	}
	w.mu.Lock()
	w.lastIO = w.cfg.Now()
	w.mu.Unlock()
}

func (w *Worker) maybeBeat() {
	now := w.cfg.Now()
	if now.Sub(w.lastBeat) > ClockSync {
		w.write(Heartbeat(now))
		w.lastBeat = now
	}
}

func (w *Worker) sleep(d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-w.done:
		return false
	}
}

func (w *Worker) loop() {
	defer w.wg.Done()
	if !w.sleep(w.cfg.StartDelay) {
		return
	}
	w.lastBeat = w.cfg.Now()
	w.lastIO = w.lastBeat
	idle := w.cfg.Keepalive
	if idle <= 0 {
		idle = time.Second
	}
	// Check several times per interval: ticking at exactly `idle` misses every other
	// beat to timer jitter (3.2s gaps), and the panel then shows its "Disconnection" screen.
	check := idle / 8
	if check > 200*time.Millisecond {
		check = 200 * time.Millisecond
	}
	if check < 10*time.Millisecond {
		check = 10 * time.Millisecond
	}
	tick := time.NewTicker(check)
	defer tick.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-tick.C:
			w.mu.Lock()
			quiet := !w.busy && w.cfg.Now().Sub(w.lastIO) >= idle
			w.mu.Unlock()
			if quiet {
				now := w.cfg.Now()
				w.write(Heartbeat(now))
				w.lastBeat = now
			}
		case j := <-w.jobs:
			w.run(j)
			w.mu.Lock()
			w.busy = false
			w.mu.Unlock()
		}
	}
}

func (w *Worker) run(j Job) {
	if j.Orientation != nil {
		w.write(Orientation(*j.Orientation))
	}
	for _, r := range j.Reports {
		w.maybeBeat()
		w.write(r)
	}
	if j.Redraw {
		w.sleep(min(RedrawDelay, w.cfg.Keepalive))
	}
}
