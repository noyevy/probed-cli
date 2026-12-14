// Package ui renders colors, boxes, bars and the live status line.
//
// Three output modes:
//   - fancy + color: rounded boxes, gradients, truecolor (downsampled to 256/16 colors when needed);
//   - fancy, no color (NO_COLOR, --color=never on a TTY): same layout, zero ANSI escapes;
//   - plain (--plain, stdout is not a TTY): simple aligned tables, no escapes, pipe/markdown friendly.
package ui

import (
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// Color enables ANSI styling. Fancy enables the boxed layout. Light selects the light-background palette.
var (
	Color = true
	Fancy = false
	Light = false
)

var rend = newRenderer(io.Discard, termenv.TrueColor, true)

func newRenderer(w io.Writer, p termenv.Profile, dark bool) *lipgloss.Renderer {
	r := lipgloss.NewRenderer(w)
	r.SetColorProfile(p)
	r.SetHasDarkBackground(dark)
	return r
}

// Options decide the output mode.
type Options struct {
	ColorMode string // auto | always | never
	Theme     string // auto | dark | light
	Plain     bool
	TTY       bool // the human-readable output is a terminal
	Light     bool // light terminal background (auto-detected)
	Env       func(string) string
}

// Resolved is the decision taken by Setup.
type Resolved struct {
	Color   bool
	Fancy   bool
	Light   bool
	Profile termenv.Profile
}

// Decide computes the mode without touching globals (unit-testable).
func Decide(o Options) Resolved {
	env := o.Env
	if env == nil {
		env = os.Getenv
	}
	mode := strings.ToLower(o.ColorMode)
	if mode == "" {
		mode = "auto"
	}
	light := o.Light
	switch strings.ToLower(strings.TrimSpace(env("PROBED_THEME"))) {
	case "light":
		light = true
	case "dark":
		light = false
	}
	switch strings.ToLower(strings.TrimSpace(o.Theme)) {
	case "light":
		light = true
	case "dark":
		light = false
	}
	dumb := env("TERM") == "dumb"
	res := Resolved{Profile: termenv.Ascii, Light: light}
	switch {
	case mode == "always":
		res.Color, res.Fancy = true, !o.Plain
		res.Profile = termenv.TrueColor
		if env("PROBED_COLOR_PROFILE") == "256" {
			res.Profile = termenv.ANSI256
		}
		return res
	case o.Plain || !o.TTY || dumb:
		return res
	}
	res.Fancy = true
	if mode == "never" || env("NO_COLOR") != "" {
		return res
	}
	res.Color = true
	ct := strings.ToLower(env("COLORTERM"))
	term := env("TERM")
	switch {
	case ct == "truecolor" || ct == "24bit" || strings.Contains(term, "direct") ||
		env("TERM_PROGRAM") == "iTerm.app" || env("TERM_PROGRAM") == "WezTerm" || env("TERM_PROGRAM") == "ghostty" ||
		strings.Contains(term, "kitty") || strings.Contains(term, "ghostty") || env("WT_SESSION") != "":
		res.Profile = termenv.TrueColor
	case strings.Contains(term, "256"):
		res.Profile = termenv.ANSI256
	default:
		res.Profile = termenv.ANSI256 // practically every terminal in use today
	}
	return res
}

// Setup applies a decision globally.
func Setup(r Resolved) {
	Color, Fancy, Light = r.Color, r.Fancy, r.Light
	p := r.Profile
	if !r.Color {
		p = termenv.Ascii
	}
	rend = newRenderer(io.Discard, p, !r.Light)
	applyPalette(r.Light)
}

// Style returns a new style bound to the active renderer.
func Style() lipgloss.Style { return rend.NewStyle() }

// Arctic Cyan / Midnight Indigo palette (explicit ANSI256 stops keep contrast crisp
// on 256-color SSH terminals). CText stays terminal default so primary text stays
// readable on any background even when OSC 11 detection is unavailable.
var (
	CText   lipgloss.TerminalColor = lipgloss.NoColor{}
	CCream  lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#E6F4F8", ANSI256: "255", ANSI: "15"}
	CKey    lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#94A3B8", ANSI256: "249", ANSI: "7"}
	CDim    lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#64748B", ANSI256: "244", ANSI: "8"}
	CBorder lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#334155", ANSI256: "239", ANSI: "8"}
	CEmpty  lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#3B4A5E", ANSI256: "240", ANSI: "8"}
	CChipBg lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#1E293B", ANSI256: "236", ANSI: "0"}
	CGood   lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#4ADE80", ANSI256: "78", ANSI: "2"}
	CWarn   lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#FBBF24", ANSI256: "214", ANSI: "3"}
	CBad    lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#F87171", ANSI256: "203", ANSI: "1"}
	CAccent lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#5CE1E6", ANSI256: "80", ANSI: "6"}
	CCyan   lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#7DD3FC", ANSI256: "117", ANSI: "6"}
	CInk    lipgloss.TerminalColor = lipgloss.CompleteColor{TrueColor: "#0B1120", ANSI256: "233", ANSI: "0"}
)

func applyPalette(light bool) {
	CText = lipgloss.NoColor{}
	if light {
		CCream = lipgloss.CompleteColor{TrueColor: "#0F172A", ANSI256: "234", ANSI: "0"}
		CKey = lipgloss.CompleteColor{TrueColor: "#475569", ANSI256: "240", ANSI: "8"}
		CDim = lipgloss.CompleteColor{TrueColor: "#64748B", ANSI256: "244", ANSI: "8"}
		CBorder = lipgloss.CompleteColor{TrueColor: "#CBD5E1", ANSI256: "250", ANSI: "7"}
		CEmpty = lipgloss.CompleteColor{TrueColor: "#CBD5E1", ANSI256: "251", ANSI: "7"}
		CChipBg = lipgloss.CompleteColor{TrueColor: "#E2E8F0", ANSI256: "254", ANSI: "7"}
		CGood = lipgloss.CompleteColor{TrueColor: "#15803D", ANSI256: "28", ANSI: "2"}
		CWarn = lipgloss.CompleteColor{TrueColor: "#B45309", ANSI256: "130", ANSI: "3"}
		CBad = lipgloss.CompleteColor{TrueColor: "#DC2626", ANSI256: "160", ANSI: "1"}
		CAccent = lipgloss.CompleteColor{TrueColor: "#0284C7", ANSI256: "31", ANSI: "6"}
		CCyan = lipgloss.CompleteColor{TrueColor: "#0369A1", ANSI256: "24", ANSI: "6"}
		CInk = lipgloss.CompleteColor{TrueColor: "#FFFFFF", ANSI256: "231", ANSI: "15"}
		gStart = Hex("#0F172A")
		gMid = Hex("#0284C7")
		gEnd = Hex("#4F46E5")
		rRed = Hex("#DC2626")
		rYellow = Hex("#D97706")
		rGreen = Hex("#15803D")
		brandANSI256 = []lipgloss.Color{"235", "24", "31", "32", "62"}
		return
	}
	CCream = lipgloss.CompleteColor{TrueColor: "#E6F4F8", ANSI256: "255", ANSI: "15"}
	CKey = lipgloss.CompleteColor{TrueColor: "#94A3B8", ANSI256: "249", ANSI: "7"}
	CDim = lipgloss.CompleteColor{TrueColor: "#64748B", ANSI256: "244", ANSI: "8"}
	CBorder = lipgloss.CompleteColor{TrueColor: "#334155", ANSI256: "239", ANSI: "8"}
	CEmpty = lipgloss.CompleteColor{TrueColor: "#3B4A5E", ANSI256: "240", ANSI: "8"}
	CChipBg = lipgloss.CompleteColor{TrueColor: "#1E293B", ANSI256: "236", ANSI: "0"}
	CGood = lipgloss.CompleteColor{TrueColor: "#4ADE80", ANSI256: "78", ANSI: "2"}
	CWarn = lipgloss.CompleteColor{TrueColor: "#FBBF24", ANSI256: "214", ANSI: "3"}
	CBad = lipgloss.CompleteColor{TrueColor: "#F87171", ANSI256: "203", ANSI: "1"}
	CAccent = lipgloss.CompleteColor{TrueColor: "#5CE1E6", ANSI256: "80", ANSI: "6"}
	CCyan = lipgloss.CompleteColor{TrueColor: "#7DD3FC", ANSI256: "117", ANSI: "6"}
	CInk = lipgloss.CompleteColor{TrueColor: "#0B1120", ANSI256: "233", ANSI: "0"}
	gStart = Hex("#E6F4F8")
	gMid = Hex("#5CE1E6")
	gEnd = Hex("#7C8CFF")
	rRed = Hex("#F87171")
	rYellow = Hex("#FBBF24")
	rGreen = Hex("#4ADE80")
	brandANSI256 = []lipgloss.Color{"195", "117", "80", "75", "105"}
}

func fg(c lipgloss.TerminalColor, s string) string {
	if !Color {
		return s
	}
	if _, ok := c.(lipgloss.NoColor); ok {
		return s
	}
	return rend.NewStyle().Foreground(c).Render(s)
}

func Bold(s string) string {
	if !Color {
		return s
	}
	return rend.NewStyle().Bold(true).Render(s)
}

// Dim is muted gray text.
func Dim(s string) string    { return fg(CDim, s) }
func Key(s string) string    { return fg(CKey, s) }
func Text(s string) string   { return fg(CText, s) }
func Green(s string) string  { return fg(CGood, s) }
func Yellow(s string) string { return fg(CWarn, s) }
func Red(s string) string    { return fg(CBad, s) }
func Cyan(s string) string   { return fg(CCyan, s) }
func Accent(s string) string { return fg(CAccent, s) }

// Value is bold primary text (values next to muted keys).
func Value(s string) string {
	if !Color {
		return s
	}
	if _, ok := CText.(lipgloss.NoColor); ok {
		return rend.NewStyle().Bold(true).Render(s)
	}
	return rend.NewStyle().Bold(true).Foreground(CText).Render(s)
}

// GradeHex is the color of a letter grade.
func GradeHex(g string) lipgloss.Color {
	if Light {
		switch {
		case strings.HasPrefix(g, "A"):
			return lipgloss.Color("#15803D")
		case g == "B":
			return lipgloss.Color("#0284C7")
		case g == "C":
			return lipgloss.Color("#B45309")
		case g == "D":
			return lipgloss.Color("#C2410C")
		case g == "F":
			return lipgloss.Color("#DC2626")
		}
		return lipgloss.Color("#64748B")
	}
	switch {
	case strings.HasPrefix(g, "A"):
		return lipgloss.Color("#4ADE80")
	case g == "B":
		return lipgloss.Color("#5CE1E6")
	case g == "C":
		return lipgloss.Color("#FBBF24")
	case g == "D":
		return lipgloss.Color("#FB923C")
	case g == "F":
		return lipgloss.Color("#F87171")
	}
	return lipgloss.Color("#64748B")
}

// GradeColor colors a letter grade.
func GradeColor(g string) string {
	if !Color {
		return g
	}
	return rend.NewStyle().Bold(true).Foreground(GradeHex(g)).Render(g)
}

// GradeBadge renders a grade as a colored pill: " A " on a tinted background.
func GradeBadge(g string) string {
	if !Color {
		return "[" + g + "]"
	}
	return rend.NewStyle().Bold(true).Foreground(CInk).Background(GradeHex(g)).Render(" " + g + " ")
}

// IsTTY reports whether f is a character device.
func IsTTY(f *os.File) bool {
	st, err := f.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// VisibleLen is the printable cell width of s ignoring ANSI escapes.
func VisibleLen(s string) int { return ansi.StringWidth(s) }

// Truncate cuts s to w visible cells (with an ellipsis), keeping escapes balanced.
func Truncate(s string, w int) string {
	if w <= 0 || VisibleLen(s) <= w {
		return s
	}
	out := ansi.Truncate(s, w, "…")
	if Color && strings.Contains(out, "\x1b[") {
		out += "\x1b[0m"
	}
	return out
}

// Pad right-pads s to w visible columns.
func Pad(s string, w int) string {
	if d := w - VisibleLen(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// PadLeft left-pads s to w visible columns.
func PadLeft(s string, w int) string {
	if d := w - VisibleLen(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

// Strip removes ANSI escapes.
func Strip(s string) string { return ansi.Strip(s) }

// Width clamps a terminal width to the layout range: never wider than MaxWidth so
// reports stay readable on wide monitors, and at most the terminal on narrow ones.
const (
	MaxWidth = 96
	MinWidth = 40
)

func Width(term int) int {
	if term <= 0 {
		term = 100
	}
	if term > MaxWidth {
		return MaxWidth
	}
	if term < MinWidth {
		return MinWidth
	}
	return term
}
