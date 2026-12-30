package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/noyevy/probed-cli/internal/cpubench"
	"github.com/noyevy/probed-cli/internal/disk"
	"github.com/noyevy/probed-cli/internal/ipcheck"
	"github.com/noyevy/probed-cli/internal/long"
	"github.com/noyevy/probed-cli/internal/membench"
	"github.com/noyevy/probed-cli/internal/netbench"
	"github.com/noyevy/probed-cli/internal/sysinfo"
	"github.com/noyevy/probed-cli/internal/ui"
	"github.com/muesli/termenv"
)

func hasReason(b Badge, sub string) bool {
	for _, r := range b.Reasons {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

func TestAreaReasons(t *testing.T) {
	c := GradeCPU(&cpubench.Result{Threads: 4, Scaling: 78, StealAvg: 0.2, StealMax: 1.0})
	if c.Grade != "B" || !hasReason(c, "multi-core scaling 78%") || !hasReason(c, "≥85%") || hasReason(c, "steal") {
		t.Fatalf("cpu %+v", c)
	}
	c = GradeCPU(&cpubench.Result{Threads: 1, StealAvg: 0.3, StealMax: 1.0})
	if c.Grade != "A" || len(c.Reasons) != 0 {
		t.Fatalf("cpu low avg small peak %+v", c)
	}
	c = GradeCPU(&cpubench.Result{Threads: 1, StealAvg: 0.2, StealMax: 6.5})
	if c.Grade != "B" || !hasReason(c, "steal peak 6.5% (<5% for A)") {
		t.Fatalf("cpu high peak %+v", c)
	}
	c = GradeCPU(&cpubench.Result{Threads: 1, StealAvg: 1.4, StealMax: 2.0, Sustained: &cpubench.Sustained{Seconds: 60, DropPct: 7}})
	if c.Grade != "B" || !hasReason(c, "steal avg 1.4% (<1% for A)") || !hasReason(c, "sustained drop 7%") {
		t.Fatalf("cpu %+v", c)
	}
	d := GradeDisk(&disk.Result{Direct: true, RandRead: &disk.Phase{IOPS: 18200}, RandWrite: &disk.Phase{IOPS: 9000}, SeqWrite: &disk.Phase{MBps: 80}})
	if d.Grade != "D" || !hasReason(d, "→ D") {
		t.Fatalf("disk grade %+v", d)
	}
	df := GradeDisk(&disk.Result{Direct: true, RandRead: &disk.Phase{IOPS: 60000}, RandWrite: &disk.Phase{IOPS: 40000}, SeqWrite: &disk.Phase{MBps: 30}})
	if df.Grade != "F" || !hasReason(df, "→ F") {
		t.Fatalf("disk slow seq grade %+v", df)
	}
	for _, want := range []string{"4K rand read 18.2k IOPS (<50k for A)", "4K rand write 9.0k IOPS (<30k for A)", "seq write 80 MB/s"} {
		if !hasReason(d, want) {
			t.Fatalf("disk: no %q in %v", want, d.Reasons)
		}
	}
	n := GradeNet(&netbench.Result{BestDL: 420, BloatGrade: "C", BloatMs: 120,
		Pings: []netbench.Ping{{City: "Paris", Recv: 9, LossPct: 10}}})
	for _, want := range []string{"download 420 Mbps (<900 Mbps for A)", "bufferbloat +120 ms", "worst 10.0% (Paris)"} {
		if !hasReason(n, want) {
			t.Fatalf("net: no %q in %v", want, n.Reasons)
		}
	}
	l := GradeLong(&long.Result{StealMax: 2.5, CPUCV: 6, Targets: []long.TargetSummary{{City: "Riga", LossPct: 1.5}}})
	if l.Grade != "C" || !hasReason(l, "steal max 2.5%") || !hasReason(l, "cpu cv 6.0%") || !hasReason(l, "1.50% to Riga") {
		t.Fatalf("long %+v", l)
	}
	if a := GradeCPU(&cpubench.Result{Threads: 4, Scaling: 95}); a.Grade != "A" || len(a.Reasons) != 0 {
		t.Fatalf("clean cpu %+v", a)
	}
}

// Old reports stored notes without points; GradeIP recomputes the deductions.
func TestGradeIPPenalties(t *testing.T) {
	ip := &ipcheck.Result{Country: "PL", Hosting: true, Score: 57, Notes: []string{"geo databases disagree"},
		Mismatch: true, Countries: map[string]int{"PL": 7, "IQ": 1}, Geo: []ipcheck.Geo{{Country: "PL"}},
		Services: []ipcheck.Service{{Name: "JetBrains", Status: "ok", Region: "IQ"}},
		DNSBL:    &ipcheck.DNSBL{Checked: 23, Listed: []ipcheck.DNSBLHit{{Zone: "b.barracudacentral.org", Major: true}}}}
	b := GradeIP(ip)
	if b.Grade != "D" || !strings.HasPrefix(b.Reasons[0], "−25 listed in 1 DNSBL") || !hasReason(b, "−5 hosting") ||
		!hasReason(b, "−10 geo databases disagree (PL×7 IQ×1)") || !hasReason(b, "JetBrains → IQ") || !hasReason(b, "score 59/100") {
		t.Fatalf("ip %+v", b)
	}
}

func TestExplainCap(t *testing.T) {
	bs := []Badge{{Area: "CPU", Grade: "A"}, {Area: "Disk", Grade: "A"}, {Area: "Net", Grade: "A"}, {Area: "IP", Grade: "F", Reasons: []string{"−30 Tor exit"}}}
	e := Explain(bs)
	if e.Grade != "C" || !strings.Contains(e.Formula, "mean(CPU A, Disk A, Net A, IP F) = 4.00 → B → capped at C (worst+2)") {
		t.Fatalf("%+v", e)
	}
	if len(e.Reasons) < 2 || !strings.HasPrefix(e.Reasons[0], "capped at C by IP (F)") || !strings.Contains(e.Reasons[1], "IP F: −30 Tor exit") {
		t.Fatalf("%+v", e.Reasons)
	}
	if e := Explain([]Badge{{Area: "CPU", Grade: "A"}, {Area: "Disk", Grade: "A"}}); e.Grade != "A" || len(e.Reasons) != 0 {
		t.Fatalf("%+v", e)
	}
}

func TestFinalFooterAndVerbose(t *testing.T) {
	defer ui.Setup(ui.Resolved{})
	ui.Setup(ui.Resolved{Fancy: true, Profile: termenv.Ascii})
	r := fixture()
	out := r.Final(96, []string{"save it: --json result.json"}, false)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	bottom := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "╰") {
			bottom = i
		}
	}
	if bottom < 0 || bottom+2 >= len(lines)+1 || !strings.HasPrefix(lines[bottom+1], "  probed-cli v1.0.0 · long") ||
		!strings.Contains(lines[bottom+2], "→ save it") {
		t.Fatalf("footer not under the card:\n%s", out)
	}
	box := strings.Join(lines[:bottom+1], "\n")
	if strings.Contains(box, "probed-cli v1.0.0") || !strings.Contains(box, "↳ steal avg 4.2%") || !strings.Contains(box, "Overall") {
		t.Fatalf("card:\n%s", box)
	}
	if strings.Contains(box, "mean(") || strings.Contains(box, "A: steal avg <1%") {
		t.Fatalf("breakdown without -v:\n%s", box)
	}
	v := r.Final(96, nil, true)
	for _, want := range []string{"mean(CPU", "A: steal avg <1%", "at most worst+2"} {
		if !strings.Contains(v, want) {
			t.Fatalf("verbose: no %q\n%s", want, v)
		}
	}
	for _, l := range strings.Split(v, "\n") {
		if ui.VisibleLen(l) > 96 {
			t.Fatalf("too wide %d: %q", ui.VisibleLen(l), l)
		}
	}
}

func TestGradeIPInsufficientAndIPOnlyVerdict(t *testing.T) {
	// Failed GeoIP + errored service must NOT receive A 100/100 or "honest resources".
	r := &Report{
		Profile: "ip",
		IP: &ipcheck.Result{
			Geo:      []ipcheck.Geo{{Source: "ipinfo.io", Error: "timeout"}},
			Services: []ipcheck.Service{{Name: "Google", Status: "error", Detail: "timeout"}},
			Score:    100,
		},
	}
	r.Grade()
	if len(r.Verdict) != 1 || r.Verdict[0].Grade != "?" {
		t.Fatalf("expected IP grade ? on failed checks, got %+v", r.Verdict)
	}
	if r.Overall == nil || r.Overall.Grade != "?" || strings.Contains(r.Overall.Verdict, "honest resources") {
		t.Fatalf("unexpected overall verdict for failed IP checks: %+v", r.Overall)
	}

	// Healthy IP-only report uses IP-specific verdict text, not server resources text.
	rOK := &Report{
		Profile: "ip",
		IP: &ipcheck.Result{
			Country:  "DE",
			Geo:      []ipcheck.Geo{{Source: "ipinfo.io", Country: "DE"}},
			Services: []ipcheck.Service{{Name: "Google", Status: "ok", Region: "DE"}},
			Score:    100,
		},
	}
	rOK.Grade()
	if rOK.Overall == nil || rOK.Overall.Grade != "A" || strings.Contains(rOK.Overall.Verdict, "honest resources") || !strings.Contains(rOK.Overall.Verdict, "Clean IP") {
		t.Fatalf("expected IP-specific verdict text, got %+v", rOK.Overall)
	}

	// Partial coverage (50%) caps grade at C even with 0 penalties.
	rPart := &Report{
		Profile: "ip",
		IP: &ipcheck.Result{
			Country:  "DE",
			Geo:      []ipcheck.Geo{{Source: "a", Country: "DE"}, {Source: "b", Error: "timeout"}},
			Services: []ipcheck.Service{{Name: "Google", Status: "ok", Region: "DE"}, {Name: "YouTube", Status: "error"}},
			Score:    100,
		},
	}
	rPart.Grade()
	if rPart.Verdict[0].Grade != "C" || !hasReason(rPart.Verdict[0], "partial coverage") {
		t.Fatalf("expected partial coverage cap at C, got %+v", rPart.Verdict[0])
	}
}

func TestSummaryReasonsJSON(t *testing.T) {
	r := fixture()
	b, _ := json.Marshal(r.Overall)
	if r.Overall.Grade == "A" || !strings.Contains(string(b), `"reasons":[`) || !strings.Contains(string(b), `"formula":"mean(`) {
		t.Fatalf("%s", b)
	}
}

func TestBareMetalSMTGrading(t *testing.T) {
	bmSMT := &sysinfo.Info{Virt: "bare metal", Cores: 28, Threads: 56}
	bmNoSMT := &sysinfo.Info{Virt: "bare metal", Cores: 8, Threads: 8}
	vpsHT := &sysinfo.Info{Virt: "KVM", Cores: 2, Threads: 4}
	vpsFlat := &sysinfo.Info{Virt: "KVM", Cores: 4, Threads: 4}

	// Bare metal with SMT: 64% scaling across 56 logical threads is healthy -> A.
	if b := GradeCPUFor(&cpubench.Result{Threads: 56, Scaling: 64, StealAvg: 0, StealMax: 0}, bmSMT); b.Grade != "A" || len(b.Reasons) != 0 {
		t.Fatalf("expected bare-metal SMT 64%% -> A, got %+v", b)
	}
	if b := GradeCPUFor(&cpubench.Result{Threads: 56, Scaling: 52}, bmSMT); b.Grade != "B" || !hasReason(b, "SMT multi-core scaling 52%") || !hasReason(b, "≥58%") {
		t.Fatalf("expected bare-metal SMT 52%% -> B, got %+v", b)
	}
	if b := GradeCPUFor(&cpubench.Result{Threads: 56, Scaling: 40}, bmSMT); b.Grade != "C" {
		t.Fatalf("expected bare-metal SMT 40%% -> C, got %+v", b)
	}
	if b := GradeCPUFor(&cpubench.Result{Threads: 56, Scaling: 30}, bmSMT); b.Grade != "D" {
		t.Fatalf("expected bare-metal SMT 30%% -> D, got %+v", b)
	}

	// VPS (even with Threads > Cores) and non-SMT bare metal keep strict 85/70/50 thresholds.
	for _, sys := range []*sysinfo.Info{vpsHT, vpsFlat, bmNoSMT, nil} {
		b := GradeCPUFor(&cpubench.Result{Threads: 4, Scaling: 64}, sys)
		if b.Grade != "C" || !hasReason(b, "≥85%") || hasReason(b, "SMT") {
			t.Fatalf("expected strict C for sys=%+v, got %+v", sys, b)
		}
	}

	// Highlights must not flag 64% bare-metal SMT as weak scaling, while KVM 64% still is.
	rBM := &Report{System: bmSMT, CPU: &cpubench.Result{Threads: 56, Scaling: 64, ScoreSingle: 527}}
	pros, cons := rBM.Highlights(6)
	joinedPros, joinedCons := strings.Join(pros, " | "), strings.Join(cons, " | ")
	if !strings.Contains(joinedPros, "Multi-core scales 64%") || strings.Contains(joinedCons, "Weak multi-core scaling") {
		t.Fatalf("unexpected bare-metal SMT highlights: pros=%v cons=%v", pros, cons)
	}

	rVPS := &Report{System: vpsFlat, CPU: &cpubench.Result{Threads: 4, Scaling: 64, ScoreSingle: 1000}}
	_, vpsCons := rVPS.Highlights(6)
	if !strings.Contains(strings.Join(vpsCons, " | "), "Weak multi-core scaling") {
		t.Fatalf("expected KVM VPS 64%% scaling con, got %v", vpsCons)
	}
}

func TestWorstNilGuardsDNSBLAndDualStack(t *testing.T) {
	if Worst("A", "?") != "A" || Worst("?", "B") != "B" {
		t.Fatalf("Worst mishandled unknown grade")
	}
	for _, b := range []Badge{GradeCPU(nil), GradeMem(nil), GradeDisk(nil), GradeNet(nil), GradeIP(nil), GradeLong(nil)} {
		if b.Grade != "?" {
			t.Fatalf("expected ? for nil input, got %+v", b)
		}
	}
	// All DNSBL lookups errored -> must NOT claim clean in Highlights or Tables.
	rErr := &Report{IP: &ipcheck.Result{
		Country: "DE",
		DNSBL:   &ipcheck.DNSBL{Checked: 0, Errors: 12},
		Geo:     []ipcheck.Geo{{Source: "ipinfo.io", Country: "DE"}},
	}}
	pros, _ := rErr.Highlights(6)
	if strings.Contains(strings.Join(pros, " | "), "clean in") {
		t.Fatalf("errored DNSBL falsely reported as clean: %v", pros)
	}
	// Partial coverage at 100/100 score -> no contradictory "score 100/100 (≥90 for A) → C".
	bPart := GradeIP(&ipcheck.Result{
		Country: "DE",
		Geo:     []ipcheck.Geo{{Source: "ipinfo.io", Country: "DE"}, {Source: "ipwho.is", Error: "timeout"}},
	})
	if bPart.Grade != "C" || hasReason(bPart, "score 100/100") {
		t.Fatalf("unexpected partial coverage grade/reasons: %+v", bPart)
	}
	// Dual-stack tables must include v6 columns, and fmtCDNCell("na") must not show red "✗ na".
	rDS := &Report{IP: &ipcheck.Result{
		IPv4: "1.2.3.4", IPv6: "2001:db8::1", DualStack: true, Country: "DE",
		Geo:      []ipcheck.Geo{{Source: "ipinfo.io", Country: "DE", CountryV6: "NL"}},
		Services: []ipcheck.Service{{Name: "Netflix CDN", Group: ipcheck.GroupCDN, Status: "ok", Edge: "FRA", StatusV6: "na"}},
	}}
	ui.Setup(ui.Resolved{})
	var foundV6 bool
	for _, tbl := range rDS.Tables() {
		if strings.Contains(strings.Join(tbl.Headers, ","), "v6") {
			foundV6 = true
		}
	}
	if !foundV6 {
		t.Fatal("expected v6 columns in plain/Markdown tables for dual-stack report")
	}
	if got := ui.Strip(fmtCDNCell("na", "", "", "", "DE")); got != "—" {
		t.Fatalf("fmtCDNCell(na) = %q, want —", got)
	}
	// Dual-stack: v4 timeout + v6 unsupported must still surface v6 restriction in Highlights.
	rV6Block := &Report{IP: &ipcheck.Result{
		IPv4: "1.2.3.4", IPv6: "2001:db8::1", DualStack: true, Country: "PL",
		Services: []ipcheck.Service{
			{Name: "Gemini", Status: "error", Detail: "timeout", StatusV6: "unsupported", DetailV6: "unsupported country (RU)"},
			{Name: "ChatGPT", Status: "ok", Region: "PL", StatusV6: "ok", RegionV6: "PL"},
		},
	}}
	prosV6, consV6 := rV6Block.Highlights(6)
	if !strings.Contains(strings.Join(consV6, " | "), "Gemini [v6] (unsupported)") {
		t.Fatalf("expected Gemini [v6] restriction in cons, got pros=%v cons=%v", prosV6, consV6)
	}
}

func TestGradeMemAndVerboseWall(t *testing.T) {
	defer ui.Setup(ui.Resolved{})
	ui.Setup(ui.Resolved{Fancy: true, Profile: termenv.Ascii})

	m := &membench.Result{
		BufferBytes: 1 << 30,
		Threads:     16,
		Pinned:      true,
		Read:        &membench.BW{Kernel: "read", Single: 26.1, Multi: 38.5, Peak: 41.8, PeakThreads: 16, Scaling: 1.60},
		Write:       &membench.BW{Kernel: "write", Single: 18.4, Multi: 16.8, Peak: 20.0, PeakThreads: 2},
		Copy:        &membench.BW{Kernel: "copy", Single: 39.3, Multi: 34.9, Peak: 42.3, PeakThreads: 2},
		LatencyNS:   96,
		Levels:      []membench.Lat{{Label: "L1", Bytes: 16 << 10, NS: 1.1}, {Label: "RAM", Bytes: 256 << 20, NS: 96.3}},
		NUMA:        &membench.NUMA{Nodes: 1},
		Theory:      &membench.Theory{GBps: 51.2, Channels: 2, Type: "DDR4", MTs: 3200, Width: 64, DIMMs: 4, EffPct: 82},
		Oversell: &membench.Oversell{
			Level:   "none",
			SlowPct: 0,
			Touch:   &membench.Touch{Bytes: 1 << 30, PctOfAvail: 25, Avail: 4 << 30, Limit: "MemAvailable", Seconds: 1.2, FirstGBps: 6.2, ReGBps: 29.0},
			Signals: []membench.Signal{{Weight: 0, Text: "1 slow block(s) on re-read"}},
		},
	}
	if b := GradeMem(m); b.Grade != "A" || len(b.Reasons) != 0 {
		t.Fatalf("expected clean Mem A, got %+v", b)
	}
	if b := GradeMem(&membench.Result{Threads: 4, Read: &membench.BW{Single: 5.5, Scaling: 1.1}, LatencyNS: 240, Oversell: &membench.Oversell{Level: "strong", Signals: []membench.Signal{{Weight: 5, Text: "balloon inflated"}}}}); b.Grade != "C" || !hasReason(b, "strong signs of RAM oversell") {
		t.Fatalf("expected Mem C with oversell reason, got %+v", b)
	}

	r := &Report{Mem: m}
	r.Grade()
	compact := r.PrettyVerbose(96, false, "mem")
	verbose := r.PrettyVerbose(96, true, "mem")
	if strings.Contains(compact, "best window") || strings.Contains(compact, "touched ") || strings.Contains(compact, "1 slow block") {
		t.Fatalf("default memBox should hide verbose methodology wall:\n%s", compact)
	}
	if !strings.Contains(compact, "latency L1") {
		t.Fatalf("default memBox should keep concise latency summary:\n%s", compact)
	}
	for _, want := range []string{"best window", "touched ", "theoretical 51.2 GB/s", "1 slow block"} {
		if !strings.Contains(verbose, want) {
			t.Fatalf("verbose memBox missing %q:\n%s", want, verbose)
		}
	}
}

// Loss to one far target is the route's problem; loss everywhere is the server's.
func TestLongHaulLoss(t *testing.T) {
	mk := func(fra, msk, nyc, sin float64) *long.Result {
		return &long.Result{StealMax: 1, CPUCV: 4, Targets: []long.TargetSummary{
			{City: "Falkenstein", P50: 5.6, LossPct: fra}, {City: "Moscow", P50: 40, LossPct: msk},
			{City: "New York", P50: 81, LossPct: nyc}, {City: "Singapore", P50: 148, LossPct: sin}}}
	}
	if b := GradeLong(mk(0, 0, 0, 25.13)); b.Grade != "A" || !hasReason(b, "25.1% to Singapore") {
		t.Fatalf("isolated far loss: %+v", b)
	}
	if b := GradeLong(mk(6, 0, 0, 0)); b.Grade != "D" {
		t.Fatalf("near loss: %+v", b)
	}
	if b := GradeLong(mk(0, 0, 3, 25)); b.Grade != "D" {
		t.Fatalf("half of the targets lossy: %+v", b)
	}
	n := &netbench.Result{BestDL: 7080, BloatGrade: "A+", Pings: []netbench.Ping{
		{City: "Falkenstein", Recv: 10, P50: 5}, {City: "Moscow", Recv: 10, P50: 40},
		{City: "Warsaw", Recv: 10, P50: 21}, {City: "Singapore", Recv: 8, P50: 237, LossPct: 33.3}}}
	if b := GradeNet(n); b.Grade != "A" || !hasReason(b, "not graded") {
		t.Fatalf("net far loss: %+v", b)
	}
	n.Pings[1].LossPct = 10
	n.Pings = append(n.Pings, netbench.Ping{City: "Paris", Recv: 10, P50: 10})
	if b := GradeNet(n); b.Grade != "B" || !hasReason(b, "worst 10.0% (Moscow)") {
		t.Fatalf("net near loss: %+v", b)
	}
}
