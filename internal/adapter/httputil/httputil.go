package httputil

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	DefaultTimeout    = 30 * time.Second
	MaxResponseBody   = 32 << 20
	MaxErrorBodyRunes = 512
)

// Client wraps http.Client with shared limits.
type Client struct {
	HTTP *http.Client
}

// NewClient returns a client with the default timeout.
func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: DefaultTimeout}}
}

// DoRequest performs an HTTP request and returns the body on success.
func (c *Client) DoRequest(ctx context.Context, req *http.Request, secrets ...string) ([]byte, error) {
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: DefaultTimeout}
	}
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s", RedactSecrets(err.Error(), secrets...))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %s", RedactSecrets(err.Error(), secrets...))
	}
	if len(data) > MaxResponseBody {
		return nil, fmt.Errorf("response exceeds size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := TruncateRunes(strings.TrimSpace(string(data)), MaxErrorBodyRunes)
		msg = RedactSecrets(msg, secrets...)
		return nil, fmt.Errorf("http error (%d): %s", resp.StatusCode, msg)
	}
	return data, nil
}

// TruncateRunes limits a string to max runes.
func TruncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	var n int
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

// RedactSecrets replaces secret substrings and common query token patterns.
func RedactSecrets(msg string, secrets ...string) string {
	out := msg
	for _, sec := range secrets {
		sec = strings.TrimSpace(sec)
		if sec == "" {
			continue
		}
		out = strings.ReplaceAll(out, sec, "[REDACTED]")
		if enc := url.QueryEscape(sec); enc != sec {
			out = strings.ReplaceAll(out, enc, "[REDACTED]")
		}
	}
	const redacted = "[REDACTED]"
	for _, prefix := range []string{"?token=", "&token=", "?api_key=", "&api_key="} {
		searchFrom := 0
		for {
			rest := out[searchFrom:]
			idx := strings.Index(strings.ToLower(rest), prefix)
			if idx < 0 {
				break
			}
			idx += searchFrom
			start := idx + len(prefix)
			end := start
			for end < len(out) && !isQueryValueTerminator(out[end]) {
				// An earlier replacement can insert a marker anywhere in the value.
				if strings.HasPrefix(out[end:], redacted) {
					end += len(redacted)
				} else {
					end++
				}
			}
			out = out[:start] + redacted + out[end:]
			searchFrom = start + len(redacted)
		}
	}
	return out
}

func isQueryValueTerminator(b byte) bool {
	switch b {
	case '&', ' ', '"', '\'', '\r', '\n', ')', ']', '}':
		return true
	default:
		return false
	}
}
