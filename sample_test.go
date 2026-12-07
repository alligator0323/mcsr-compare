package main

import (
	"context"
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func sampleSource(t *testing.T) *OfflineSource {
	t.Helper()
	ds, err := LoadSample()
	if err != nil {
		t.Fatal(err)
	}
	return NewOfflineSource(ds, nil)
}

func TestSampleKnownPlayers(t *testing.T) {
	got := sampleSource(t).KnownPlayers()
	if len(got) != 3 {
		t.Errorf("players = %v, want 3", got)
	}
}

// Expected values were computed independently from the three real match
// JSON documents in the sample file.
func TestSampleReports(t *testing.T) {
	src := sampleSource(t)
	ctx := context.Background()
	opt := Options{Matches: 10, FortressWindow: 30 * time.Second}

	inf, err := BuildReport(ctx, src, "infume", opt, nil) // lower case on purpose
	if err != nil {
		t.Fatal(err)
	}
	if inf.Nickname != "Infume" || inf.MatchesAnalyzed != 3 {
		t.Fatalf("infume: %+v", inf)
	}
	checks := []struct {
		m    Metric
		n    int
		mean float64
	}{
		{MetricBastion, 3, 142461},
		{MetricFortress, 3, 158612.6667},
		{MetricFortressToStronghold, 3, 193409.3333},
		{MetricStrongholdToEnd, 3, 25643},
		{MetricEndToDragon, 3, 43630.3333},
	}
	for _, c := range checks {
		s := inf.Metrics[c.m]
		if s.N != c.n || !near(s.MeanMs, c.mean) {
			t.Errorf("infume %s = %+v, want n=%d mean=%v", c.m, s, c.n, c.mean)
		}
	}
	if inf.DeathTotal != 0 {
		t.Errorf("infume deaths = %d (death_spawnpoint must not count)", inf.DeathTotal)
	}

	ls, err := BuildReport(ctx, src, "like_stars", opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ls.MatchesAnalyzed != 2 {
		t.Fatalf("like_stars analysed %d matches", ls.MatchesAnalyzed)
	}
	if s := ls.Metrics[MetricBastion]; s.N != 2 || !near(s.MeanMs, 148917.5) {
		t.Errorf("like_stars bastion = %+v", s)
	}
	if s := ls.Metrics[MetricFortress]; s.N != 2 || !near(s.MeanMs, 147375.5) {
		t.Errorf("like_stars fortress = %+v", s)
	}
	if s := ls.Metrics[MetricFortressToStronghold]; s.N != 1 || !near(s.MeanMs, 167594) {
		t.Errorf("like_stars fortress->stronghold = %+v", s)
	}
	if s := ls.Metrics[MetricStrongholdToEnd]; s.N != 1 || !near(s.MeanMs, 32337) {
		t.Errorf("like_stars stronghold->end = %+v", s)
	}
	if s := ls.Metrics[MetricEndToDragon]; s.N != 0 {
		t.Errorf("like_stars never killed the dragon here: %+v", s)
	}
	if ls.DeathTotal != 1 || ls.Deaths[SplitTravel] != 1 {
		t.Errorf("like_stars deaths = %v (total %d), want one travel death", ls.Deaths, ls.DeathTotal)
	}
}

func TestOfflineUnknownPlayer(t *testing.T) {
	_, err := sampleSource(t).ResolveUser(context.Background(), "nobody")
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCompareRejectsSamePlayer(t *testing.T) {
	_, err := CompareNames(context.Background(), sampleSource(t), "Infume", " infume", Options{}, true, nil)
	if err == nil {
		t.Error("expected an error when both names are the same player")
	}
}

func TestSampleHeadToHead(t *testing.T) {
	cmp, err := CompareNames(context.Background(), sampleSource(t), "Infume", "like_stars", Options{}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := HeadToHead{Season: 12, Total: 2, WinsA: 2, WinsB: 0, Draws: 0}
	if cmp.HeadToHead == nil || *cmp.HeadToHead != want {
		t.Errorf("head-to-head = %+v, want %+v", cmp.HeadToHead, want)
	}

	// Reversed order flips the sides.
	rev, err := CompareNames(context.Background(), sampleSource(t), "like_stars", "Infume", Options{}, true, nil)
	if err != nil || rev.HeadToHead == nil || rev.HeadToHead.WinsA != 0 || rev.HeadToHead.WinsB != 2 {
		t.Errorf("reversed head-to-head = %+v (%v)", rev.HeadToHead, err)
	}

	// A season in which they did not meet.
	off := sampleSource(t)
	a, _ := off.ResolveUser(context.Background(), "Infume")
	b, _ := off.ResolveUser(context.Background(), "like_stars")
	if h, _ := off.Versus(context.Background(), a.UUID, b.UUID, 11); h.Total != 0 {
		t.Errorf("season 11 should be empty, got %+v", h)
	}
}
