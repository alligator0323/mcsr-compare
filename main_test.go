package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runCLI(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestCompareOffline(t *testing.T) {
	code, out, errs := runCLI("compare", "-offline", "-cache", "none", "Infume", "like_stars")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	for _, want := range []string{"Infume", "like_stars", "2:38.6 (n=3)", "2:27.4 (n=2)", "Travel to coordinates", "Total deaths", "Infume 2 - 0 like_stars", "Head-to-head, season 12"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestFlagsMayFollowPlayers(t *testing.T) {
	code, out, errs := runCLI("compare", "Infume", "like_stars", "-offline", "-cache", "none", "-stat", "median")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	if !strings.Contains(out, "Statistic: median") {
		t.Errorf("median not selected:\n%s", out)
	}
}

func TestCompareJSON(t *testing.T) {
	code, out, errs := runCLI("compare", "-offline", "-cache", "none", "-json", "Infume", "FlaxyB")
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errs)
	}
	var cmp Comparison
	if err := json.Unmarshal([]byte(out), &cmp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !cmp.Offline {
		t.Error("offline flag not set in JSON")
	}
}

func TestUsageErrors(t *testing.T) {
	if code, _, _ := runCLI(); code != 2 {
		t.Errorf("no args: exit %d, want 2", code)
	}
	if code, _, _ := runCLI("compare", "-offline", "OnlyOne"); code != 2 {
		t.Errorf("one player: exit %d, want 2", code)
	}
	if code, _, _ := runCLI("compare", "-offline", "-stat", "mode", "A", "B"); code != 2 {
		t.Errorf("bad stat: exit %d, want 2", code)
	}
	if code, _, _ := runCLI("bogus"); code != 2 {
		t.Errorf("unknown command: exit %d, want 2", code)
	}
	if code, _, _ := runCLI("compare", "-offline", "-cache", "none", "Infume", "nobody"); code != 1 {
		t.Errorf("unknown player: exit %d, want 1", code)
	}
}
