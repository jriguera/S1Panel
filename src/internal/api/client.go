package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// Client talks to the daemon over the Unix socket or TCP.
type Client struct {
	base  string
	token string
	hc    *http.Client
}

// NewUnixClient connects to the Unix socket at path.
func NewUnixClient(path string) *Client {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}}
	return &Client{base: "http://s1panel", hc: &http.Client{Transport: tr, Timeout: Timeout + 5*time.Second}}
}

// NewURLClient connects over TCP, e.g. "http://host:8686".
func NewURLClient(url, token string) *Client {
	return &Client{base: strings.TrimRight(url, "/"), token: token, hc: &http.Client{Timeout: Timeout + 5*time.Second}}
}

// NewClient connects to an api.listen address: a socket path or host:port.
func NewClient(network, addr, token string) *Client {
	if network == "unix" {
		c := NewUnixClient(addr)
		c.token = token
		return c
	}
	return NewURLClient("http://"+addr, token)
}

// Probe reports whether something accepts connections at network/addr (500 ms).
func Probe(network, addr string) bool {
	c, err := net.DialTimeout(network, addr, 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// Do sends in as JSON (nil for no body) and decodes the reply into out (nil to skip).
// API errors are returned as *Error.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	b, err := c.Raw(ctx, method, path, in)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Raw is Do without decoding (used for the PNG screenshot).
func (c *Client) Raw(ctx context.Context, method, path string, in any) ([]byte, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("s1panel daemon not reachable: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		e := &Error{Code: resp.StatusCode}
		if json.Unmarshal(b, e) != nil || e.Message == "" {
			e.Message = fmt.Sprintf("%s: %s", resp.Status, strings.TrimSpace(string(b)))
		}
		return nil, e
	}
	return b, nil
}
