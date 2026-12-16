package ipcheck

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// Consensus returns the most frequent country and whether databases disagree.
func Consensus(geo []Geo) (string, map[string]int, bool) {
	m := map[string]int{}
	for _, g := range geo {
		if g.Error == "" && g.Country != "" {
			m[strings.ToUpper(g.Country)]++
		}
	}
	best, bn := "", 0
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if m[k] > bn {
			best, bn = k, m[k]
		}
	}
	return best, m, len(m) > 1
}

// Penalty is one deduction from the 100-point cleanliness score.
type Penalty struct {
	Points int    `json:"points"`
	Text   string `json:"text"`
}

// Penalties lists every deduction from 100 with a human explanation.
func Penalties(r *Result) []Penalty {
	var ps []Penalty
	add := func(pts int, f string, a ...any) { ps = append(ps, Penalty{pts, fmt.Sprintf(f, a...)}) }
	if r.DNSBL != nil {
		major, minor := 0, 0
		var zs []string
		for _, h := range r.DNSBL.Listed {
			if h.Major {
				major++
			} else {
				minor++
			}
			zs = append(zs, h.Zone)
		}
		pen := major*25 + minor*8
		if pen > 50 {
			pen = 50
		}
		if major+minor > 0 {
			add(pen, "listed in %d DNSBL (%d major): %s", major+minor, major, strings.Join(zs, ", "))
		}
	}
	if d := r.DTIH; d != nil && d.Error == "" {
		if d.Listed {
			if len(d.AttackTypes) > 0 {
				add(25, "listed in Kinetio DTIH (%s)", strings.Join(d.AttackTypes, ", "))
			} else {
				add(25, "listed in Kinetio DTIH")
			}
		} else if d.Subnet24Hits >= 3 {
			add(5, "noisy /24 in Kinetio DTIH (%d entries)", d.Subnet24Hits)
		}
	}
	flags := map[string]bool{}
	for _, f := range r.Flags {
		flags[f] = true
	}
	if flags["tor"] {
		add(30, "Tor exit")
	}
	if flags["abuser"] {
		add(15, "abuse reports")
	}
	if flags["proxy"] || flags["vpn"] {
		add(10, "marked as proxy/VPN")
	}
	if r.Mismatch {
		add(10, "geo databases disagree (%s)", countries(r.Countries))
	}
	pen, penV6Only := 0, 0
	var bad []string
	seenFamily := map[string]bool{}
	for _, sv := range r.Services {
		v4Bad := sv.Status == "blocked" || sv.Status == "unsupported" || sv.Status == "captcha"
		v6Bad := r.DualStack && (sv.StatusV6 == "blocked" || sv.StatusV6 == "unsupported" || sv.StatusV6 == "captcha")
		if v4Bad || v6Bad {
			fam := serviceFamily(sv.Name)
			if !seenFamily[fam] {
				seenFamily[fam] = true
				if v4Bad {
					pen += 6
				} else if penV6Only < 12 {
					// On dual-stack hosts, IPv6-only blocks carry half weight (capped at 12)
					// so a clean IPv4 isn't over-penalized while dirty IPv6 still affects the score.
					addPts := 3
					if penV6Only+addPts > 12 {
						addPts = 12 - penV6Only
					}
					pen += addPts
					penV6Only += addPts
				}
			}
			if v4Bad {
				bad = append(bad, sv.Name+" ("+sv.Status+")")
			} else {
				bad = append(bad, sv.Name+" [v6] ("+sv.StatusV6+")")
			}
		}
	}
	if pen > 30 {
		pen = 30
	}
	if len(bad) > 0 {
		add(pen, "restricted: %s", strings.Join(bad, ", "))
	}
	offPts, offV6Pts := 0, 0
	var off []string
	for _, sv := range r.Services {
		v4Off := sv.Status == "ok" && len(sv.Region) == 2 && r.Country != "" && !strings.EqualFold(sv.Region, r.Country)
		v6Off := r.DualStack && sv.StatusV6 == "ok" && len(sv.RegionV6) == 2 && r.Country != "" && !strings.EqualFold(sv.RegionV6, r.Country)
		if v4Off {
			offPts += RegionMismatchWeight(sv.Name)
			off = append(off, sv.Name+" → "+strings.ToUpper(sv.Region))
		} else if v6Off {
			w := 1
			if RegionMismatchWeight(sv.Name) <= 1 {
				w = 0 // stale-geo services like JetBrains don't deduct extra on IPv6-only mismatch
			}
			if w > 0 && offV6Pts < 4 {
				offPts += w
				offV6Pts += w
				off = append(off, sv.Name+" [v6] → "+strings.ToUpper(sv.RegionV6))
			}
		}
	}
	if len(off) > 0 && offPts > 0 {
		add(offPts, "%d service(s) see another region: %s", len(off), strings.Join(off, ", "))
	}
	if r.Hosting {
		add(5, "hosting / datacenter IP")
	}
	return ps
}

// RegionMismatchWeight returns the score penalty for a service reporting a different
// country than the GeoIP consensus. Services known to ship stale geo databases
// (such as JetBrains) carry lower weight so they don't over-penalize clean IPs.
func RegionMismatchWeight(name string) int {
	switch name {
	case "JetBrains":
		return 1
	default:
		return 3
	}
}

func serviceFamily(name string) string {
	low := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.HasPrefix(low, "disney+"):
		return "disney+"
	case strings.HasPrefix(low, "reddit"):
		return "reddit"
	case strings.HasPrefix(low, "spotify"):
		return "spotify"
	default:
		return low
	}
}

func countries(m map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var xs []kv
	for k, v := range m {
		xs = append(xs, kv{k, v})
	}
	sort.Slice(xs, func(i, j int) bool {
		if xs[i].v != xs[j].v {
			return xs[i].v > xs[j].v
		}
		return xs[i].k < xs[j].k
	})
	var out []string
	for _, x := range xs {
		out = append(out, fmt.Sprintf("%s×%d", x.k, x.v))
	}
	return strings.Join(out, " ")
}

// Coverage reports how many GeoIP and service checks returned a usable answer
// (anything other than timeout/network error) vs total attempted.
// Confidence is "high" (≥70%), "partial" (30–69%), or "insufficient" (<30% or 0).
func Coverage(r *Result) (answered, total int, pct float64, confidence string) {
	if r == nil {
		return 0, 0, 0, "insufficient"
	}
	for _, g := range r.Geo {
		total++
		if g.Error == "" && g.Country != "" {
			answered++
		}
		if r.DualStack && (g.CountryV6 != "" || g.ErrorV6 != "") {
			total++
			if g.ErrorV6 == "" && g.CountryV6 != "" {
				answered++
			}
		}
	}
	for _, sv := range r.Services {
		total++
		if sv.Status != "" && sv.Status != "error" {
			answered++
		}
		if r.DualStack && sv.StatusV6 != "" && sv.StatusV6 != "na" {
			total++
			if sv.StatusV6 != "error" {
				answered++
			}
		}
	}
	if total == 0 && r.DNSBL != nil && (r.DNSBL.Checked > 0 || r.DNSBL.Errors > 0) {
		total = r.DNSBL.Checked + r.DNSBL.Errors
		answered = r.DNSBL.Checked
	}
	if total == 0 || answered == 0 {
		return answered, total, 0, "insufficient"
	}
	pct = float64(answered) / float64(total) * 100
	pct = float64(int64(pct*10+0.5)) / 10
	switch {
	case pct < 30:
		return answered, total, pct, "insufficient"
	case pct < 70:
		return answered, total, pct, "partial"
	default:
		return answered, total, pct, "high"
	}
}

// Score computes the 0..100 cleanliness score and human notes.
func Score(r *Result) (int, []string) {
	s := 100
	var notes []string
	for _, p := range Penalties(r) {
		s -= p.Points
		notes = append(notes, p.Text)
	}
	if s < 0 {
		s = 0
	}
	return s, notes
}

// Mask hides the host part of the public IPs everywhere in the result
// (/24 for IPv4, /48 for IPv6).
func Mask(r *Result) {
	if r == nil {
		return
	}
	m4 := MaskIP(r.IPv4)
	m6 := MaskIP(r.IPv6)
	var v6Forms []string
	if r.IPv6 != "" && m6 != r.IPv6 {
		v6Forms = append(v6Forms, r.IPv6)
		if a6, err := netip.ParseAddr(strings.TrimSpace(r.IPv6)); err == nil {
			a6 = a6.Unmap()
			if canon := a6.String(); canon != r.IPv6 {
				v6Forms = append(v6Forms, canon)
			}
			if expanded := a6.StringExpanded(); expanded != r.IPv6 {
				v6Forms = append(v6Forms, expanded)
			}
		}
	}
	rep := func(s string) string {
		if r.IPv4 != "" && m4 != r.IPv4 {
			s = strings.ReplaceAll(s, r.IPv4, m4)
		}
		for _, f := range v6Forms {
			s = replaceAllFold(s, f, m6)
		}
		return s
	}
	for i := range r.Geo {
		if r.Geo[i].IP != "" {
			if _, err := netip.ParseAddr(strings.TrimSpace(r.Geo[i].IP)); err == nil {
				r.Geo[i].IP = MaskIP(r.Geo[i].IP)
			} else {
				r.Geo[i].IP = rep(r.Geo[i].IP)
			}
		}
		r.Geo[i].Error = rep(r.Geo[i].Error)
		r.Geo[i].ErrorV6 = rep(r.Geo[i].ErrorV6)
	}
	for i := range r.Services {
		r.Services[i].Detail = rep(r.Services[i].Detail)
		r.Services[i].DetailV6 = rep(r.Services[i].DetailV6)
		r.Services[i].Edge = rep(r.Services[i].Edge)
		r.Services[i].EdgeV6 = rep(r.Services[i].EdgeV6)
	}
	for i := range r.Attention {
		r.Attention[i].Detail = rep(r.Attention[i].Detail)
	}
	for i := range r.Notes {
		r.Notes[i] = rep(r.Notes[i])
	}
	if r.DTIH != nil {
		r.DTIH.Error = rep(r.DTIH.Error)
		r.DTIH.MatchNetwork = maskNetwork(r.DTIH.MatchNetwork, rep)
		if r.DTIH.Subnet24 != "" {
			r.DTIH.Subnet24 = maskNetwork(r.DTIH.Subnet24, rep)
		}
		for i := range r.DTIH.ASNSample {
			r.DTIH.ASNSample[i] = maskNetwork(r.DTIH.ASNSample[i], rep)
		}
	}
	if r.DPI != nil {
		for i := range r.DPI.Probes {
			r.DPI.Probes[i].Detail = rep(r.DPI.Probes[i].Detail)
			r.DPI.Probes[i].Target = rep(r.DPI.Probes[i].Target)
		}
	}
	if r.ProxyUsed != "" {
		r.ProxyUsed = rep(SanitizeProxy(r.ProxyUsed))
	}
	if r.RDNS != "" {
		r.RDNS = maskRDNS(r.RDNS, r.IPv4, r.IPv6)
	}
	r.IPv4, r.IPv6 = m4, m6
}

// MaskIP masks an IPv4 address to /24 and an IPv6 address to /48.
func MaskIP(s string) string {
	addr, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return s
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return netip.PrefixFrom(addr, 24).Masked().String()
	}
	return netip.PrefixFrom(addr, 48).Masked().String()
}

func maskNetwork(s string, rep func(string) string) string {
	tr := strings.TrimSpace(s)
	if tr == "" {
		return s
	}
	if _, err := netip.ParseAddr(tr); err == nil {
		return MaskIP(tr)
	}
	if p, err := netip.ParsePrefix(tr); err == nil {
		a := p.Addr().Unmap()
		if a.Is4() && p.Bits() > 24 {
			return netip.PrefixFrom(a, 24).Masked().String()
		}
		if a.Is6() && p.Bits() > 48 {
			return netip.PrefixFrom(a, 48).Masked().String()
		}
		return p.Masked().String()
	}
	return rep(s)
}

// replaceAllFold replaces all case-insensitive occurrences of old in s with repl.
func replaceAllFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	lowS := strings.ToLower(s)
	lowOld := strings.ToLower(old)
	if !strings.Contains(lowS, lowOld) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; ; {
		j := strings.Index(lowS[i:], lowOld)
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+j])
		b.WriteString(repl)
		i += j + len(old)
	}
	return b.String()
}

// maskRDNS redacts the host part of IPv4/IPv6 if it appears inside the PTR hostname
// (e.g. ip-203-0-113-65.example.com -> ip-203-0-113-*.example.com).
func maskRDNS(rdns, ipv4, ipv6 string) string {
	out := rdns
	if addr, err := netip.ParseAddr(strings.TrimSpace(ipv4)); err == nil {
		addr = addr.Unmap()
		if addr.Is4() {
			b := addr.As4()
			for _, sep := range []string{".", "-", "_"} {
				fwd := fmt.Sprintf("%d%s%d%s%d%s%d", b[0], sep, b[1], sep, b[2], sep, b[3])
				fwdMask := fmt.Sprintf("%d%s%d%s%d%s*", b[0], sep, b[1], sep, b[2], sep)
				out = strings.ReplaceAll(out, fwd, fwdMask)

				fwdPad := fmt.Sprintf("%03d%s%03d%s%03d%s%03d", b[0], sep, b[1], sep, b[2], sep, b[3])
				fwdPadMask := fmt.Sprintf("%03d%s%03d%s%03d%s*", b[0], sep, b[1], sep, b[2], sep)
				out = strings.ReplaceAll(out, fwdPad, fwdPadMask)

				rev := fmt.Sprintf("%d%s%d%s%d%s%d", b[3], sep, b[2], sep, b[1], sep, b[0])
				revMask := fmt.Sprintf("*%s%d%s%d%s%d", sep, b[2], sep, b[1], sep, b[0])
				out = strings.ReplaceAll(out, rev, revMask)
			}
			hexFull := fmt.Sprintf("%02x%02x%02x%02x", b[0], b[1], b[2], b[3])
			hexMask := fmt.Sprintf("%02x%02x%02x**", b[0], b[1], b[2])
			out = replaceAllFold(out, hexFull, hexMask)
		}
	}
	if addr6, err := netip.ParseAddr(strings.TrimSpace(ipv6)); err == nil {
		addr6 = addr6.Unmap()
		if addr6.Is6() {
			exp := addr6.StringExpanded() // 8 colon-separated 4-hex groups
			groups := strings.Split(exp, ":")
			for _, sep := range []string{"-", "_"} {
				full := strings.Join(groups, sep)
				masked := strings.Join(groups[:3], sep) + sep + "*"
				out = replaceAllFold(out, full, masked)
			}
			hex32 := strings.Join(groups, "")
			out = replaceAllFold(out, hex32, hex32[:12]+"*")
		}
	}
	return out
}
