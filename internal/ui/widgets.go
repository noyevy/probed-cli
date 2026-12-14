package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// RGB is a 24-bit color.
type RGB struct{ R, G, B float64 }

func Hex(h string) RGB {
	var r, g, b int
	fmt.Sscanf(strings.TrimPrefix(h, "#"), "%02x%02x%02x", &r, &g, &b)
	return RGB{float64(r), float64(g), float64(b)}
}

func (c RGB) Color() lipgloss.Color {
	return lipgloss.Color(fmt.Sprintf("#%02X%02X%02X", int(c.R+.5), int(c.G+.5), int(c.B+.5)))
}

func lerp(a, b RGB, t float64) RGB {
	return RGB{a.R + (b.R-a.R)*t, a.G + (b.G-a.G)*t, a.B + (b.B-a.B)*t}
}

// Ramp interpolates across stops at t ∈ [0,1].
func Ramp(t float64, stops ...RGB) RGB {
	if len(stops) == 1 {
		return stops[0]
	}
	t = clamp01(t)
	seg := t * float64(len(stops)-1)
	i := int(seg)
	if i >= len(stops)-1 {
		return stops[len(stops)-1]
	}
	return lerp(stops[i], stops[i+1], seg-float64(i))
}

var (
	// brand gradient: sky cyan → mint teal → soft indigo
	gStart  = Hex("#38BDF8")
	gMid    = Hex("#2DD4BF")
	gEnd    = Hex("#818CF8")
	rRed    = Hex("#FB7185")
	rYellow = Hex("#FBBF24")
	rGreen  = Hex("#34D399")
)

// Health maps 0 (bad) … 1 (good) to red → yellow → green.
func Health(t float64) RGB { return Ramp(t, rRed, rYellow, rGreen) }

func clamp01(t float64) float64 {
	if math.IsNaN(t) || t < 0 {
		return 0
	}
	if t > 1 {
		return 1
	}
	return t
}

// Gradient colors each rune of s along the given stops (bold).
func Gradient(s string, stops ...RGB) string {
	if !Color {
		return s
	}
	rs := []rune(s)
	n := len(rs)
	var b strings.Builder
	for i, r := range rs {
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		t := 0.0
		if n > 1 {
			t = float64(i) / float64(n-1)
		}
		b.WriteString(rend.NewStyle().Bold(true).Foreground(Ramp(t, stops...).Color()).Render(string(r)))
	}
	return b.String()
}

// sky → teal → mint → periwinkle → indigo stops in ANSI256.
var brandANSI256 = []lipgloss.Color{"75", "80", "79", "111", "105"}

// Brand renders "probed-cli" (and the header rule) ice → cyan → indigo.
func Brand(s string) string {
	if !Color {
		return s
	}
	if rend.ColorProfile() != termenv.TrueColor {
		rs := []rune(s)
		n := len(rs)
		var b strings.Builder
		for i, r := range rs {
			if r == ' ' {
				b.WriteRune(r)
				continue
			}
			idx := 0
			if n > 1 {
				idx = i * (len(brandANSI256) - 1) / (n - 1)
			}
			b.WriteString(rend.NewStyle().Bold(true).Foreground(brandANSI256[idx]).Render(string(r)))
		}
		return b.String()
	}
	return Gradient(s, gStart, gMid, gEnd)
}

// Bar renders a continuous telemetry gauge of w cells for frac ∈ [0,1];
// filled segments use heavy "━" tinted along the health ramp and remaining track uses thin "─".
func Bar(frac float64, w int) string {
	frac = clamp01(frac)
	n := int(math.Round(frac * float64(w)))
	if frac > 0 && n == 0 {
		n = 1
	}
	if !Color {
		return strings.Repeat("━", n) + strings.Repeat("─", w-n)
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		t := 0.0
		if w > 1 {
			t = float64(i) / float64(w-1)
		}
		b.WriteString(rend.NewStyle().Foreground(Health(t).Color()).Render("━"))
	}
	if w-n > 0 {
		b.WriteString(rend.NewStyle().Foreground(CEmpty).Render(strings.Repeat("─", w-n)))
	}
	return b.String()
}

// Icon is ✓ / ⚠ / ✗ for good / warn / bad.
func Icon(level int) string {
	switch level {
	case 2:
		return Green("✓")
	case 1:
		return Yellow("⚠")
	}
	return Red("✗")
}

// LevelOf maps a goodness fraction to an icon level.
func LevelOf(frac float64) int {
	switch {
	case frac >= 0.66:
		return 2
	case frac >= 0.4:
		return 1
	}
	return 0
}

// LevelOfGrade maps a letter grade to an icon level.
func LevelOfGrade(g string) int {
	switch {
	case strings.HasPrefix(g, "A"), g == "B":
		return 2
	case g == "C":
		return 1
	}
	return 0
}

var sparkBars = []rune("▁▂▃▄▅▆▇█")

// Spark renders a sparkline of at most max points. When colored, each bar is tinted
// by health; lowIsGood flips the ramp (latency: low bars are green).
func Spark(xs []float64, max int, lowIsGood bool) string {
	if len(xs) == 0 {
		return ""
	}
	if max > 0 && len(xs) > max {
		xs = resample(xs, max)
	}
	lo, hi := xs[0], xs[0]
	for _, x := range xs {
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	span := hi - lo
	if lowIsGood {
		// latency: small wobble around a big RTT is not a spike; scale to ≥ 30% of the max
		span = math.Max(span, 0.3*hi)
	}
	var b strings.Builder
	for _, v := range xs {
		idx := len(sparkBars) / 2
		if span > 0 {
			idx = int((v - lo) / span * float64(len(sparkBars)-1))
		}
		ch := string(sparkBars[idx])
		if !Color {
			b.WriteString(ch)
			continue
		}
		t := float64(idx) / float64(len(sparkBars)-1)
		if hi <= lo || (hi-lo)/math.Max(math.Abs(hi), 1e-9) < 0.05 {
			t = 1 // flat: all good
			if lowIsGood {
				t = 0
			}
		}
		if lowIsGood {
			t = 1 - t
		}
		b.WriteString(rend.NewStyle().Foreground(Ramp(t, rYellow, rGreen).Color()).Render(ch))
	}
	return b.String()
}

// SparkGradient is a sparkline colored cream → gold → caramel along time.
func SparkGradient(xs []float64, max int) string {
	if len(xs) == 0 {
		return ""
	}
	if max > 0 && len(xs) > max {
		xs = resample(xs, max)
	}
	plain := Strip(Spark(xs, 0, false))
	if !Color {
		return plain
	}
	return Brand(plain)
}

// resample averages xs into n buckets.
func resample(xs []float64, n int) []float64 {
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		a, b := i*len(xs)/n, (i+1)*len(xs)/n
		if b <= a {
			b = a + 1
		}
		s := 0.0
		for _, x := range xs[a:b] {
			s += x
		}
		out[i] = s / float64(b-a)
	}
	return out
}

// Box draws a telemetry panel of total width w with a heavy top edge,
// embedded title, optional right-hand badge, and clean rounded corners.
func Box(title, badge string, body []string, w int) string {
	bd := lipgloss.RoundedBorder()
	topBar := "━"
	inner := w - 4
	if inner < 10 {
		inner = 10
	}
	bc := func(s string) string { return fg(CBorder, s) }
	var out strings.Builder
	// top: ╭━ Title ━━━━━━━━━ badge ━╮
	t := ""
	if title != "" {
		t = " " + title + " "
	}
	b := ""
	if badge != "" {
		b = " " + badge + " "
	}
	fill := w - 2 - 1 - VisibleLen(t) - VisibleLen(b) - 1
	if fill < 1 {
		t = Truncate(t, w-2-1-VisibleLen(b)-2)
		fill = w - 2 - 1 - VisibleLen(t) - VisibleLen(b) - 1
		if fill < 0 {
			fill = 0
		}
	}
	out.WriteString(bc(bd.TopLeft+topBar) + t + bc(strings.Repeat(topBar, fill)) + b + bc(topBar+bd.TopRight) + "\n")
	for _, l := range body {
		l = Truncate(l, inner)
		out.WriteString(bc(bd.Left) + " " + Pad(l, inner) + " " + bc(bd.Right) + "\n")
	}
	out.WriteString(bc(bd.BottomLeft+strings.Repeat(bd.Bottom, w-2)+bd.BottomRight) + "\n")
	return out.String()
}

// Card is a lipgloss rounded-border panel (used for the host card).
func Card(body string, w int) string {
	return Style().Border(lipgloss.RoundedBorder()).BorderForeground(CBorder).Padding(0, 1).Width(w-2).Render(body) + "\n"
}

// Chip is a compact inline label such as "PL".
func Chip(s string) string {
	if !Color {
		return s
	}
	return rend.NewStyle().Foreground(CAccent).Background(CChipBg).Render(s)
}

// beveled block letters for the final grade (5 rows, 5 cols)
var bigFont = map[rune][5]string{
	'A': {"▄███▄", "█   █", "█████", "█   █", "█   █"},
	'B': {"████▄", "█   █", "████ ", "█   █", "████▀"},
	'C': {"▄████", "█    ", "█    ", "█    ", "▀████"},
	'D': {"████▄", "█   █", "█   █", "█   █", "████▀"},
	'F': {"█████", "█    ", "████ ", "█    ", "█    "},
	'+': {"     ", "  █  ", "█████", "  █  ", "     "},
	'?': {"▄███▄", "    █", "  ▄█▀", "     ", "  █  "},
}

// BigGrade renders a grade like "A+" in 5-row block letters, shaded top → bottom.
func BigGrade(g string) []string {
	rows := make([]string, 5)
	for _, ch := range g {
		gl, ok := bigFont[ch]
		if !ok {
			gl = bigFont['?']
		}
		for i := range rows {
			if rows[i] != "" {
				rows[i] += " "
			}
			// terminal cells are ~2:1 tall, so double every column for square-ish letters
			for _, c := range gl[i] {
				rows[i] += string(c) + string(c)
			}
		}
	}
	base := Hex(string(GradeHex(g)))
	top := lerp(base, RGB{255, 255, 255}, 0.35)
	bot := lerp(base, RGB{0, 0, 0}, 0.25)
	if Light {
		top = lerp(base, RGB{0, 0, 0}, 0.25)
		bot = lerp(base, RGB{255, 255, 255}, 0.12)
	}
	if !Color {
		return rows
	}
	for i, r := range rows {
		c := Ramp(float64(i)/4, top, base, bot)
		rows[i] = rend.NewStyle().Bold(true).Foreground(c.Color()).Render(r)
	}
	return rows
}

// Pill is bold dark text on a colored background ("[text]" without color).
func Pill(text string, bg lipgloss.TerminalColor) string {
	if !Color {
		return "[" + text + "]"
	}
	return rend.NewStyle().Bold(true).Foreground(CInk).Background(bg).Render(" " + text + " ")
}
