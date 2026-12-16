// Package netbench measures RTT/loss (TCP connect), HTTP download/upload throughput
// with parallel streams, and latency under load (bufferbloat).
package netbench

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noyevy/probed-cli/internal/app"
	"github.com/noyevy/probed-cli/internal/stats"
)

// Target is a speed/ping endpoint.
type Target struct {
	ID      string `json:"id"`
	Loc     string `json:"loc,omitempty"` // city group (IATA-like): alternatives share it
	City    string `json:"city"`
	CC      string `json:"cc"`
	Region  string `json:"region"` // RU, EU, US, AS, ANY
	Host    string `json:"host"`
	Port    int    `json:"port"`
	DL      string `json:"-"` // download URL (large file or parametric)
	UL      string `json:"-"` // upload sink (POST), optional
	Anycast bool   `json:"anycast,omitempty"`
}

// Ping is a TCP-connect RTT series to one target.
type Ping struct {
	ID      string    `json:"id"`
	City    string    `json:"city"`
	CC      string    `json:"cc"`
	Region  string    `json:"region"`
	Host    string    `json:"host"`
	IP      string    `json:"ip,omitempty"`
	Sent    int       `json:"sent"`
	Recv    int       `json:"recv"`
	LossPct float64   `json:"loss_pct"`
	Min     float64   `json:"min_ms"`
	Avg     float64   `json:"avg_ms"`
	P50     float64   `json:"p50_ms"`
	P95     float64   `json:"p95_ms"`
	Max     float64   `json:"max_ms"`
	Jitter  float64   `json:"jitter_ms"`
	Samples []float64 `json:"samples_ms,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// Speed is one throughput test.
type Speed struct {
	ID        string  `json:"id"`
	City      string  `json:"city"`
	CC        string  `json:"cc"`
	Region    string  `json:"region"`
	Dir       string  `json:"direction"` // download | upload
	Streams   int     `json:"streams"`
	Mbps      float64 `json:"mbps"`
	PeakMbps  float64 `json:"peak_mbps"`
	Bytes     int64   `json:"bytes"`
	Seconds   float64 `json:"seconds"`
	IdleRTT   float64 `json:"idle_rtt_ms,omitempty"`
	LoadedRTT float64 `json:"loaded_rtt_p50_ms,omitempty"`
	LoadedP95 float64 `json:"loaded_rtt_p95_ms,omitempty"`
	BloatMs   float64 `json:"bloat_ms"`
	LoadLoss  float64 `json:"loaded_probe_loss_pct,omitempty"`
	Note      string  `json:"note,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// Result is the Net section.
type Result struct {
	Pings      []Ping  `json:"pings"`
	Speeds     []Speed `json:"speeds"`
	BestDL     float64 `json:"best_download_mbps"`
	BestUL     float64 `json:"best_upload_mbps"`
	BloatMs    float64 `json:"bufferbloat_ms"` // worst of the nearest-target tests
	BloatGrade string  `json:"bufferbloat_grade,omitempty"`
}

// ResolveReachable returns a reachable IP address for host:port, supporting
// dual-stack, IPv4-only, and IPv6-only hosts via Go's Happy Eyeballs dialer.
func ResolveReachable(ctx context.Context, host string, portNum int) (string, error) {
	if ip := net.ParseIP(host); ip != nil {
		return host, nil
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(c, "ip", host)
	if err != nil {
		return "", err
	}
	if len(ips) == 0 {
		return "", errors.New("no address")
	}
	var firstV4, firstV6 net.IP
	for _, ip := range ips {
		if ip.To4() != nil {
			if firstV4 == nil {
				firstV4 = ip
			}
		} else if firstV6 == nil {
			firstV6 = ip
		}
	}
	if firstV4 != nil && firstV6 == nil {
		return firstV4.String(), nil
	}
	if firstV6 != nil && firstV4 == nil {
		return firstV6.String(), nil
	}
	// Dual-stack DNS: probe with standard dialer (RFC 6555 Happy Eyeballs) so
	// IPv6-only hosts fall back to AAAA immediately instead of failing on IPv4.
	if portNum <= 0 {
		portNum = 443
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	if conn, derr := d.DialContext(c, "tcp", net.JoinHostPort(host, strconv.Itoa(portNum))); derr == nil {
		addr := conn.RemoteAddr()
		conn.Close()
		if ta, ok := addr.(*net.TCPAddr); ok && ta.IP != nil {
			return ta.IP.String(), nil
		}
	}
	return firstV4.String(), nil
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-tm.C:
		return true
	}
}

// TCPPing measures one TCP handshake time.
func TCPPing(ctx context.Context, addr string, timeout time.Duration) (float64, error) {
	d := net.Dialer{Timeout: timeout}
	t := time.Now()
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	rtt := stats.Ms(time.Since(t))
	c.Close()
	return rtt, nil
}

// PingTarget sends n probes spaced by gap.
func PingTarget(ctx context.Context, t Target, n int, gap time.Duration, keep bool) Ping {
	p := Ping{ID: t.ID, City: t.City, CC: t.CC, Region: t.Region, Host: t.Host}
	ip, err := ResolveReachable(ctx, t.Host, port(t))
	if err != nil {
		p.Error = "dns: " + err.Error()
		p.Sent, p.LossPct = n, 100
		return p
	}
	p.IP = ip
	addr := net.JoinHostPort(ip, strconv.Itoa(port(t)))
	var xs []float64
	for i := 0; i < n && ctx.Err() == nil; i++ {
		if i > 0 && !sleepCtx(ctx, gap) {
			break
		}
		p.Sent++
		rtt, err := TCPPing(ctx, addr, 2*time.Second)
		if err != nil {
			p.Error = shortErr(err)
			continue
		}
		xs = append(xs, rtt)
	}
	Fill(&p, xs)
	if keep {
		p.Samples = roundAll(xs)
	}
	if p.Recv > 0 {
		p.Error = ""
	}
	return p
}

// Fill computes summary statistics from RTT samples.
func Fill(p *Ping, xs []float64) {
	p.Recv = len(xs)
	if p.Sent > 0 {
		p.LossPct = stats.Round(float64(p.Sent-p.Recv)/float64(p.Sent)*100, 1)
	}
	if len(xs) == 0 {
		return
	}
	lo, hi := stats.MinMax(xs)
	p.Min, p.Max = stats.Round(lo, 2), stats.Round(hi, 2)
	p.Avg = stats.Round(stats.Mean(xs), 2)
	p.P50 = stats.Round(stats.Percentile(xs, 50), 2)
	p.P95 = stats.Round(stats.Percentile(xs, 95), 2)
	p.Jitter = stats.Round(stats.Jitter(xs), 2)
}

func roundAll(xs []float64) []float64 {
	out := make([]float64, len(xs))
	for i, x := range xs {
		out[i] = stats.Round(x, 2)
	}
	return out
}

func port(t Target) int {
	if t.Port > 0 {
		return t.Port
	}
	return 443
}

// PingAll pings every target concurrently.
func PingAll(ctx context.Context, ts []Target, n int, gap time.Duration) []Ping {
	out := make([]Ping, len(ts))
	var wg sync.WaitGroup
	for i, t := range ts {
		wg.Add(1)
		go func(i int, t Target) {
			defer wg.Done()
			out[i] = PingTarget(ctx, t, n, gap, true)
		}(i, t)
	}
	wg.Wait()
	return out
}

func shortErr(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	s := err.Error()
	if len(s) > 80 {
		s = s[len(s)-80:]
	}
	return s
}

// client builds an HTTP/1.1-only client (one TCP connection per stream).
func client(streams int) *http.Client {
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		DisableCompression:    true,
		MaxIdleConnsPerHost:   streams,
		MaxConnsPerHost:       streams,
		TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
		ReadBufferSize:        256 << 10,
		WriteBufferSize:       256 << 10,
		ResponseHeaderTimeout: 6 * time.Second,
	}
	return &http.Client{Transport: tr}
}

// SpeedOptions controls a throughput test.
type SpeedOptions struct {
	Streams  int
	Duration time.Duration
	Warmup   time.Duration
	MaxBytes int64 // stop early after this many bytes (data cap)
	Probe    bool  // measure TCP RTT under load
	IdleRTT  float64
	Tick     func(mbps float64, el time.Duration)
}

type counter struct{ n atomic.Int64 }

type countReader struct {
	mu       sync.Mutex
	c        *counter
	warmed   *atomic.Bool
	aborted  bool
	left     int64
	sentPre  int64 // bytes counted before warmup finished
	sentPost int64 // bytes counted after warmup finished
	buf      []byte
}

func (r *countReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.aborted {
		return 0, io.ErrClosedPipe
	}
	if r.left <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.left {
		n = int(r.left)
	}
	for i := 0; i < n; i += len(r.buf) {
		copy(p[i:n], r.buf)
	}
	r.left -= int64(n)
	if r.warmed != nil && r.warmed.Load() {
		r.sentPost += int64(n)
	} else {
		r.sentPre += int64(n)
	}
	r.c.n.Add(int64(n))
	return n, nil
}

// abort stops further reads/counting and returns (sentPre, sentPost) safely
// even if http.Transport's writeLoop goroutine is still reading the request body.
func (r *countReader) abort() (pre, post int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.aborted = true
	pre, post = r.sentPre, r.sentPost
	r.sentPre, r.sentPost = 0, 0
	return pre, post
}

// Run executes a download (url GET) or upload (url POST) test against t.
func Run(ctx context.Context, t Target, upload bool, o SpeedOptions) Speed {
	s := Speed{ID: t.ID, City: t.City, CC: t.CC, Region: t.Region, Dir: "download", Streams: o.Streams, IdleRTT: o.IdleRTT}
	url := t.DL
	if upload {
		s.Dir = "upload"
		url = t.UL
	}
	if url == "" {
		s.Error = "no endpoint"
		return s
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cl := client(o.Streams)
	defer cl.Transport.(*http.Transport).CloseIdleConnections()
	var cnt counter
	var warmed atomic.Bool
	var warmAdj atomic.Int64
	var errMu sync.Mutex
	var lastErr error
	var okReq atomic.Int64
	rollbackUpload := func(ul *countReader) {
		if ul == nil {
			return
		}
		pre, post := ul.abort()
		if tot := pre + post; tot > 0 {
			cnt.n.Add(-tot)
			// If warmup already captured pre inside warmBytes, subtract it
			// from warmBytes too so (total - warmBytes) stays unbiased.
			if warmed.Load() && pre > 0 {
				warmAdj.Add(pre)
			}
		}
	}
	junk := make([]byte, 64<<10)
	for i := range junk {
		junk[i] = byte(i*7 + 13)
	}
	var wg sync.WaitGroup
	for i := 0; i < o.Streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 128<<10)
			fails := 0
			reqs := 0
			for ctx.Err() == nil && fails < 3 {
				var req *http.Request
				var err error
				var ulBody *countReader
				if upload {
					// Progressive upload chunk: 512 KiB first so even 10–35 Mbps links
					// complete a real HTTP 200 within a short quick run, then 4 MiB,
					// then 25 MiB steady-state so 1–10 Gbps links don't stall on RTTs.
					chunk := int64(25 << 20)
					switch reqs {
					case 0:
						chunk = 512 << 10
					case 1:
						chunk = 4 << 20
					}
					ulBody = &countReader{c: &cnt, warmed: &warmed, left: chunk, buf: junk}
					req, err = http.NewRequestWithContext(ctx, http.MethodPost, url, ulBody)
					if err == nil {
						req.ContentLength = chunk
						req.Header.Set("Content-Type", "application/octet-stream")
					}
				} else {
					req, err = http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
				}
				if err != nil {
					errMu.Lock()
					lastErr = err
					errMu.Unlock()
					return
				}
				req.Header.Set("User-Agent", app.UserAgent)
				req.Header.Set("Accept-Encoding", "identity")
				resp, err := cl.Do(req)
				if err != nil {
					if ctx.Err() == nil {
						rollbackUpload(ulBody)
						fails++
						errMu.Lock()
						lastErr = err
						errMu.Unlock()
						sleepCtx(ctx, 200*time.Millisecond)
					}
					continue
				}
				if resp.StatusCode >= 400 {
					resp.Body.Close()
					rollbackUpload(ulBody)
					fails++
					errMu.Lock()
					lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
					errMu.Unlock()
					continue
				}
				okReq.Add(1)
				reqs++
				for {
					n, err := resp.Body.Read(buf)
					if !upload {
						cnt.n.Add(int64(n))
					}
					if err != nil {
						break
					}
				}
				resp.Body.Close()
			}
		}()
	}

	// latency probe under load
	var probes []float64
	probeSent := 0
	probeDone := make(chan struct{})
	if o.Probe {
		go func() {
			defer close(probeDone)
			ip, err := ResolveReachable(ctx, t.Host, port(t))
			if err != nil {
				return
			}
			addr := net.JoinHostPort(ip, strconv.Itoa(port(t)))
			tk := time.NewTicker(150 * time.Millisecond)
			defer tk.Stop()
			start := time.Now()
			for ctx.Err() == nil {
				select {
				case <-ctx.Done():
					return
				case <-tk.C:
				}
				if time.Since(start) < o.Warmup/2 {
					continue
				}
				rtt, err := TCPPing(ctx, addr, 1500*time.Millisecond)
				if ctx.Err() != nil {
					return
				}
				probeSent++
				if err == nil {
					probes = append(probes, rtt)
				}
			}
		}()
	} else {
		close(probeDone)
	}

	type tickSample struct {
		t     time.Time
		bytes int64
	}
	t0 := time.Now()
	var warmBytes int64 = -1
	var warmAt time.Time
	tk := time.NewTicker(250 * time.Millisecond)
	ticks := []tickSample{{t: t0, bytes: 0}}
	lastChange := t0
	prev := int64(0)
	end := time.After(o.Duration)
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-end:
			break loop
		case now := <-tk.C:
			cur := cnt.n.Load()
			if cur < 0 {
				cur = 0
			}
			ticks = append(ticks, tickSample{t: now, bytes: cur})
			if cur > prev {
				lastChange = now
			}
			prev = cur
			el := now.Sub(t0)
			if warmBytes < 0 && el >= o.Warmup {
				warmed.Store(true)
				warmBytes, warmAt = cur, now
			}
			if o.Tick != nil {
				lo := len(ticks) - 5
				if lo < 0 {
					lo = 0
				}
				dt := now.Sub(ticks[lo].t).Seconds()
				mbps := 0.0
				if dt > 0 && cur > ticks[lo].bytes {
					mbps = float64(cur-ticks[lo].bytes) * 8 / 1e6 / dt
				}
				o.Tick(mbps, el)
			}
			if o.MaxBytes > 0 && cur >= o.MaxBytes {
				break loop
			}
		}
	}
	tk.Stop()
	total := cnt.n.Load()
	fin := time.Now()
	cancel()
	wg.Wait()
	<-probeDone
	if total = cnt.n.Load(); total < 0 {
		total = 0
	}
	s.Bytes = total
	s.Seconds = stats.Round(fin.Sub(t0).Seconds(), 2)
	// the server may stop serving early (rate limits): measure over the active window only
	stopped := total > 0 && lastChange.After(t0) && fin.Sub(lastChange) > time.Second
	stopAt := fin
	if stopped {
		stopAt = lastChange
	}
	effWarm := warmBytes
	if effWarm >= 0 {
		effWarm -= warmAdj.Load()
		if effWarm < 0 {
			effWarm = 0
		}
	}
	if effWarm >= 0 && total > effWarm && stopAt.Sub(warmAt) > 500*time.Millisecond {
		s.Mbps = stats.Round(float64(total-effWarm)*8/1e6/stopAt.Sub(warmAt).Seconds(), 1)
	} else if stopAt.Sub(t0) > 0 {
		s.Mbps = stats.Round(float64(total)*8/1e6/stopAt.Sub(t0).Seconds(), 1)
	}
	if stopped && s.Error == "" {
		errMu.Lock()
		why := "server stopped sending"
		if lastErr != nil {
			why += ": " + shortErr(lastErr)
		}
		errMu.Unlock()
		s.Note = why
	}
	for i := 0; i+4 < len(ticks); i++ {
		dt := ticks[i+4].t.Sub(ticks[i].t).Seconds()
		db := ticks[i+4].bytes - ticks[i].bytes
		if dt > 0 && db > 0 {
			if v := float64(db) * 8 / 1e6 / dt; v > s.PeakMbps {
				s.PeakMbps = stats.Round(v, 1)
			}
		}
	}
	if s.PeakMbps < s.Mbps { // very fast links hit the data cap before a full 1 s window
		s.PeakMbps = s.Mbps
	}
	if okReq.Load() == 0 || total == 0 {
		errMu.Lock()
		if lastErr != nil {
			s.Error = shortErr(lastErr)
		} else {
			s.Error = "no data"
		}
		errMu.Unlock()
	}
	if len(probes) > 0 {
		s.LoadedRTT = stats.Round(stats.Percentile(probes, 50), 1)
		s.LoadedP95 = stats.Round(stats.Percentile(probes, 95), 1)
		if s.IdleRTT > 0 {
			s.BloatMs = stats.Round(maxf(0, s.LoadedRTT-s.IdleRTT), 1)
		}
	}
	if probeSent > 0 {
		s.LoadLoss = stats.Round(float64(probeSent-len(probes))/float64(probeSent)*100, 1)
	}
	return s
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// BloatGrade maps added latency under load to a letter (Waveform-like scale).
func BloatGrade(ms float64) string {
	switch {
	case ms < 5:
		return "A+"
	case ms < 30:
		return "A"
	case ms < 60:
		return "B"
	case ms < 200:
		return "C"
	case ms < 400:
		return "D"
	}
	return "F"
}

// Nearest returns targets sorted by measured p50 RTT (unreachable last).
func Nearest(ts []Target, pings []Ping) []Target {
	rtt := map[string]float64{}
	for _, p := range pings {
		if p.Recv > 0 {
			rtt[p.ID] = p.P50
		}
	}
	out := append([]Target(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool {
		a, aok := rtt[out[i].ID]
		b, bok := rtt[out[j].ID]
		if aok != bok {
			return aok
		}
		return a < b
	})
	return out
}
