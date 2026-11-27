package lcd

import (
	"bytes"
	"sync"
	"testing"
	"time"
)

type fakeDev struct {
	mu      sync.Mutex
	reports [][]byte
}

func (f *fakeDev) Write(b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reports = append(f.reports, append([]byte(nil), b...))
	return nil
}

func (f *fakeDev) Close() error { return nil }

func (f *fakeDev) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reports)
}

func waitIdle(t *testing.T, w *Worker) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if !w.Busy() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("worker stuck busy")
}

func TestWorkerJob(t *testing.T) {
	d := &fakeDev{}
	w := NewWorker(d, WorkerConfig{StartDelay: 10 * time.Millisecond, Keepalive: time.Hour})
	defer w.Close()
	p := true
	if !w.Submit(Job{Orientation: &p, Reports: [][]byte{{1}, {2}}}) {
		t.Fatal("submit refused")
	}
	if w.Submit(Job{}) {
		t.Error("second submit accepted while busy")
	}
	waitIdle(t, w)
	if n := d.count(); n != 3 {
		t.Fatalf("got %d reports, want 3", n)
	}
	if !bytes.Equal(d.reports[0], Orientation(true)) {
		t.Error("orientation not sent first")
	}
}

func TestWorkerKeepalive(t *testing.T) {
	d := &fakeDev{}
	w := NewWorker(d, WorkerConfig{Keepalive: 20 * time.Millisecond})
	time.Sleep(110 * time.Millisecond)
	w.Close()
	if d.count() < 2 {
		t.Errorf("expected idle heartbeats, got %d", d.count())
	}
}

type stampDev struct {
	mu sync.Mutex
	at []time.Time
}

func (s *stampDev) Write([]byte) error {
	s.mu.Lock()
	s.at = append(s.at, time.Now())
	s.mu.Unlock()
	return nil
}

func (s *stampDev) Close() error { return nil }

// Idle keepalives must not slip to 2x refresh (the panel shows "Disconnection").
func TestWorkerKeepaliveNoDoubleGap(t *testing.T) {
	d := &stampDev{}
	refresh := 80 * time.Millisecond
	w := NewWorker(d, WorkerConfig{Keepalive: refresh})
	time.Sleep(900 * time.Millisecond)
	w.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.at) < 5 {
		t.Fatalf("only %d keepalives", len(d.at))
	}
	for i := 1; i < len(d.at); i++ {
		if g := d.at[i].Sub(d.at[i-1]); g > refresh+refresh/2 {
			t.Errorf("keepalive gap %v > %v", g, refresh+refresh/2)
		}
	}
}
