package main

import (
	"testing"
	"time"
)

func TestParseArgs(t *testing.T) {
	o, err := parseArgs(nil)
	if err != nil || o.profile != "quick" || o.jsonOut != "" {
		t.Fatalf("%+v %v", o, err)
	}
	o, err = parseArgs([]string{"--full", "--only", "cpu,net", "--json", "--md", "r.md"})
	if err != nil || o.profile != "full" || !o.only["cpu"] || o.only["disk"] || o.jsonOut != "-" || o.mdOut != "r.md" {
		t.Fatalf("%+v %v", o, err)
	}
	o, err = parseArgs([]string{"--duration", "10m"})
	if err != nil || o.profile != "long" || o.duration != 10*time.Minute {
		t.Fatalf("%+v %v", o, err)
	}
	o, err = parseArgs([]string{"--long"})
	if err != nil || o.duration != 2*time.Hour {
		t.Fatalf("%+v %v", o, err)
	}
	o, err = parseArgs([]string{"--json=-", "--plain"})
	if err != nil || o.jsonOut != "-" || !o.plain {
		t.Fatalf("%+v %v", o, err)
	}
	for in, want := range map[string]string{"--color": "always", "--color=never": "never", "--no-color": "never", "--plain": "auto"} {
		o, err = parseArgs([]string{in})
		if err != nil || o.color != want {
			t.Errorf("%s: %+v %v", in, o, err)
		}
	}
	o, err = parseArgs([]string{"--color", "always", "--render", "r.json"})
	if err != nil || o.color != "always" || o.render != "r.json" {
		t.Fatalf("%+v %v", o, err)
	}
	for _, bad := range [][]string{{"--color=rainbow"}, {"--render"}, {"--full", "--long"}, {"--only", "gpu"}, {"--json", "--md"}, {"--quick", "--duration", "5m"}, {"--wat"}, {"--duration", "1s"}} {
		if _, err := parseArgs(bad); err == nil {
			t.Errorf("%v: expected error", bad)
		}
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"10m": 10 * time.Minute, "2h": 2 * time.Hour, "1d": 24 * time.Hour, "90": 90 * time.Second} {
		if got, err := parseDuration(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
}

func TestVerboseFlag(t *testing.T) {
	for _, a := range []string{"-v", "--verbose"} {
		o, err := parseArgs([]string{a})
		if err != nil || !o.verbose {
			t.Fatalf("%s: %+v %v", a, o, err)
		}
	}
	if o, _ := parseArgs([]string{"-V"}); !o.version || o.verbose {
		t.Fatalf("-V must stay --version")
	}
}

func TestIPMaskFlags(t *testing.T) {
	o, err := parseArgs(nil)
	if err != nil || !o.hideIP {
		t.Fatalf("hideIP should default to true: %+v %v", o, err)
	}
	o, err = parseArgs([]string{"--show-ip"})
	if err != nil || o.hideIP {
		t.Fatalf("--show-ip should disable hideIP: %+v %v", o, err)
	}
	o, err = parseArgs([]string{"--show-ip", "--hide-ip"})
	if err != nil || !o.hideIP {
		t.Fatalf("--hide-ip should re-enable hideIP: %+v %v", o, err)
	}
}

func TestIPRegionProfileAndStackFlags(t *testing.T) {
	for _, flag := range []string{"--ip", "--region", "-i"} {
		o, err := parseArgs([]string{flag})
		if err != nil || o.profile != "ip" || !o.only["ip"] || o.want("cpu") {
			t.Fatalf("%s: %+v %v", flag, o, err)
		}
	}
	o, err := parseArgs([]string{"--ip", "-4", "--proxy", "socks5://127.0.0.1:1080"})
	if err != nil || o.ipVer != "v4" || o.proxy != "socks5://127.0.0.1:1080" {
		t.Fatalf("stack/proxy flags: %+v %v", o, err)
	}
	if _, err := parseArgs([]string{"-4", "-6"}); err == nil {
		t.Fatal("-4 and -6 should be mutually exclusive")
	}
}

func TestFlagEdgeCases(t *testing.T) {
	o, err := parseArgs([]string{"--plain=false", "--hide-ip=false", "--verbose=false"})
	if err != nil || o.plain || o.hideIP || o.verbose {
		t.Fatalf("=false on bool flags failed: %+v %v", o, err)
	}
	for _, bad := range [][]string{
		{"--plain=maybe"},
		{"---quick"},
		{"--only="},
		{"--render="},
		{"--duration", "1d_junk_d"},
		{"--duration", "200000d"},
		{"--duration", "9999999999999"},
		{"--mem-max-pct", "95"},
		{"--mem-max-pct", "-5"},
	} {
		if _, err := parseArgs(bad); err == nil {
			t.Errorf("%v: expected error", bad)
		}
	}
	om, err := parseArgs([]string{"--only", "ram,disk", "--mem-max-pct", "0"})
	if err != nil || !om.only["mem"] || !om.only["disk"] || om.memPct != -1 {
		t.Fatalf("mem flags failed: %+v %v", om, err)
	}
	om2, err := parseArgs([]string{"--mem-max-pct", "50%"})
	if err != nil || om2.memPct != 50 {
		t.Fatalf("mem-max-pct=50%% failed: %+v %v", om2, err)
	}
}
