package led

import (
	"sync"
	"testing"
)

type fakePort struct {
	mu     sync.Mutex
	frames [][]byte
}

func (f *fakePort) Write(b []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.frames = append(f.frames, append([]byte(nil), b...))
	return nil
}

func (f *fakePort) Close() error { return nil }

func TestWorker(t *testing.T) {
	p := &fakePort{}
	w := NewWorker(p, nil)
	w.Apply(2, 3, 3)
	w.Close()
	w2 := NewWorker(p, nil)
	w2.Apply(6, 1, 1) // ignore: no write
	w2.Close()
	if len(p.frames) != 1 || p.frames[0][1] != 2 {
		t.Fatalf("frames %v", p.frames)
	}
}
