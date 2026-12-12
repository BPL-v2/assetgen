package fetch

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRetriesTooManyRequests(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if ua := r.Header.Get("User-Agent"); ua != UserAgent {
			t.Errorf("User-Agent = %q", ua)
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := New(t.TempDir(), false)
	data, err := c.Fresh(srv.URL)
	if err != nil || string(data) != "ok" || calls.Load() != 2 {
		t.Fatalf("data %q, err %v, calls %d", data, err, calls.Load())
	}
}

func TestNotFoundIsFinal(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	_, err := New(t.TempDir(), false).Immutable(srv.URL)
	if !errors.Is(err, ErrNotFound) || calls.Load() != 1 {
		t.Fatalf("err %v, calls %d; want ErrNotFound after 1 call", err, calls.Load())
	}
}

func TestCacheAndOffline(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte("v1"))
	}))
	defer srv.Close()
	dir := t.TempDir()

	online := New(dir, false)
	if _, err := online.Immutable(srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := online.Immutable(srv.URL); err != nil || calls.Load() != 1 {
		t.Fatalf("Immutable should hit the cache the second time: calls %d, err %v", calls.Load(), err)
	}
	offline := New(dir, true)
	if data, err := offline.Fresh(srv.URL); err != nil || string(data) != "v1" || calls.Load() != 1 {
		t.Fatalf("offline Fresh: %q %v, calls %d", data, err, calls.Load())
	}
	if _, err := offline.Fresh(srv.URL + "/other"); err == nil || !strings.Contains(err.Error(), "--offline") {
		t.Fatalf("offline miss: err %v", err)
	}
}
