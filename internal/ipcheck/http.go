package ipcheck

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// BrowserUA is used for service probes: several services serve different pages to bots.
const BrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/135.0.0.0 Safari/537.36"

type resp struct {
	Status int
	Body   string
	URL    string // final URL after redirects
	Header http.Header
	Ms     float64
}

type stackKey struct{}

// withStack binds an IP stack preference ("v4", "v6", "proxy") to ctx.
func withStack(ctx context.Context, stack string) context.Context {
	return context.WithValue(ctx, stackKey{}, stack)
}

func stackFrom(ctx context.Context) string {
	if s, ok := ctx.Value(stackKey{}).(string); ok {
		return s
	}
	return "v4"
}

func newClient(network string, follow bool, proxyFn func(*http.Request) (*url.URL, error)) *http.Client {
	d := &net.Dialer{Timeout: 6 * time.Second}
	tr := &http.Transport{
		Proxy: proxyFn,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			if proxyFn != nil {
				return d.DialContext(ctx, "tcp", addr)
			}
			return d.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout:   6 * time.Second,
		ResponseHeaderTimeout: 9 * time.Second,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		MaxIdleConnsPerHost:   6,
	}
	c := &http.Client{Transport: tr, Timeout: 14 * time.Second}
	if !follow {
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return c
}

var (
	clientMu       sync.RWMutex
	client4        = newClient("tcp4", true, nil)
	client4NoRedir = newClient("tcp4", false, nil)
	client6        = newClient("tcp6", true, nil)
	client6NoRedir = newClient("tcp6", false, nil)
	clientProxy    *http.Client
	clientProxyNR  *http.Client
)

// SanitizeProxy removes any username/password (and path/query) from a proxy URL,
// returning only scheme://host[:port] so credentials never leak into reports or UI.
func SanitizeProxy(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	norm := raw
	if !strings.Contains(norm, "://") {
		norm = "http://" + norm
	}
	u, err := url.Parse(norm)
	if err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	// Fallback for malformed inputs: strip any userinfo before '@'.
	if idx := strings.LastIndex(raw, "@"); idx >= 0 {
		if sch := strings.Index(raw, "://"); sch >= 0 && sch < idx {
			return raw[:sch+3] + raw[idx+1:]
		}
		return raw[idx+1:]
	}
	return raw
}

func closeClientIdle(c *http.Client) {
	if c == nil {
		return
	}
	if tr, ok := c.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

// SetProxy configures an optional HTTP/HTTPS/SOCKS5 proxy for IP Region probes.
func SetProxy(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		clientMu.Lock()
		oldP, oldNR := clientProxy, clientProxyNR
		clientProxy, clientProxyNR = nil, nil
		clientMu.Unlock()
		closeClientIdle(oldP)
		closeClientIdle(oldNR)
		return nil
	}
	norm := raw
	if !strings.Contains(norm, "://") {
		norm = "http://" + norm
	}
	u, err := url.Parse(norm)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid proxy URL %q (example: http://127.0.0.1:8080 or socks5://127.0.0.1:1080)", SanitizeProxy(raw))
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return fmt.Errorf("unsupported proxy scheme %q (want http, https, or socks5)", u.Scheme)
	}
	pfn := http.ProxyURL(u)
	clientMu.Lock()
	oldP, oldNR := clientProxy, clientProxyNR
	clientProxy = newClient("tcp", true, pfn)
	clientProxyNR = newClient("tcp", false, pfn)
	clientMu.Unlock()
	closeClientIdle(oldP)
	closeClientIdle(oldNR)
	return nil
}

type reqOpt struct {
	method  string
	body    string
	headers map[string]string
	browser bool
	noRedir bool
	limit   int64
	v6      bool
}

func pickClient(ctx context.Context, o reqOpt) *http.Client {
	clientMu.RLock()
	defer clientMu.RUnlock()
	st := stackFrom(ctx)
	if st == "proxy" && clientProxy != nil {
		if o.noRedir {
			return clientProxyNR
		}
		return clientProxy
	}
	if o.v6 || st == "v6" {
		if o.noRedir {
			return client6NoRedir
		}
		return client6
	}
	if o.noRedir {
		return client4NoRedir
	}
	return client4
}

func doRequest(ctx context.Context, rawURL string, o reqOpt) (*http.Response, time.Time, error) {
	m := o.method
	if m == "" {
		m = http.MethodGet
	}
	var body io.Reader
	if o.body != "" {
		body = strings.NewReader(o.body)
	}
	req, err := http.NewRequestWithContext(ctx, m, rawURL, body)
	if err != nil {
		return nil, time.Time{}, err
	}
	if o.browser {
		req.Header.Set("User-Agent", BrowserUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	} else {
		req.Header.Set("User-Agent", "curl/8.8.0")
		req.Header.Set("Accept", "*/*")
	}
	for k, v := range o.headers {
		req.Header.Set(k, v)
	}
	c := pickClient(ctx, o)
	t := time.Now()
	r, err := c.Do(req)
	return r, t, err
}

func fetch(ctx context.Context, rawURL string, o reqOpt) (*resp, error) {
	r, t, err := doRequest(ctx, rawURL, o)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	lim := o.limit
	if lim == 0 {
		lim = 2 << 20
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, lim))
	if err != nil {
		return nil, err
	}
	return &resp{
		Status: r.StatusCode,
		Body:   string(b),
		URL:    r.Request.URL.String(),
		Header: r.Header,
		Ms:     float64(time.Since(t).Microseconds()) / 1000,
	}, nil
}

// ParseTrace parses Cloudflare /cdn-cgi/trace key=value output.
func ParseTrace(s string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			m[k] = v
		}
	}
	return m
}
