// Package fetch downloads upstream data with a disk cache, retries and offline support.
package fetch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// UserAgent identifies assetgen to upstream servers.
const UserAgent = "assetgen (+https://github.com/BPL-v2/assetgen)"

// ErrNotFound is returned for a 404: the resource does not exist, as opposed to a failed request.
var ErrNotFound = errors.New("not found")

// Client fetches URLs, caching every response body under Dir.
type Client struct {
	Dir     string
	Offline bool
	http    *http.Client
}

func New(dir string, offline bool) *Client {
	return &Client{Dir: dir, Offline: offline, http: &http.Client{Timeout: 2 * time.Minute}}
}

// Fresh returns the current content of url: downloaded when online (and cached), from the cache
// when offline. Use it for indexes and other data that changes upstream.
func (c *Client) Fresh(url string) ([]byte, error) {
	if c.Offline {
		return c.cached(url)
	}
	return c.download(url)
}

// Immutable returns url's content from the cache if present, downloading it once otherwise. Use it
// for content that never changes at a given URL, such as icons.
func (c *Client) Immutable(url string) ([]byte, error) {
	if data, err := os.ReadFile(c.path(url)); err == nil {
		return data, nil
	}
	if c.Offline {
		return c.cached(url)
	}
	return c.download(url)
}

func (c *Client) cached(url string) ([]byte, error) {
	data, err := os.ReadFile(c.path(url))
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("%s is not cached (run without --offline to download it)", url)
	}
	return data, err
}

// download retries network errors, 5xx and 429 with exponential backoff (honouring Retry-After),
// for up to about five minutes.
func (c *Client) download(url string) ([]byte, error) {
	var lastErr error
	for attempt := range 8 {
		data, wait, err := c.get(url)
		if err == nil {
			return data, c.store(url, data)
		}
		lastErr = err
		if wait < 0 {
			break
		}
		if wait == 0 {
			wait = min(time.Duration(1<<attempt)*time.Second, time.Minute)
		}
		time.Sleep(wait)
	}
	return nil, lastErr
}

// get makes one request. wait < 0 means the error is final; otherwise retry after wait (0: backoff).
func (c *Client) get(url string) (data []byte, wait time.Duration, err error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, -1, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, -1, fmt.Errorf("GET %s: %w", url, ErrNotFound)
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		var wait time.Duration
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = min(time.Duration(s)*time.Second, 2*time.Minute)
		}
		return nil, wait, fmt.Errorf("GET %s: %s", url, resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, -1, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("GET %s: %w", url, err)
	}
	return data, 0, nil
}

func (c *Client) path(url string) string {
	sum := sha256.Sum256([]byte(url))
	h := hex.EncodeToString(sum[:])
	return filepath.Join(c.Dir, h[:2], h[2:])
}

// store writes atomically, so a crash never leaves a truncated file that Immutable would trust.
func (c *Client) store(url string, data []byte) error {
	p := c.path(url)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}
