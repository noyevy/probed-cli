package netbench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestMirrorsSane(t *testing.T) {
	ids := map[string]bool{}
	regions := map[string]int{}
	for _, m := range Mirrors {
		if ids[m.ID] {
			t.Fatalf("duplicate id %s", m.ID)
		}
		ids[m.ID] = true
		if m.Host == "" || m.DL == "" || m.Loc == "" || m.City == "" || m.Region == "" {
			t.Fatalf("incomplete mirror %+v", m)
		}
		if !strings.Contains(m.DL, m.Host) {
			t.Fatalf("%s: DL host mismatch", m.ID)
		}
		regions[m.Region]++
	}
	for _, r := range []string{"RU", "EU", "US", "AS"} {
		if regions[r] == 0 {
			t.Fatalf("no mirrors in %s", r)
		}
	}
}

func TestPickSpeedTargets(t *testing.T) {
	ts := []Target{
		{ID: "waw1", Loc: "WAW", Region: "EU", DL: "x", UL: "y"},
		{ID: "waw2", Loc: "WAW", Region: "EU", DL: "x", UL: "y"},
		{ID: "msk", Loc: "MSK", Region: "RU", DL: "x"},
		{ID: "cf", Loc: "CF", Region: "ANY", DL: "x", UL: "y", Anycast: true},
		{ID: "dead", Loc: "SIN", Region: "AS", DL: "x"},
	}
	idle := map[string]float64{"waw1": 3, "waw2": 4, "msk": 50, "cf": 2}
	dl, ul := PickSpeedTargets(ts, idle, true)
	if len(dl) != 4 || len(ul) != 3 {
		t.Fatalf("full dl=%v ul=%v", dl, ul)
	}
	dl, ul = PickSpeedTargets(ts, idle, false)
	if len(dl) != 2 || dl[0].ID != "waw1" || dl[1].ID != "msk" || len(ul) != 1 {
		t.Fatalf("quick dl=%v ul=%v", dl, ul)
	}
}

func TestNearestAndBloat(t *testing.T) {
	ts := []Target{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	ps := []Ping{{ID: "a", Recv: 1, P50: 30}, {ID: "b", Recv: 0}, {ID: "c", Recv: 3, P50: 5}}
	n := Nearest(ts, ps)
	if n[0].ID != "c" || n[1].ID != "a" || n[2].ID != "b" {
		t.Fatalf("%v", n)
	}
	if BloatGrade(1) != "A+" || BloatGrade(1000) != "F" {
		t.Fatal("bloat grade")
	}
}

func TestSuiteDoesNotFakeBloatGradeOnSpeedErrors(t *testing.T) {
	// Server returns HTTP 500 for download/upload so speed tests fail while TCP ping succeeds.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, portStr, _ := strings.Cut(u.Host, ":")
	port, _ := strconv.Atoi(portStr)
	targets := []Target{{ID: "err-srv", Loc: "TST", City: "Test", CC: "DE", Region: "EU", Host: host, Port: port, DL: srv.URL, UL: srv.URL}}

	res := Suite(context.Background(), SuiteOptions{Targets: targets})
	if len(res.Speeds) == 0 {
		t.Fatal("expected attempted speed tests")
	}
	if res.BloatGrade != "" {
		t.Fatalf("expected empty BloatGrade when speed/bloat failed, got %q (bloat=%.1f)", res.BloatGrade, res.BloatMs)
	}
	if res.BestDL != 0 || res.BestUL != 0 {
		t.Fatalf("expected 0 BestDL/BestUL on failed tests, got dl=%.1f ul=%.1f", res.BestDL, res.BestUL)
	}
}

func TestUploadCompletesOnModerateLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 64<<10)
		for {
			if _, err := r.Body.Read(buf); err != nil {
				break
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, portStr, _ := strings.Cut(u.Host, ":")
	port, _ := strconv.Atoi(portStr)
	target := Target{ID: "ul-ok", Loc: "TST", City: "Test", CC: "DE", Region: "EU", Host: host, Port: port, UL: srv.URL}

	s := Run(context.Background(), target, true, SpeedOptions{Streams: 2, Duration: 1500 * 1e6, Warmup: 200 * 1e6, MaxBytes: 64 << 20})
	if s.Error != "" || s.Mbps <= 0 {
		t.Fatalf("expected clean upload speed, got err=%q mbps=%.1f", s.Error, s.Mbps)
	}
}

func TestUploadRollbackOnHTTP429(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 64<<10)
		for {
			if _, err := r.Body.Read(buf); err != nil {
				break
			}
		}
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, portStr, _ := strings.Cut(u.Host, ":")
	port, _ := strconv.Atoi(portStr)
	target := Target{ID: "ul-429", Loc: "TST", City: "Test", CC: "DE", Region: "EU", Host: host, Port: port, UL: srv.URL}

	s := Run(context.Background(), target, true, SpeedOptions{Streams: 2, Duration: 1500 * 1e6, Warmup: 200 * 1e6, MaxBytes: 64 << 20})
	if s.Error == "" || s.Bytes != 0 || s.Mbps != 0 {
		t.Fatalf("expected rolled-back error on HTTP 429, got err=%q bytes=%d mbps=%.1f", s.Error, s.Bytes, s.Mbps)
	}
}
