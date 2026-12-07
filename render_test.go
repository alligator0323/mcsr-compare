package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestFormatMs(t *testing.T) {
	cases := map[float64]string{0: "0:00.0", 61234: "1:01.2", 301073.67: "5:01.1", 59960: "1:00.0"}
	for in, want := range cases {
		if got := FormatMs(in); got != want {
			t.Errorf("FormatMs(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatDiffMs(t *testing.T) {
	cases := map[float64]string{-30800: "-0:30.8", 62000: "+1:02.0", 40: "0:00.0"}
	for in, want := range cases {
		if got := FormatDiffMs(in); got != want {
			t.Errorf("FormatDiffMs(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderTableAligns(t *testing.T) {
	var buf bytes.Buffer
	RenderTable(&buf, []string{"A", "Longer"}, [][]string{{"x", "y"}, {"wide cell", "z"}})
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("got %d lines:\n%s", len(lines), buf.String())
	}
	for _, l := range lines {
		if len(l) != len(lines[0]) {
			t.Errorf("ragged table:\n%s", buf.String())
			break
		}
	}
}
