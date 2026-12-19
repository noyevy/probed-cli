package ipcheck

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestParseASN(t *testing.T) {
	cases := map[string]int{"AS64500 Example": 64500, "AS13335": 13335, "15169": 15169, "": 0, "Google": 0}
	for in, want := range cases {
		if got, _ := ParseASN(in); got != want {
			t.Errorf("ParseASN(%q)=%d want %d", in, got, want)
		}
	}
	if _, org := ParseASN("AS1 Foo Bar"); org != "Foo Bar" {
		t.Errorf("org=%q", org)
	}
}

func TestReverseAndClassify(t *testing.T) {
	if r, ok := ReverseIPv4("1.2.3.4"); !ok || r != "4.3.2.1" {
		t.Fatal(r)
	}
	if _, ok := ReverseIPv4("::1"); ok {
		t.Fatal("v6 must not reverse")
	}
	if ClassifyAnswer("zen", []string{"127.255.255.254"}) != "refused" {
		t.Fatal("refused")
	}
	if ClassifyAnswer("zen", []string{"127.0.0.2"}) != "listed" {
		t.Fatal("listed")
	}
	if ClassifyAnswer("zen", []string{"10.0.0.1"}) != "ignore" {
		t.Fatal("ignore")
	}
}

func TestAggregateMismatchFlags(t *testing.T) {
	r := &Result{Geo: []Geo{
		{Source: "a", Country: "DE", ASN: 64500, Org: "Example Cloud", Hosting: bp(true), Proxy: bp(true)},
		{Source: "b", Country: "DE", ASN: 64500},
		{Source: "c", Country: "NL", ASN: 64501, Tor: bp(true)},
		{Source: "d", Error: "rate limited", Country: "US"},
	}}
	Aggregate(r)
	if r.Country != "DE" || !r.Mismatch || r.ASN != 64500 || r.Org != "Example Cloud" || !r.Hosting {
		t.Fatalf("%+v", r)
	}
	if strings.Join(r.Flags, ",") != "tor" { // proxy needs 2 votes
		t.Fatalf("flags %v", r.Flags)
	}
	s, notes := Score(r)
	if s >= 100 || len(notes) == 0 {
		t.Fatalf("score %d %v", s, notes)
	}
}

func TestScoreClean(t *testing.T) {
	r := &Result{Country: "DE", Services: []Service{{Name: "x", Status: "ok", Region: "DE"}}, DNSBL: &DNSBL{Checked: 10}}
	if s, _ := Score(r); s != 100 {
		t.Fatalf("clean score %d", s)
	}
	r.Services = append(r.Services, Service{Name: "y", Status: "unsupported"}, Service{Name: "z", Status: "ok", Region: "US"})
	if s, _ := Score(r); s != 100-6-3 {
		t.Fatalf("score %d", s)
	}
}

func TestDPIVerdict(t *testing.T) {
	ok := DPIProbe{Kind: "sni", Status: "ok"}
	if v, b, n := DPIVerdict([]DPIProbe{ok, {Kind: "tcp16", Status: "error"}}); v != "none" || b != 0 || n != 1 {
		t.Fatal(v, b, n)
	}
	if v, _, _ := DPIVerdict([]DPIProbe{ok, {Kind: "tcp16", Status: "throttled"}}); v != "tcp16-freeze" {
		t.Fatal(v)
	}
	if v, _, _ := DPIVerdict([]DPIProbe{{Kind: "sni", Status: "blocked"}, {Kind: "mtproto", Status: "blocked"}}); v != "mixed" {
		t.Fatal(v)
	}
}

func TestMTProtoHeader(t *testing.T) {
	for i := 0; i < 200; i++ {
		h := MTProtoHeader(4)
		if len(h) != 64 || h[0] == 0xef || binary.LittleEndian.Uint32(h[4:8]) == 0 {
			t.Fatal("bad header")
		}
		if binary.LittleEndian.Uint32(h[56:60]) != 0xeeeeeeee || binary.LittleEndian.Uint16(h[60:62]) != 4 {
			t.Fatal("tag/dc")
		}
	}
}

func TestDigAndTrace(t *testing.T) {
	v := []any{[]any{"x", nil, []any{[]any{[]any{"pl", "PL"}}}}}
	if dig(v, 0, 2, 0, 0, 1) != "PL" || dig(v, 5) != nil {
		t.Fatal("dig")
	}
	m := ParseTrace("fl=1\nip=1.2.3.4\nloc=PL\n")
	if m["ip"] != "1.2.3.4" || m["loc"] != "PL" {
		t.Fatal(m)
	}
}

func TestMask(t *testing.T) {
	r := &Result{
		IPv4:     "203.0.113.65",
		IPv6:     "2001:db8:1234:5678::1",
		RDNS:     "ip-203-0-113-65.example.net",
		Geo:      []Geo{{IP: "203.0.113.65"}, {IP: "2001:db8:1234:5678::1"}},
		Services: []Service{{Detail: "seen 203.0.113.65 and 2001:db8:1234:5678::1"}},
	}
	Mask(r)
	if r.IPv4 != "203.0.113.0/24" || r.IPv6 != "2001:db8:1234::/48" {
		t.Fatalf("masked IPs mismatch: v4=%q v6=%q", r.IPv4, r.IPv6)
	}
	if r.Geo[0].IP != "203.0.113.0/24" || r.Geo[1].IP != "2001:db8:1234::/48" {
		t.Fatalf("geo IPs mismatch: %+v", r.Geo)
	}
	if strings.Contains(r.Services[0].Detail, ".65") || strings.Contains(r.Services[0].Detail, "5678") {
		t.Fatalf("service detail leaked IP: %q", r.Services[0].Detail)
	}
	if r.RDNS != "ip-203-0-113-*.example.net" {
		t.Fatalf("rDNS mismatch: %q", r.RDNS)
	}
	// Non-IP rDNS is preserved as-is.
	r2 := &Result{IPv4: "203.0.113.65", RDNS: "mail.example.com"}
	Mask(r2)
	if r2.RDNS != "mail.example.com" {
		t.Fatalf("non-IP rDNS changed: %q", r2.RDNS)
	}
	// Idempotent when called twice.
	Mask(r)
	if r.IPv4 != "203.0.113.0/24" || r.IPv6 != "2001:db8:1234::/48" {
		t.Fatalf("idempotency failed: v4=%q v6=%q", r.IPv4, r.IPv6)
	}
}

func TestTCP16Probe(t *testing.T) {
	full := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write(make([]byte, 128<<10))
	}))
	defer full.Close()
	stall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.Write(make([]byte, 16<<10))
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	defer stall.Close()
	if p := probeTCP16(context.Background(), "full", full.URL); p.Status != "ok" {
		t.Fatalf("full: %+v", p)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if p := probeTCP16(ctx, "stall", stall.URL); p.Status != "throttled" || p.Bytes < 8<<10 {
		t.Fatalf("stall: %+v", p)
	}
}

func TestDTIHParseAndEvaluate(t *testing.T) {
	raw := []byte(`{"feed":"public","entries":[
		{"network":"198.51.100.10","family":4,"scope":"global","rung":"address","attack_types":["scanner"],"confidence":0},
		{"network":"198.51.100.20","family":4,"scope":"global","rung":"address","attack_types":["bruteforce","scanner"],"confidence":0},
		{"network":"198.51.101.0/24","family":4,"scope":"global","rung":"subnet","attack_types":["recon"],"confidence":0},
		{"network":"1.2.3.4","family":4,"scope":"global","rung":"address","attack_types":["scanner"],"confidence":0}
	]}`)
	entries, err := ParseDTIHFeed(raw)
	if err != nil || len(entries) != 4 {
		t.Fatalf("ParseDTIHFeed: %v, len=%d", err, len(entries))
	}
	asnPfx := []netip.Prefix{
		netip.MustParsePrefix("198.51.100.0/23"),
	}
	d := EvaluateDTIH(entries, "198.51.100.10", "", 64500, asnPfx)
	if !d.Listed || d.MatchNetwork != "198.51.100.10" || len(d.AttackTypes) != 1 || d.AttackTypes[0] != "scanner" {
		t.Fatalf("listed mismatch: %+v", d)
	}
	if d.Subnet24 != "198.51.100.0/24" || d.Subnet24Hits != 2 || d.Subnet24Types["scanner"] != 2 || d.Subnet24Types["bruteforce"] != 1 {
		t.Fatalf("subnet24 mismatch: %+v", d)
	}
	if d.ASNHits != 3 || d.ASNPrefixes != 1 || d.ASNTypes["recon"] != 1 {
		t.Fatalf("asn mismatch: %+v", d)
	}

	r := &Result{IPv4: "198.51.100.10", Country: "DE", DTIH: d}
	if s, _ := Score(r); s != 75 {
		t.Fatalf("expected score 75 for DTIH-listed IP, got %d", s)
	}
	Mask(r)
	if r.DTIH.MatchNetwork != "198.51.100.0/24" || r.DTIH.Subnet24 != "198.51.100.0/24" {
		t.Fatalf("mask failed: %+v", r.DTIH)
	}
}

func TestDualStackAttentionAndCountryName(t *testing.T) {
	if got := CountryName("de"); got != "Germany" {
		t.Fatalf("CountryName(de)=%q", got)
	}
	if got := CountryName("ZZ"); got != "ZZ" {
		t.Fatalf("CountryName(ZZ)=%q", got)
	}
	r := &Result{
		IPv4:      "1.2.3.4",
		IPv6:      "2001:db8::1",
		DualStack: true,
		Geo: []Geo{
			{Source: "ipinfo.io", Country: "DE", CountryV6: "DE"},
			{Source: "cloudflare", Country: "DE", CountryV6: "NL"},
		},
		Services: []Service{
			{Name: "Google", Group: GroupPlatforms, Status: "ok", Region: "DE", StatusV6: "ok", RegionV6: "NL"},
			{Name: "ChatGPT", Group: GroupPlatforms, Status: "ok", Region: "DE", StatusV6: "ok", RegionV6: "DE"},
			{Name: "Google Search", Group: GroupAvailability, Status: "captcha", Detail: "redirected to /sorry/", StatusV6: "captcha", DetailV6: "redirected to /sorry/"},
		},
	}
	Aggregate(r)
	if r.Country != "DE" || r.CountryName != "Germany" || r.PlatformConsensus != "DE" {
		t.Fatalf("unexpected consensus: %+v", r)
	}
	if r.GeoAgreement != 2 || r.GeoTotal != 2 {
		t.Fatalf("geo agreement %d/%d", r.GeoAgreement, r.GeoTotal)
	}
	if len(r.Attention) != 2 {
		t.Fatalf("expected 2 attention items, got %d: %+v", len(r.Attention), r.Attention)
	}
	if r.Attention[0].Service != "Google" || r.Attention[0].IPVersion != "v6" || r.Attention[0].Kind != "mismatch" {
		t.Fatalf("unexpected first attention item: %+v", r.Attention[0])
	}
	if r.Attention[1].Service != "Google Search" || r.Attention[1].IPVersion != "both" || r.Attention[1].Kind != "captcha" {
		t.Fatalf("unexpected second attention item: %+v", r.Attention[1])
	}
}

func TestSanitizeProxyAndMask(t *testing.T) {
	cases := map[string]string{
		"http://demo:fakepass@localhost:8888":       "http://localhost:8888",
		"socks5://user:p@ss@127.0.0.1:1080/foo?a=1": "socks5://127.0.0.1:1080",
		"127.0.0.1:8080":                            "http://127.0.0.1:8080",
		"":                                          "",
	}
	for in, want := range cases {
		got := SanitizeProxy(in)
		if got != want {
			t.Errorf("SanitizeProxy(%q) = %q, want %q", in, got, want)
		}
		if strings.Contains(got, "fakepass") || strings.Contains(got, "demo") {
			t.Errorf("SanitizeProxy(%q) leaked credentials: %q", in, got)
		}
	}
	r := &Result{IPv4: "203.0.113.7", ProxyUsed: "http://demo:fakepass@localhost:8888"}
	Mask(r)
	if r.ProxyUsed != "http://localhost:8888" {
		t.Fatalf("Mask did not sanitize ProxyUsed: %q", r.ProxyUsed)
	}
}

func TestCoverageClassification(t *testing.T) {
	// All failed -> insufficient
	r0 := &Result{
		Geo:      []Geo{{Source: "ipinfo.io", Error: "timeout"}},
		Services: []Service{{Name: "Google", Status: "error", Detail: "timeout"}},
	}
	ans, tot, pct, conf := Coverage(r0)
	if ans != 0 || tot != 2 || pct != 0 || conf != "insufficient" {
		t.Fatalf("expected insufficient 0/2, got %d/%d %.1f %s", ans, tot, pct, conf)
	}
	// Partial (50%)
	r50 := &Result{
		Geo:      []Geo{{Source: "ipinfo.io", Country: "DE"}, {Source: "ipwho.is", Error: "timeout"}},
		Services: []Service{{Name: "Google", Status: "ok", Region: "DE"}, {Name: "YouTube", Status: "error"}},
	}
	ans, tot, pct, conf = Coverage(r50)
	if ans != 2 || tot != 4 || pct != 50 || conf != "partial" {
		t.Fatalf("expected partial 2/4, got %d/%d %.1f %s", ans, tot, pct, conf)
	}
}

func TestJetBrainsWeightAndFamilyDedup(t *testing.T) {
	if got := CountryCodeByName("Sweden"); got != "SE" {
		t.Fatalf("CountryCodeByName(Sweden)=%q", got)
	}
	r := &Result{
		Country: "PL",
		Services: []Service{
			{Name: "JetBrains", Status: "ok", Region: "IQ"},
			{Name: "Disney+", Status: "unsupported"},
			{Name: "Disney+ Access", Status: "unsupported"},
			{Name: "Reddit", Status: "blocked"},
			{Name: "Reddit Guest", Status: "blocked"},
		},
	}
	// Expected penalties: -1 (JetBrains) + -6 (Disney+ family once) + -6 (Reddit family once) = -13 -> 87
	if s, notes := Score(r); s != 87 {
		t.Fatalf("expected score 87, got %d (%v)", s, notes)
	}
}

func TestSetProxySanitizesErrorAndValidatesScheme(t *testing.T) {
	defer SetProxy("")
	if err := SetProxy("http://user:topsecret@:bad"); err == nil {
		t.Fatal("expected error for malformed proxy URL")
	} else if strings.Contains(err.Error(), "topsecret") || strings.Contains(err.Error(), "user") {
		t.Fatalf("proxy error leaked credentials: %v", err)
	}
	if err := SetProxy("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
	if err := SetProxy("socks5://127.0.0.1:1080"); err != nil {
		t.Fatalf("valid socks5 proxy rejected: %v", err)
	}
}

func TestMaskCoversAllFields(t *testing.T) {
	r := &Result{
		IPv4:      "203.0.113.65",
		IPv6:      "2001:db8:1234:5678::1",
		RDNS:      "h-203-000-113-065.2001-0db8-1234-5678-0000-0000-0000-0001.example.net",
		Attention: []AttentionItem{{Service: "Test", Detail: "blocked 203.0.113.65 and 2001:DB8:1234:5678::1"}},
		Notes:     []string{"origin 203.0.113.65"},
		DTIH:      &DTIH{Error: "failed for 203.0.113.65"},
		DPI:       &DPI{Probes: []DPIProbe{{Detail: "src 203.0.113.65"}}},
	}
	Mask(r)
	for name, s := range map[string]string{
		"attention": r.Attention[0].Detail,
		"notes":     r.Notes[0],
		"dtih":      r.DTIH.Error,
		"dpi":       r.DPI.Probes[0].Detail,
		"rdns":      r.RDNS,
	} {
		if strings.Contains(s, "113.65") || strings.Contains(s, "065") || strings.Contains(strings.ToLower(s), "5678") {
			t.Errorf("%s leaked IP: %q", name, s)
		}
	}
}

func TestDualStackPenaltiesCoverageAndDNSBL(t *testing.T) {
	if ClassifyAnswer("zen.spamhaus.org", []string{"127.0.0.1"}) != "ignore" {
		t.Fatal("127.0.0.1 must be ignored")
	}
	r := &Result{
		Country:   "DE",
		DualStack: true,
		Geo: []Geo{
			{Source: "ipinfo.io", Country: "DE", CountryV6: "DE"},
			{Source: "ip-api.com", Country: "DE"}, // v6 unqueried -> not counted as failure
		},
		Services: []Service{
			{Name: "Netflix", Status: "ok", Region: "DE", StatusV6: "blocked"},
			{Name: "Google", Status: "ok", Region: "DE", StatusV6: "ok", RegionV6: "RU"},
			{Name: "JetBrains", Status: "ok", Region: "DE", StatusV6: "ok", RegionV6: "RU"}, // stale geo: 0 extra on v6-only
			{Name: "Steam", Status: "ok", Region: "DE", StatusV6: "na"},
		},
	}
	// IPv6-only Netflix block (−3) + IPv6-only Google mismatch (−1) + JetBrains v6 (0) = 96.
	if s, notes := Score(r); s != 96 {
		t.Fatalf("expected light IPv6-only penalties (-3 block, -1 mismatch) -> 96, got %d (%v)", s, notes)
	}
	ans, tot, _, conf := Coverage(r)
	// Geo: ipinfo v4+v6 (2/2) + ip-api v4 only (1/1); Services: Netflix/Google/JetBrains v4+v6 (6/6) + Steam v4 only (1/1) = 10/10.
	if ans != 10 || tot != 10 || conf != "high" {
		t.Fatalf("expected 10/10 high coverage, got %d/%d %s", ans, tot, conf)
	}
	// Real v6 GeoIP error DOES count against coverage.
	r.Geo[1].ErrorV6 = "timeout"
	ans, tot, _, _ = Coverage(r)
	if ans != 10 || tot != 11 {
		t.Fatalf("expected 10/11 when v6 geo timed out, got %d/%d", ans, tot)
	}
	// DNSBL-only fallback with all errors -> 0/10 insufficient (no double-subtraction of refused)
	rDNS := &Result{DNSBL: &DNSBL{Checked: 0, Errors: 10, Refused: []string{"zen.spamhaus.org"}}}
	ans, tot, _, conf = Coverage(rDNS)
	if ans != 0 || tot != 10 || conf != "insufficient" {
		t.Fatalf("expected 0/10 insufficient for failed DNSBL, got %d/%d %s", ans, tot, conf)
	}
}

func TestClassifyGeminiRegionAndUnsupported(t *testing.T) {
	if Alpha3ToAlpha2("POL") != "PL" || Alpha3ToAlpha2("RUS") != "RU" || Alpha3ToAlpha2("SWE") != "SE" {
		t.Fatal("Alpha3ToAlpha2 mismatch")
	}
	okSV := classifyGemini(&resp{Status: 200, URL: "https://gemini.google.com", Body: `\"45617354\":true ["x","",2,1,200,"POL",null]`})
	if okSV.Status != "ok" || okSV.Detail != "available" || okSV.Region != "" {
		t.Fatalf("expected ok/available with empty Region, got %+v", okSV)
	}
	reachSV := classifyGemini(&resp{Status: 200, URL: "https://gemini.google.com", Body: `["x","",2,1,200,"POL",null]`})
	if reachSV.Status != "ok" || reachSV.Detail != "reachable" || reachSV.Region != "" {
		t.Fatalf("expected ok/reachable when only country code present, got %+v", reachSV)
	}
	ruSV := classifyGemini(&resp{Status: 200, URL: "https://gemini.google.com", Body: `["x","",2,1,200,"RUS",null]`})
	if ruSV.Status != "unsupported" || ruSV.Region != "" || !strings.Contains(ruSV.Detail, "RU") {
		t.Fatalf("expected RU unsupported with detail, got %+v", ruSV)
	}
	hkSV := classifyGemini(&resp{Status: 200, URL: "https://gemini.google.com", Body: `["x","",2,1,200,"HKG",null]`})
	if hkSV.Status != "unsupported" || hkSV.Region != "" || !strings.Contains(hkSV.Detail, "HK") {
		t.Fatalf("expected HK unsupported with detail, got %+v", hkSV)
	}
	// HTTP 503 with a valid country code in body must be reported as error, not ok.
	err503 := classifyGemini(&resp{Status: 503, URL: "https://gemini.google.com", Body: `["x","",2,1,200,"POL",null]`})
	if err503.Status != "error" || err503.Detail != "HTTP 503" {
		t.Fatalf("expected HTTP 503 error, got %+v", err503)
	}
	// Explicit unavailability marker must beat a supported country code in HTML.
	explicitNo := classifyGemini(&resp{Status: 200, URL: "https://gemini.google.com", Body: `45631641,null,false ["x","",2,1,200,"POL",null]`})
	if explicitNo.Status != "unsupported" {
		t.Fatalf("expected unsupported on explicit marker, got %+v", explicitNo)
	}
	// HTTP 403/451 must be blocked even if body mentions a country code.
	blk403 := classifyGemini(&resp{Status: 403, URL: "https://gemini.google.com", Body: `["x","",2,1,200,"POL",null]`})
	if blk403.Status != "blocked" || blk403.Detail != "HTTP 403" {
		t.Fatalf("expected HTTP 403 blocked, got %+v", blk403)
	}
}
