package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	off := sampleSource(t)
	s := NewServer(off, Options{Matches: 10}, true, off.KnownPlayers())
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func TestServerServesEmbeddedUI(t *testing.T) {
	ts := testServer(t)
	for path, want := range map[string]string{"/": "Split compare", "/app.js": "api/compare", "/style.css": "--p1"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("%s: status %d, missing %q", path, resp.StatusCode, want)
		}
	}
}

func TestServerCompare(t *testing.T) {
	ts := testServer(t)
	resp, err := http.Get(ts.URL + "/api/compare?p1=Infume&p2=like_stars")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var cmp Comparison
	if err := json.NewDecoder(resp.Body).Decode(&cmp); err != nil {
		t.Fatal(err)
	}
	if cmp.Players[0].Nickname != "Infume" || cmp.Players[1].Nickname != "like_stars" {
		t.Errorf("players: %q, %q", cmp.Players[0].Nickname, cmp.Players[1].Nickname)
	}
	if got := cmp.Players[0].Metrics[MetricFortress].N; got != 3 {
		t.Errorf("fortress n = %d, want 3", got)
	}
	if cmp.HeadToHead == nil || cmp.HeadToHead.WinsA != 2 || cmp.HeadToHead.Season != 12 {
		t.Errorf("head-to-head = %+v", cmp.HeadToHead)
	}
	if len(cmp.Metrics) != 5 || len(cmp.Splits) != 7 {
		t.Errorf("labels: %d metrics, %d splits", len(cmp.Metrics), len(cmp.Splits))
	}
}

func TestServerErrors(t *testing.T) {
	ts := testServer(t)
	cases := map[string]int{
		"/api/compare?p1=Infume":                   http.StatusBadRequest,
		"/api/compare?p1=Infume&p2=Infume":         http.StatusBadRequest,
		"/api/compare?p1=Infume&p2=like_stars&matches=abc": http.StatusBadRequest,
		"/api/compare?p1=Infume&p2=like_stars&matches=101": http.StatusBadRequest,
		"/api/compare?p1=Infume&p2=like_stars&matches=100": http.StatusOK,
		"/api/compare?p1=Infume&p2=nobody":         http.StatusNotFound,
	}
	for url, want := range cases {
		resp, err := http.Get(ts.URL + url)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: status %d, want %d", url, resp.StatusCode, want)
		}
	}
}

func TestPickRandom(t *testing.T) {
	pool := []LeaderPlayer{{Nickname: "a"}, {Nickname: "b"}, {Nickname: "c"}}
	reverse := func(n int) []int {
		p := make([]int, n)
		for i := range p {
			p[i] = n - 1 - i
		}
		return p
	}
	got := pickRandom(pool, 2, reverse)
	if len(got) != 2 || got[0].Nickname != "c" || got[1].Nickname != "b" {
		t.Errorf("got %+v", got)
	}
	if all := pickRandom(pool, 10, reverse); len(all) != 3 {
		t.Errorf("asking for more than the pool should return the pool, got %d", len(all))
	}
}

func TestServerRandomPlayers(t *testing.T) {
	ts := testServer(t)
	resp, err := http.Get(ts.URL + "/api/players/random")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var body struct {
		Players  []LeaderPlayer `json:"players"`
		PoolSize int            `json:"poolSize"`
		Offline  bool           `json:"offline"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Players) != 3 || body.PoolSize != 3 || !body.Offline {
		t.Errorf("offline sample should give its 3 players: %+v", body)
	}
}

func TestWebMatchCapKeepsOneComparisonUnderRateLimit(t *testing.T) {
	// Two uncached comparisons in a row must fit in the limiter's 450-request window.
	if got := worstCaseRequests(webMaxMatches); got*2 > 450 {
		t.Errorf("worst case for %d matches is %d requests; too many for the rate limit", webMaxMatches, got)
	}
	if got := worstCaseRequests(100); got != 209 {
		t.Errorf("worstCaseRequests(100) = %d, want 209", got)
	}
	s := NewServer(sampleSource(t), Options{Matches: 400}, true, nil)
	if s.opt.Matches != webMaxMatches {
		t.Errorf("default matches = %d, want it clamped to %d", s.opt.Matches, webMaxMatches)
	}
}
