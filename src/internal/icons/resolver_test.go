package icons

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const testSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M0 0h24v24H0z"/></svg>`

func TestResolverOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mdi/x.svg" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(testSVG))
	}))
	defer srv.Close()
	old := BaseURL
	BaseURL = srv.URL
	defer func() { BaseURL = old }()

	local, cache := t.TempDir(), t.TempDir()
	if err := Save(local, "mdi/local", []byte(testSVG)); err != nil {
		t.Fatal(err)
	}
	r := &Resolver{Dirs: []string{local}, Cache: cache, Online: true}
	if _, err := r.Get("mdi/local"); err != nil {
		t.Fatalf("local: %v", err)
	}
	if _, err := r.Get("mdi/x"); err != ErrPending {
		t.Fatalf("want pending, got %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if b, err := r.Get("mdi/x"); err == nil {
			if string(b) != testSVG {
				t.Fatal("content")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("download never finished")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(cache, "mdi", "x.svg")); err != nil {
		t.Fatalf("not cached: %v", err)
	}
	if _, err := r.Get("../etc/passwd"); err == nil {
		t.Fatal("path traversal accepted")
	}
	off := &Resolver{Cache: t.TempDir()}
	if _, err := off.Get("mdi/x"); err == nil || err == ErrPending {
		t.Fatalf("offline should fail: %v", err)
	}
}
