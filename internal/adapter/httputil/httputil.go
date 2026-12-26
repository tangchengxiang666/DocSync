package httputil

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultTimeout    = 30 * time.Second
	MaxResponseBody   = 32 << 20
	MaxErrorBodyRunes = 512
	maxErrorBytes     = 8 << 10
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
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: DefaultTimeout}
	}
	if ctx != nil {
		req = req.WithContext(ctx)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, RequestError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes+1))
		// Never echo a partial credential at the truncation boundary.
		if err != nil || len(data) > maxErrorBytes {
			return nil, fmt.Errorf("http error (%d): response body omitted", resp.StatusCode)
		}
		msg := RedactSecrets(strings.TrimSpace(string(data)), secrets...)
		return nil, fmt.Errorf("http error (%d): %s", resp.StatusCode, TruncateRunes(msg, MaxErrorBodyRunes))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBody+1))
	if err != nil {
		return nil, fmt.Errorf("read response: %s", RedactSecrets(err.Error(), secrets...))
	}
	if len(data) > MaxResponseBody {
		return nil, fmt.Errorf("response exceeds size limit")
	}
	return data, nil
}

// RequestError keeps useful failure categories without printing the request
// URL, which can contain credentials in the path as well as the query.
func RequestError(err error) error {
	var network net.Error
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.As(err, &network) && network.Timeout():
		return errors.New("HTTP request timed out")
	case errors.As(err, &dns):
		return errors.New("DNS lookup failed")
	case errors.As(err, &cert):
		return errors.New("TLS certificate verification failed")
	default:
		return errors.New("HTTP request failed (check URL and network connectivity)")
	}
}

// TruncateRunes limits a string to max runes.
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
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
	var b strings.Builder
	last := 0
	for i := 0; i < len(out); i++ {
		if out[i] != '?' && out[i] != '&' {
			continue
		}
		// Compute offsets on the original bytes. Unicode case conversion can
		// change the byte length of any text preceding a URL.
		key := i + 1
		j := strings.IndexAny(out[key:], "=&? \t\r\n")
		if j < 0 || out[key+j] != '=' {
			continue
		}
		switch strings.ToLower(out[key : key+j]) {
		case "token", "access_token", "api_key", "api-key", "apikey", "key", "signature", "sig":
		default:
			continue
		}
		start := key + j + 1
		end := start
		for end < len(out) && !isQueryValueTerminator(out[end]) {
			if strings.HasPrefix(out[end:], redacted) {
				end += len(redacted)
			} else {
				end++
			}
		}
		if last == 0 {
			b.Grow(len(out))
		}
		b.WriteString(out[last:start])
		b.WriteString(redacted)
		last = end
		i = end - 1
	}
	if last == 0 {
		return out
	}
	b.WriteString(out[last:])
	return b.String()
}

func isQueryValueTerminator(b byte) bool {
	switch b {
	case '&', ' ', '"', '\'', '\r', '\n', '\t', ')', ']', '}':
		return true
	default:
		return false
	}
}
