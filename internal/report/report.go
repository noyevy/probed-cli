// Package report defines the versioned JSON schema, verdict grading and text/markdown rendering.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/noyevy/probed-cli/internal/cpubench"
	"github.com/noyevy/probed-cli/internal/disk"
	"github.com/noyevy/probed-cli/internal/ipcheck"
	"github.com/noyevy/probed-cli/internal/long"
	"github.com/noyevy/probed-cli/internal/membench"
	"github.com/noyevy/probed-cli/internal/netbench"
	"github.com/noyevy/probed-cli/internal/sysinfo"
)

// Badge is one area grade.
type Badge struct {
	Area    string   `json:"area"`
	Grade   string   `json:"grade"` // A+ A B C D F
	Summary string   `json:"summary"`
	Reasons []string `json:"reasons,omitempty"`
}

// Report is the full output (schema_version 1).
type Report struct {
	SchemaVersion int                `json:"schema_version"`
	Tool          string             `json:"tool"`
	Version       string             `json:"version"`
	Profile       string             `json:"profile"`
	Only          []string           `json:"only,omitempty"`
	Started       time.Time          `json:"started_at"`
	Finished      time.Time          `json:"finished_at"`
	Seconds       float64            `json:"duration_sec"`
	Timings       map[string]float64 `json:"timings_sec"`
	System        *sysinfo.Info      `json:"system,omitempty"`
	CPU           *cpubench.Result   `json:"cpu,omitempty"`
	Mem           *membench.Result   `json:"mem,omitempty"`
	Disk          *disk.Result       `json:"disk,omitempty"`
	Net           *netbench.Result   `json:"net,omitempty"`
	IP            *ipcheck.Result    `json:"ip,omitempty"`
	Long          *long.Result       `json:"long,omitempty"`
	Verdict       []Badge            `json:"verdict"`
	Overall       *Summary           `json:"overall,omitempty"`
	Errors        []string           `json:"errors,omitempty"`
}

// WriteJSON writes indented JSON.
func (r *Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

var order = map[string]int{"A+": 6, "A": 5, "B": 4, "C": 3, "D": 2, "F": 1}

// Worst returns the lower of two known grades (ignoring empty or unknown values like "?").
func Worst(a, b string) string {
	oa, oka := order[a]
	ob, okb := order[b]
	if !oka && !okb {
		if a != "" {
			return a
		}
		return b
	}
	if !oka {
		return b
	}
	if !okb {
		return a
	}
	if oa <= ob {
		return a
	}
	return b
}

func down(g string) string {
	switch g {
	case "A+":
		return "A"
	case "A":
		return "B"
	case "B":
		return "C"
	case "C":
		return "D"
	}
	return "F"
}

// isBareMetalSMT reports whether sys is a bare-metal host with SMT/Hyper-Threading
// (more logical threads than physical cores), where linear 100% per-thread scaling
// is physically impossible (~58–70% is healthy).
func isBareMetalSMT(sys *sysinfo.Info) bool {
	return sys != nil && sys.Virt == "bare metal" && sys.Cores > 0 && sys.Threads > sys.Cores
}

// GradeCPU grades steal, multi-core scaling and sustained drop (default VPS thresholds).
// A needs: steal avg < 1% (peak < 5%), scaling ≥ 85% of the thread count, sustained drop < 6%.
func GradeCPU(c *cpubench.Result) Badge {
	return GradeCPUFor(c, nil)
}

// GradeCPUFor grades CPU with bare-metal SMT-aware scaling thresholds when applicable.
func GradeCPUFor(c *cpubench.Result, sys *sysinfo.Info) Badge {
	b := Badge{Area: "CPU"}
	if c == nil {
		b.Grade, b.Summary = "?", "not measured"
		return b
	}
	avg := c.StealAvg
	peak := c.StealMax
	g := "A"
	switch {
	case avg >= 15:
		g = "F"
	case avg >= 8:
		g = "D"
	case avg >= 3:
		g = "C"
	case avg >= 1:
		g = "B"
	}
	if avg >= 1 {
		b.Reasons = append(b.Reasons, fmt.Sprintf("steal avg %.1f%% (<1%% for A) → %s", avg, g))
	}
	pg := ""
	switch {
	case peak >= 20:
		pg = "D"
	case peak >= 10:
		pg = "C"
	case peak >= 5:
		pg = "B"
	}
	if pg != "" {
		g = Worst(g, pg)
		b.Reasons = append(b.Reasons, fmt.Sprintf("steal peak %.1f%% (<5%% for A) → %s", peak, pg))
	}
	if c.Threads > 1 && c.Scaling > 0 {
		aMin, bMin, cMin := 85.0, 70.0, 50.0
		smt := isBareMetalSMT(sys)
		if smt {
			aMin, bMin, cMin = 58.0, 48.0, 35.0
		}
		sg := ""
		switch {
		case c.Scaling < cMin:
			sg = "D"
		case c.Scaling < bMin:
			sg = "C"
		case c.Scaling < aMin:
			sg = "B"
		}
		if sg != "" {
			g = Worst(g, sg)
			if smt {
				b.Reasons = append(b.Reasons, fmt.Sprintf("SMT multi-core scaling %.0f%% over %d threads (≥%.0f%% for A) → %s", c.Scaling, c.Threads, aMin, sg))
			} else {
				b.Reasons = append(b.Reasons, fmt.Sprintf("multi-core scaling %.0f%% over %d threads (≥%.0f%% for A) → %s", c.Scaling, c.Threads, aMin, sg))
			}
		}
	}
	if s := c.Sustained; s != nil {
		sg := ""
		switch {
		case s.DropPct >= 25:
			sg = "D"
		case s.DropPct >= 12:
			sg = "C"
		case s.DropPct >= 6:
			sg = "B"
		}
		if sg != "" {
			g = Worst(g, sg)
			b.Reasons = append(b.Reasons, fmt.Sprintf("sustained drop %.0f%% over %.0f s (<6%% for A) → %s", s.DropPct, s.Seconds, sg))
		}
	}
	b.Grade = g
	if peak > avg {
		b.Summary = fmt.Sprintf("%.0f/%.0f pts · steal %.1f%% (peak %.1f%%)", c.ScoreSingle, c.ScoreMulti, avg, peak)
	} else {
		b.Summary = fmt.Sprintf("%.0f/%.0f pts · steal %.1f%%", c.ScoreSingle, c.ScoreMulti, avg)
	}
	return b
}

func iopsGrade(iops float64, a, b, c, d float64) string {
	switch {
	case iops >= a:
		return "A"
	case iops >= b:
		return "B"
	case iops >= c:
		return "C"
	case iops >= d:
		return "D"
	}
	return "F"
}

// GradeDisk grades 4K QD16 random read/write IOPS and sequential throughput.
// A needs: 4K random read ≥ 50k IOPS, 4K random write ≥ 30k IOPS, seq write ≥ 100 MB/s, no cache cliff.
func GradeDisk(d *disk.Result) Badge {
	b := Badge{Area: "Disk"}
	if d == nil || d.Error != "" || d.RandRead == nil || d.RandWrite == nil {
		b.Grade, b.Summary = "?", "not measured"
		if d != nil && d.Error != "" {
			b.Reasons = []string{d.Error}
		}
		return b
	}
	rg := iopsGrade(d.RandRead.IOPS, 50000, 15000, 4000, 1000)
	wg := iopsGrade(d.RandWrite.IOPS, 30000, 8000, 2000, 500)
	if rg != "A" {
		b.Reasons = append(b.Reasons, fmt.Sprintf("4K rand read %s IOPS (<50k for A) → %s", kfmt(d.RandRead.IOPS), rg))
	}
	if wg != "A" {
		b.Reasons = append(b.Reasons, fmt.Sprintf("4K rand write %s IOPS (<30k for A) → %s", kfmt(d.RandWrite.IOPS), wg))
	}
	g := Worst(rg, wg)
	if d.SeqWrite != nil && d.SeqWrite.MBps < 100 {
		sg := "D"
		if d.SeqWrite.MBps < 50 {
			sg = "F"
		}
		g = Worst(g, sg)
		b.Reasons = append(b.Reasons, fmt.Sprintf("seq write %.0f MB/s (≥100 MB/s expected) → %s", d.SeqWrite.MBps, sg))
	}
	if d.SustMBps > 0 && d.BurstMBps > 0 && d.SustMBps < d.BurstMBps*0.5 {
		g = Worst(g, "C")
		b.Reasons = append(b.Reasons, fmt.Sprintf("write cache cliff %.0f→%.0f MB/s (sustained <50%% of burst) → C", d.BurstMBps, d.SustMBps))
	}
	if !d.Direct {
		b.Reasons = append(b.Reasons, "no O_DIRECT ("+d.Mode+"): page cache may inflate the numbers")
	}
	b.Grade = g
	b.Summary = fmt.Sprintf("%s/%s IOPS 4K · %s", kfmt(d.RandRead.IOPS), kfmt(d.RandWrite.IOPS), mbfmt(seqMB(d)))
	return b
}

// Memory grade thresholds. One modern DDR4/DDR5 channel gives 12–30 GB/s on a single
// thread with ~80–120 ns latency; an oversold or old host is far below / above that.
var (
	memBW  = [4]float64{12, 7, 4, 2}        // A B C D, GB/s (≥)
	memLat = [4]float64{150, 200, 300, 450} // A B C D, ns (≤)
)

// GradeMem grades single-thread read bandwidth, RAM latency, multi-thread scaling
// and signs of RAM oversell. A needs: read ≥12 GB/s on one thread, latency ≤150 ns,
// the best thread count ≥1.3× one thread (4+ threads), no oversell signs
// (some signs cap the grade at B, strong signs at C).
func GradeMem(m *membench.Result) Badge {
	b := Badge{Area: "Mem"}
	if m == nil || m.Read == nil || m.Read.Single <= 0 {
		b.Grade, b.Summary = "?", "not measured"
		if m != nil && m.Error != "" {
			b.Reasons = []string{m.Error}
		}
		return b
	}
	g := iopsGrade(m.Read.Single, memBW[0], memBW[1], memBW[2], memBW[3])
	if g != "A" {
		b.Reasons = append(b.Reasons, fmt.Sprintf("read %.1f GB/s on 1 thread (≥%.0f for A) → %s", m.Read.Single, memBW[0], g))
	}
	if ns := m.LatencyNS; ns > 0 {
		lg := "F"
		for i, lim := range memLat {
			if ns <= lim {
				lg = []string{"A", "B", "C", "D"}[i]
				break
			}
		}
		if lg != "A" {
			g = Worst(g, lg)
			b.Reasons = append(b.Reasons, fmt.Sprintf("RAM latency %.0f ns (≤%.0f for A) → %s", ns, memLat[0], lg))
		}
	}
	if m.Threads >= 4 && m.Read.Scaling > 0 && m.Read.Scaling < 1.3 {
		g = Worst(g, "B")
		b.Reasons = append(b.Reasons, fmt.Sprintf("best of %d threads reads only %.2f× one thread — bandwidth capped or shared → B", m.Threads, m.Read.Scaling))
	}
	if o := m.Oversell; o != nil {
		first := ""
		for _, s := range o.Signals {
			if s.Weight > 0 {
				first = ": " + s.Text
				break
			}
		}
		switch o.Level {
		case "strong":
			g = Worst(g, "C")
			b.Reasons = append(b.Reasons, "strong signs of RAM oversell"+first+" → C")
		case "signs":
			g = Worst(g, "B")
			b.Reasons = append(b.Reasons, "some signs of RAM oversell"+first+" → B")
		}
	}
	b.Grade = g
	b.Summary = fmt.Sprintf("%.1f GB/s 1T", m.Read.Single)
	switch {
	case m.Read.Peak > 0 && m.Read.PeakThreads > 1:
		b.Summary += fmt.Sprintf(" · %.1f GB/s %dT", m.Read.Peak, m.Read.PeakThreads)
	case m.Read.Multi > 0:
		b.Summary += fmt.Sprintf(" · %.1f GB/s %dT", m.Read.Multi, m.Threads)
	}
	if m.LatencyNS > 0 {
		b.Summary += fmt.Sprintf(" · %.0f ns", m.LatencyNS)
	}
	if o := m.Oversell; o != nil && (o.Level == "signs" || o.Level == "strong") {
		b.Summary += " · oversell: " + o.Label()
	}
	return b
}

func seqMB(d *disk.Result) float64 {
	if d.SeqRead != nil {
		return d.SeqRead.MBps
	}
	if d.SeqWrite != nil {
		return d.SeqWrite.MBps
	}
	return 0
}

// farRTT is the median RTT (ms) from which a target counts as long-haul: loss there
// usually comes from transit or the far end, not from the server being tested.
const farRTT = 100.0

// lossView splits lossy targets into those that count towards the grade and
// long-haul ones that are only reported.
type lossView struct {
	N, Total  int     // targets that count, reachable targets
	Worst     float64 // worst loss among those that count
	WorstName string
	FarN      int // long-haul, reported only
	Far       float64
	FarName   string
}

func (v *lossView) farNote() string {
	return fmt.Sprintf("packet loss %.1f%% to %s: long-haul route, not graded", v.Far, v.FarName)
}

// splitLoss: long-haul loss is excused only while it is isolated. When half of all
// targets or more are lossy, the server's own uplink is the suspect and all of it counts.
func splitLoss(ts []lossTarget, min float64) lossView {
	v := lossView{Total: len(ts)}
	lossy := 0
	for _, t := range ts {
		if t.loss >= min {
			lossy++
		}
	}
	isolated := lossy*2 < len(ts)
	for _, t := range ts {
		switch {
		case t.loss < min:
		case isolated && t.p50 >= farRTT:
			v.FarN++
			if t.loss > v.Far {
				v.Far, v.FarName = t.loss, t.city
			}
		default:
			v.N++
			if t.loss > v.Worst {
				v.Worst, v.WorstName = t.loss, t.city
			}
		}
	}
	return v
}

type lossTarget struct {
	city      string
	p50, loss float64
}

func netLoss(n *netbench.Result) lossView {
	var ts []lossTarget
	for _, p := range n.Pings {
		if p.Recv > 0 {
			ts = append(ts, lossTarget{p.City, p.P50, p.LossPct})
		}
	}
	return splitLoss(ts, 2)
}

func longLoss(l *long.Result) lossView {
	var ts []lossTarget
	for _, t := range l.Targets {
		ts = append(ts, lossTarget{t.City, t.P50, t.LossPct})
	}
	return splitLoss(ts, 1)
}

// GradeNet grades best throughput, bufferbloat and loss.
// A needs: best download ≥ 900 Mbps, bufferbloat grade A, < 2% loss to every reachable
// mirror (isolated long-haul loss is reported but not graded, see splitLoss).
func GradeNet(n *netbench.Result) Badge {
	b := Badge{Area: "Net"}
	if n == nil {
		b.Grade, b.Summary = "?", "not measured"
		return b
	}
	g := iopsGrade(n.BestDL, 900, 400, 100, 30)
	switch {
	case n.BestDL == 0:
		g = "F"
		b.Reasons = append(b.Reasons, "no download succeeded → F")
	case g != "A":
		b.Reasons = append(b.Reasons, fmt.Sprintf("download %s (<900 Mbps for A) → %s", mbps(n.BestDL), g))
	}
	if n.BloatGrade != "" {
		bg := n.BloatGrade
		if bg == "A+" {
			bg = "A"
		}
		g = Worst(g, bg)
		if order[bg] <= order["B"] {
			b.Reasons = append(b.Reasons, fmt.Sprintf("bufferbloat +%.0f ms under load (grade %s) → %s", n.BloatMs, n.BloatGrade, bg))
		}
	}
	v := netLoss(n)
	if v.N > 0 {
		g = Worst(g, down(g))
		b.Reasons = append(b.Reasons, fmt.Sprintf("packet loss ≥2%% to %d mirror(s), worst %.1f%% (%s) → −1 grade", v.N, v.Worst, v.WorstName))
	}
	if v.FarN > 0 {
		b.Reasons = append(b.Reasons, v.farNote())
	}
	b.Grade = g
	if n.BloatGrade != "" {
		b.Summary = fmt.Sprintf("%s↓ %s↑ · bloat +%.0f ms", mbps(n.BestDL), mbps(n.BestUL), n.BloatMs)
	} else {
		b.Summary = fmt.Sprintf("%s↓ %s↑ · bloat n/a", mbps(n.BestDL), mbps(n.BestUL))
	}
	return b
}

// GradeIP maps the cleanliness score (A ≥ 90, B ≥ 75, C ≥ 60, D ≥ 40) while
// accounting for check coverage: failed/timed-out probes never produce a fake A 100/100.
func GradeIP(ip *ipcheck.Result) Badge {
	b := Badge{Area: "IP"}
	if ip == nil {
		b.Grade, b.Summary = "?", "not measured"
		return b
	}
	answered, total, covPct, conf := ipcheck.Coverage(ip)
	if conf == "insufficient" && (len(ip.Geo) > 0 || len(ip.Services) > 0 || ip.DNSBL != nil || ip.Score == 0) {
		b.Grade = "?"
		b.Summary = fmt.Sprintf("N/A · %d/%d checks answered (insufficient data)", answered, total)
		if total > 0 {
			b.Reasons = append(b.Reasons, fmt.Sprintf("insufficient data: only %d/%d checks answered (%.0f%%)", answered, total, covPct))
		} else if len(ip.Notes) > 0 {
			b.Reasons = append(b.Reasons, ip.Notes...)
		} else {
			b.Reasons = append(b.Reasons, "insufficient data: no IP checks completed")
		}
		return b
	}

	s := ip.Score
	pens := ipcheck.Penalties(ip)
	if len(ip.Geo) > 0 || ip.DNSBL != nil || len(ip.Services) > 0 {
		s = 100
		for _, p := range pens {
			s -= p.Points
		}
		s = max(s, 0)
	}
	switch {
	case s >= 90:
		b.Grade = "A"
	case s >= 75:
		b.Grade = "B"
	case s >= 60:
		b.Grade = "C"
	case s >= 40:
		b.Grade = "D"
	default:
		b.Grade = "F"
	}
	sort.SliceStable(pens, func(i, j int) bool { return pens[i].Points > pens[j].Points })
	for _, p := range pens {
		b.Reasons = append(b.Reasons, fmt.Sprintf("−%d %s", p.Points, p.Text))
	}
	cappedByCoverage := false
	if conf == "partial" {
		if order[b.Grade] > order["C"] {
			b.Grade = "C"
			cappedByCoverage = true
			b.Reasons = append(b.Reasons, fmt.Sprintf("partial coverage: %d/%d checks answered (%.0f%%) → capped at C", answered, total, covPct))
		} else {
			b.Reasons = append(b.Reasons, fmt.Sprintf("partial coverage: %d/%d checks answered (%.0f%%)", answered, total, covPct))
		}
	}
	if b.Grade != "A" && (!cappedByCoverage || s < 90) {
		b.Reasons = append(b.Reasons, fmt.Sprintf("score %d/100 (≥90 for A) → %s", s, b.Grade))
	}
	known := strings.Join(b.Reasons, "\n")
	for _, n := range ip.Notes { // notes without a penalty (DPI, offline)
		if strings.HasPrefix(n, "DPI") || strings.HasPrefix(n, "no public IP") {
			if !strings.Contains(known, n) {
				b.Reasons = append(b.Reasons, n)
			}
		}
	}
	if len(pens) == 0 && len(ip.Geo) == 0 && ip.DNSBL == nil && len(ip.Services) == 0 {
		b.Reasons = ip.Notes
	}
	parts := []string{fmt.Sprintf("%d/100", s)}
	if ip.Country != "" {
		parts = append(parts, ip.Country)
	}
	if ip.Hosting {
		parts = append(parts, "hosting")
	}
	if ip.DNSBL != nil {
		parts = append(parts, fmt.Sprintf("%d DNSBL", len(ip.DNSBL.Listed)))
	}
	parts = append(parts, fmt.Sprintf("%d/%d services ok", countOK(ip.Services), len(ip.Services)))
	if conf == "partial" {
		parts = append(parts, fmt.Sprintf("coverage %.0f%%", covPct))
	}
	b.Summary = strings.Join(parts, " · ")
	return b
}

func countOK(ss []ipcheck.Service) int {
	n := 0
	for _, s := range ss {
		if s.Status == "ok" {
			n++
		}
	}
	return n
}

// Grade fills r.Verdict from the available sections.
func (r *Report) Grade() {
	r.Verdict = nil
	if r.CPU != nil {
		r.Verdict = append(r.Verdict, GradeCPUFor(r.CPU, r.System))
	}
	if r.Mem != nil {
		r.Verdict = append(r.Verdict, GradeMem(r.Mem))
	}
	if r.Disk != nil {
		r.Verdict = append(r.Verdict, GradeDisk(r.Disk))
	}
	if r.Net != nil {
		r.Verdict = append(r.Verdict, GradeNet(r.Net))
	}
	if r.IP != nil {
		r.Verdict = append(r.Verdict, GradeIP(r.IP))
	}
	if r.Long != nil {
		r.Verdict = append(r.Verdict, GradeLong(r.Long))
	}
	r.summarize()
}

// GradeLong grades the monitoring phase.
// A needs: steal max < 2%, CPU ops cv < 5%, packet loss < 1% to every target
// (isolated long-haul loss is reported but not graded, see splitLoss).
func GradeLong(l *long.Result) Badge {
	b := Badge{Area: "Long"}
	if l == nil {
		b.Grade, b.Summary = "?", "not measured"
		return b
	}
	g := "A"
	switch {
	case l.StealMax >= 5:
		g = "C"
		b.Reasons = append(b.Reasons, fmt.Sprintf("steal max %.1f%% (<2%% for A) → C", l.StealMax))
	case l.StealMax >= 2:
		g = "B"
		b.Reasons = append(b.Reasons, fmt.Sprintf("steal max %.1f%% (<2%% for A) → B", l.StealMax))
	}
	switch {
	case l.CPUCV >= 10:
		g = Worst(g, "C")
		b.Reasons = append(b.Reasons, fmt.Sprintf("cpu cv %.1f%% (<5%% for A) → C", l.CPUCV))
	case l.CPUCV >= 5:
		g = Worst(g, "B")
		b.Reasons = append(b.Reasons, fmt.Sprintf("cpu cv %.1f%% (<5%% for A) → B", l.CPUCV))
	}
	v := longLoss(l)
	loss, lossName := v.Worst, v.WorstName
	spikes, maxLoss := 0, 0.0
	for _, t := range l.Targets {
		maxLoss = math.Max(maxLoss, t.LossPct)
		spikes += t.Spikes
	}
	switch {
	case loss >= 5:
		g = Worst(g, "D")
		b.Reasons = append(b.Reasons, fmt.Sprintf("packet loss %.2f%% to %s (<1%% for A) → D", loss, lossName))
	case loss >= 1:
		g = Worst(g, "C")
		b.Reasons = append(b.Reasons, fmt.Sprintf("packet loss %.2f%% to %s (<1%% for A) → C", loss, lossName))
	}
	if v.FarN > 0 {
		b.Reasons = append(b.Reasons, v.farNote())
	}
	b.Grade = g
	b.Summary = fmt.Sprintf("cpu cv %.1f%% · steal max %.1f%% · loss %.2f%% · %d spikes", l.CPUCV, l.StealMax, maxLoss, spikes)
	return b
}

func kfmt(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.1fk", v/1000)
	}
	return fmt.Sprintf("%.0f", v)
}

func mbfmt(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.2f GB/s", v/1000)
	}
	return fmt.Sprintf("%.0f MB/s", v)
}

func mbps(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.2f Gbps", v/1000)
	}
	return fmt.Sprintf("%.0f Mbps", v)
}

func bytesFmt(b uint64) string {
	const g = 1 << 30
	if b >= g {
		return fmt.Sprintf("%.1f GiB", float64(b)/g)
	}
	return fmt.Sprintf("%d MiB", b>>20)
}
