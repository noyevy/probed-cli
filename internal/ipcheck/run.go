package ipcheck

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

// Options controls the IP cleanliness & IP Region section.
type Options struct {
	Full     bool   // true for --full and --ip/--region
	DPI      string // auto (only for RU IPs), on, off
	IPVer    string // auto, v4, v6
	Proxy    string // optional HTTP/HTTPS/SOCKS5 proxy URL
	Progress func(string)
}

// Run collects identity, dual-stack geolocation, flags, categorized IP Region probes
// (Platforms, AI, Availability, CDN), DNSBL, Kinetio DTIH, and (optionally) DPI.
func Run(ctx context.Context, o Options) *Result {
	p := o.Progress
	if p == nil {
		p = func(string) {}
	}
	r := &Result{ProxyUsed: SanitizeProxy(o.Proxy)}
	if o.Proxy != "" {
		if err := SetProxy(o.Proxy); err != nil {
			r.Notes = append(r.Notes, err.Error())
			return r
		}
		defer SetProxy("")
	}

	p("public IPv4/IPv6")
	if o.Proxy != "" {
		r.IPv4, r.IPv6 = proxyIP(ctx)
	} else {
		v4, v6 := publicIPs(ctx)
		if o.IPVer != "v6" {
			r.IPv4 = v4
		}
		if o.IPVer != "v4" {
			r.IPv6 = v6
		}
	}
	if r.IPv4 == "" && r.IPv6 == "" {
		r.Notes = append(r.Notes, "no public IP detected (offline?)")
		return r
	}
	if ctx.Err() != nil {
		return r
	}

	// Determine primary and secondary stacks.
	primaryStack := "v4"
	if o.Proxy != "" {
		primaryStack = "proxy"
	} else if r.IPv4 == "" && r.IPv6 != "" {
		primaryStack = "v6"
	}
	dualStack := o.Proxy == "" && r.IPv4 != "" && r.IPv6 != "" && o.IPVer != "v4" && o.IPVer != "v6"
	r.DualStack = dualStack

	if dualStack {
		p("dual-stack IPv4/IPv6 GeoIP, platforms, AI, CDN, DNSBL, DTIH")
	} else {
		p("GeoIP databases, platforms, AI, CDN, DNSBL, DTIH")
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var dtihEntries []dtihEntry
	var dtihErr error
	// Cap concurrent HTTP probes so small/VPN DNS resolvers aren't flooded.
	sem := make(chan struct{}, 16)
	acquire := func() bool {
		select {
		case sem <- struct{}{}:
			return true
		case <-ctx.Done():
			return false
		}
	}
	release := func() { <-sem }

	// DTIH reputation feed
	if o.Proxy == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			dtihEntries, dtihErr = FetchDTIH(withStack(c, primaryStack))
		}()
	}

	// GeoIP databases (dual-stack when IPv6 is present)
	for _, s := range GeoSources {
		if s.full && !o.Full {
			continue
		}
		wg.Add(1)
		go func(s geoSource) {
			defer wg.Done()
			if !acquire() {
				return
			}
			defer release()
			c, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			targetIP := r.IPv4
			if primaryStack == "v6" || targetIP == "" {
				targetIP = r.IPv6
			}
			g := s.fn(withStack(c, primaryStack), targetIP)
			if dualStack {
				c6, cancel6 := context.WithTimeout(ctx, 10*time.Second)
				// Lookup-by-IP APIs (ipinfo.io, ip-api.com, ipquery.io, ifconfig.co, ipapi.is, …)
				// often have no AAAA record on their API host, yet happily look up an IPv6
				// address passed in the URL over primaryStack (IPv4). Only self-IP endpoints
				// (Cloudflare trace) need the IPv6 transport itself.
				stack6 := primaryStack
				if s.selfOnly || r.IPv6 == "" {
					stack6 = "v6"
				}
				g6 := s.fn(withStack(c6, stack6), r.IPv6)
				cancel6()
				if !(g6.Error == "DNS: no such host" && g.Error == "") {
					g.CountryV6 = g6.Country
					g.ErrorV6 = g6.Error
				}
			}
			mu.Lock()
			r.Geo = append(r.Geo, g)
			mu.Unlock()
		}(s)
	}

	// Categorized service probes (Platforms, AI, Availability, CDN) — dual-stack in parallel!
	for _, s := range ServiceProbes {
		if s.full && !o.Full {
			continue
		}
		wg.Add(1)
		go func(s serviceProbe) {
			defer wg.Done()
			if !acquire() {
				return
			}
			defer release()
			var sv, sv6 Service
			var swg sync.WaitGroup
			swg.Add(1)
			go func() {
				defer swg.Done()
				c, cancel := context.WithTimeout(ctx, 14*time.Second)
				defer cancel()
				sv = s.fn(withStack(c, primaryStack))
			}()
			if dualStack {
				swg.Add(1)
				go func() {
					defer swg.Done()
					c6, cancel6 := context.WithTimeout(ctx, 12*time.Second)
					defer cancel6()
					sv6 = s.fn(withStack(c6, "v6"))
				}()
			}
			swg.Wait()
			sv.Name = s.name
			sv.Group = s.group
			if dualStack {
				// Domains without AAAA records (IPv4-only services) return "DNS: no such host"
				// over tcp6 while succeeding over IPv4 — mark them "na" instead of a scary error.
				if sv6.Status == "error" && sv.Status != "error" && sv6.Detail == "DNS: no such host" {
					sv.StatusV6 = "na"
				} else {
					sv.StatusV6 = sv6.Status
					sv.RegionV6 = sv6.Region
					sv.DetailV6 = sv6.Detail
					sv.EdgeV6 = sv6.Edge
					sv.MsV6 = sv6.Ms
				}
			}
			mu.Lock()
			r.Services = append(r.Services, sv)
			mu.Unlock()
		}(s)
	}

	// rDNS + DNSBL
	if r.IPv4 != "" && o.Proxy == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if names, err := net.DefaultResolver.LookupAddr(c, r.IPv4); err == nil && len(names) > 0 {
				mu.Lock()
				r.RDNS = strings.TrimSuffix(names[0], ".")
				mu.Unlock()
			}
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := CheckDNSBL(ctx, r.IPv4, o.Full)
			mu.Lock()
			r.DNSBL = b
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.SliceStable(r.Geo, func(i, j int) bool { return geoOrder(r.Geo[i].Source) < geoOrder(r.Geo[j].Source) })
	sort.SliceStable(r.Services, func(i, j int) bool { return svcOrder(r.Services[i].Name) < svcOrder(r.Services[j].Name) })
	Aggregate(r)

	if o.Proxy == "" {
		if dtihErr != nil {
			r.DTIH = &DTIH{ASN: r.ASN, Error: shortErr(dtihErr)}
		} else if len(dtihEntries) > 0 {
			var asnPfx []netip.Prefix
			if r.ASN > 0 && ctx.Err() == nil {
				c, cancel := context.WithTimeout(ctx, 6*time.Second)
				asnPfx, _ = FetchASNPrefixes(withStack(c, primaryStack), r.ASN)
				cancel()
			}
			r.DTIH = EvaluateDTIH(dtihEntries, r.IPv4, r.IPv6, r.ASN, asnPfx)
		}
	}

	// DPI: auto = only when the IP is Russian (where TSPU is relevant).
	reason := ""
	switch o.DPI {
	case "on":
		reason = "forced (--dpi)"
	case "off":
	default:
		if r.Country == "RU" && o.Proxy == "" {
			reason = "auto: RU IP"
		}
	}
	if reason != "" && ctx.Err() == nil {
		p("DPI / censorship probes")
		r.DPI = RunDPI(withStack(ctx, primaryStack), reason, o.Full)
	}

	r.Score, r.Notes = Score(r)
	if r.DPI != nil && r.DPI.Verdict != "none" {
		r.Notes = append(r.Notes, fmt.Sprintf("DPI: %s (%d/%d probes)", r.DPI.Verdict, r.DPI.Blocked, r.DPI.Total))
	}
	return r
}

// Aggregate derives ASN/org, consensus country, GeoIP agreement, platform consensus,
// risk flags, and Attention items across IPv4 and IPv6.
func Aggregate(r *Result) {
	asns := map[int]int{}
	orgs := map[int]string{}
	votes := map[string]int{}
	for _, g := range r.Geo {
		if g.Error != "" {
			continue
		}
		if g.ASN > 0 {
			asns[g.ASN]++
			if orgs[g.ASN] == "" && g.Org != "" {
				orgs[g.ASN] = g.Org
			}
		}
		yes := func(b *bool, f string) {
			if b != nil && *b {
				votes[f]++
			}
		}
		yes(g.Hosting, "hosting")
		yes(g.Proxy, "proxy")
		yes(g.VPN, "vpn")
		yes(g.Tor, "tor")
		yes(g.Abuser, "abuser")
		if g.Type == "hosting" || g.Type == "datacenter" {
			votes["hosting"]++
		}
	}
	best := 0
	for a, n := range asns {
		if n > asns[best] || (n == asns[best] && a < best) {
			best = a
		}
	}
	if best > 0 {
		r.ASN, r.Org = best, orgs[best]
	}

	r.Country, r.Countries, r.Mismatch = Consensus(r.Geo)
	if r.Country != "" {
		r.CountryName = CountryName(r.Country)
	}

	// Count GeoIP agreement against consensus
	agree, total := 0, 0
	for _, g := range r.Geo {
		if g.Error == "" && g.Country != "" {
			total++
			if strings.EqualFold(g.Country, r.Country) {
				agree++
			}
		}
	}
	r.GeoAgreement, r.GeoTotal = agree, total

	// Platform consensus
	pm := map[string]int{}
	for _, sv := range r.Services {
		if sv.Group == GroupPlatforms && sv.Status == "ok" && len(sv.Region) == 2 {
			pm[strings.ToUpper(sv.Region)]++
		}
	}
	pBest, pMax := "", 0
	pKeys := make([]string, 0, len(pm))
	for k := range pm {
		pKeys = append(pKeys, k)
	}
	sort.Strings(pKeys)
	for _, k := range pKeys {
		if pm[k] > pMax {
			pBest, pMax = k, pm[k]
		}
	}
	r.PlatformConsensus = pBest
	if r.Country == "" && pBest != "" {
		r.Country = pBest
		r.CountryName = CountryName(pBest)
	}

	r.Hosting = votes["hosting"] > 0
	r.Flags = nil
	for _, f := range []string{"proxy", "vpn", "tor", "abuser"} {
		need := 1
		if f == "proxy" || f == "vpn" {
			need = 2
		}
		if votes[f] >= need {
			r.Flags = append(r.Flags, f)
		}
	}

	r.Attention = collectAttention(r)
	r.ChecksAnswered, r.ChecksTotal, r.CoveragePct, r.Confidence = Coverage(r)
}

func collectAttention(r *Result) []AttentionItem {
	var out []AttentionItem
	ref := r.Country
	for _, sv := range r.Services {
		checkOne := func(status, region, detail, ver string) *AttentionItem {
			switch status {
			case "blocked", "unsupported", "captcha":
				d := detail
				if d == "" {
					d = status
				}
				return &AttentionItem{Service: sv.Name, Group: sv.Group, IPVersion: ver, Kind: status, Detail: d}
			case "ok":
				if ref != "" && len(region) == 2 && !strings.EqualFold(region, ref) {
					return &AttentionItem{
						Service:   sv.Name,
						Group:     sv.Group,
						IPVersion: ver,
						Kind:      "mismatch",
						Detail:    fmt.Sprintf("sees %s (%s) instead of %s", region, CountryName(region), ref),
					}
				}
			}
			return nil
		}

		v4Ver := "v4"
		if r.ProxyUsed != "" {
			v4Ver = "proxy"
		} else if r.IPv4 == "" && r.IPv6 != "" {
			v4Ver = "v6"
		}
		a4 := checkOne(sv.Status, sv.Region, sv.Detail, v4Ver)
		var a6 *AttentionItem
		if r.DualStack && sv.StatusV6 != "" {
			a6 = checkOne(sv.StatusV6, sv.RegionV6, sv.DetailV6, "v6")
		}
		if a4 != nil && a6 != nil && a4.Kind == a6.Kind && a4.Detail == a6.Detail {
			a4.IPVersion = "both"
			out = append(out, *a4)
		} else {
			if a4 != nil {
				out = append(out, *a4)
			}
			if a6 != nil {
				out = append(out, *a6)
			}
		}
	}
	return out
}

func geoOrder(s string) int {
	for i, g := range GeoSources {
		if g.name == s {
			return i
		}
	}
	return 99
}

func svcOrder(s string) int {
	for i, g := range ServiceProbes {
		if g.name == s {
			return i
		}
	}
	return 99
}

func proxyIP(ctx context.Context) (v4, v6 string) {
	c, cancel := context.WithTimeout(withStack(ctx, "proxy"), 8*time.Second)
	defer cancel()
	for _, u := range []string{"https://www.cloudflare.com/cdn-cgi/trace", "https://api64.ipify.org"} {
		if r, err := fetch(c, u, reqOpt{}); err == nil && r.Status == 200 {
			ip := strings.TrimSpace(r.Body)
			if strings.Contains(u, "trace") {
				ip = ParseTrace(r.Body)["ip"]
			}
			if parsed := net.ParseIP(ip); parsed != nil {
				if parsed.To4() != nil {
					return ip, ""
				}
				return "", ip
			}
		}
	}
	return "", ""
}

// publicIPs asks Cloudflare's trace endpoint over IPv4 and IPv6 separately.
func publicIPs(ctx context.Context) (v4, v6 string) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		c, cancel := context.WithTimeout(withStack(ctx, "v4"), 8*time.Second)
		defer cancel()
		for _, u := range []string{"https://1.1.1.1/cdn-cgi/trace", "https://www.cloudflare.com/cdn-cgi/trace"} {
			if r, err := fetch(c, u, reqOpt{}); err == nil && r.Status == 200 {
				if ip := ParseTrace(r.Body)["ip"]; net.ParseIP(ip) != nil {
					v4 = ip
					return
				}
			}
		}
		if r, err := fetch(c, "https://api.ipify.org", reqOpt{}); err == nil {
			if ip := strings.TrimSpace(r.Body); net.ParseIP(ip) != nil {
				v4 = ip
			}
		}
	}()
	go func() {
		defer wg.Done()
		c, cancel := context.WithTimeout(withStack(ctx, "v6"), 5*time.Second)
		defer cancel()
		if r, err := fetch(c, "https://[2606:4700:4700::1111]/cdn-cgi/trace", reqOpt{v6: true}); err == nil && r.Status == 200 {
			if ip := ParseTrace(r.Body)["ip"]; net.ParseIP(ip) != nil && net.ParseIP(ip).To4() == nil {
				v6 = ip
			}
		}
	}()
	wg.Wait()
	return
}
