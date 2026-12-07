package main

import (
	"math"
	"testing"
	"time"
)

func ev(uuid string, t int64, typ string) TimelineEvent {
	return TimelineEvent{UUID: uuid, Time: t, Type: typ}
}

func TestExtractRunSplitsAndDeaths(t *testing.T) {
	m := &Match{ID: 1, Players: []MatchPlayer{{UUID: "a"}, {UUID: "b"}}, Timelines: []TimelineEvent{
		ev("a", 100000, EvNetherEnter),
		ev("a", 90000, EvDeath),  // before the nether: overworld
		ev("a", 120000, EvDeath), // in the nether, no structure yet
		ev("a", 150000, EvBastionEnter),
		ev("a", 160000, EvDeath), // bastion
		ev("a", 280000, EvFortressEnter),
		ev("a", 290000, EvDeath),      // fortress
		ev("a", 300000, EvDeathSpawn), // deliberate reset: must be ignored
		ev("a", 380000, EvBlind),
		ev("a", 400000, EvDeath), // travel
		ev("a", 500000, EvStrongholdEnter),
		ev("a", 510000, EvDeath), // stronghold
		ev("a", 520000, EvEndEnter),
		ev("a", 530000, EvDeath), // end
		ev("a", 560000, EvDragonDeath),
		ev("b", 1000, EvNetherEnter),
		ev("b", 2000, EvDeath),
	}}
	run := ExtractRun(m, "a")

	wantSplits := map[Metric]int64{
		MetricFortress:          130000, // bastion 150000 -> fortress 280000
		MetricFortressToStronghold: 220000, // fortress 280000 -> stronghold 500000
		MetricStrongholdToEnd:   20000,
		MetricEndToDragon:       40000,
	}
	for metric, want := range wantSplits {
		if got, ok := run.Splits[metric]; !ok || got != want {
			t.Errorf("%s = %d (present=%v), want %d", metric, got, ok, want)
		}
	}
	wantDeaths := []DeathSplit{SplitOverworld, SplitNether, SplitBastion, SplitFortress, SplitTravel, SplitStronghold, SplitEnd}
	if len(run.Deaths) != len(wantDeaths) {
		t.Fatalf("deaths = %v, want %v", run.Deaths, wantDeaths)
	}
	for i := range wantDeaths {
		if run.Deaths[i] != wantDeaths[i] {
			t.Errorf("death %d = %s, want %s", i, run.Deaths[i], wantDeaths[i])
		}
	}
}

func TestExtractRunIgnoresImpossibleOrderings(t *testing.T) {
	m := &Match{ID: 2, Players: []MatchPlayer{{UUID: "a"}}, Timelines: []TimelineEvent{
		ev("a", 100000, EvNetherEnter),
		ev("a", 50000, EvFortressEnter), // before entering the nether: bogus
		ev("a", 300000, EvEndEnter),
		ev("a", 200000, EvDragonDeath), // before end enter: bogus
	}}
	run := ExtractRun(m, "a")
	if len(run.Splits) != 0 {
		t.Errorf("expected no splits, got %v", run.Splits)
	}
}

func TestPlayerForfeited(t *testing.T) {
	withEvent := &Match{Forfeited: true, Players: []MatchPlayer{{UUID: "a"}, {UUID: "b"}}, Timelines: []TimelineEvent{
		ev("b", 260000, EvForfeit),
	}}
	if withEvent.PlayerForfeited("a") {
		t.Error("a did not forfeit; only b has a forfeit event")
	}
	if !withEvent.PlayerForfeited("b") {
		t.Error("b forfeited")
	}

	noEvent := &Match{Forfeited: true, Players: []MatchPlayer{{UUID: "a"}, {UUID: "b"}}}
	noEvent.Result.UUID = "a" // a won, so b must be the one who forfeited
	if noEvent.PlayerForfeited("a") || !noEvent.PlayerForfeited("b") {
		t.Error("fallback should blame the player who did not win")
	}

	normal := &Match{Players: []MatchPlayer{{UUID: "a"}}}
	if normal.PlayerForfeited("a") {
		t.Error("ordinary match is not a forfeit")
	}
}

func TestForfeitsAreCountedPerPlayer(t *testing.T) {
	m := &Match{ID: 3, Forfeited: true, Players: []MatchPlayer{{UUID: "a"}, {UUID: "b"}}, Timelines: []TimelineEvent{
		ev("a", 100000, EvNetherEnter),
		ev("a", 150000, EvBastionEnter), // bastion first, so the fortress entry counts
		ev("a", 250000, EvFortressEnter),
		ev("b", 100000, EvNetherEnter),
		ev("b", 260000, EvForfeit),
	}}
	ua := User{UUID: "a", Nickname: "A"}
	ub := User{UUID: "b", Nickname: "B"}

	ra := Aggregate(ua, []*Match{m}, Options{})
	rb := Aggregate(ub, []*Match{m}, Options{})
	if ra.Forfeits != 0 || rb.Forfeits != 1 {
		t.Errorf("forfeits a=%d b=%d, want 0 and 1", ra.Forfeits, rb.Forfeits)
	}
	if ra.Metrics[MetricFortress].N != 1 || ra.Metrics[MetricEndToDragon].N != 0 {
		t.Errorf("unexpected metrics: %+v", ra.Metrics)
	}

	ra = Aggregate(ua, []*Match{m}, Options{SkipForfeits: true})
	rb = Aggregate(ub, []*Match{m}, Options{SkipForfeits: true})
	if ra.MatchesAnalyzed != 1 || rb.MatchesAnalyzed != 0 || rb.MatchesSkipped != 1 {
		t.Errorf("skip-forfeits: a analysed=%d, b analysed=%d skipped=%d", ra.MatchesAnalyzed, rb.MatchesAnalyzed, rb.MatchesSkipped)
	}
}

func TestAggregateSkipsUnusableMatches(t *testing.T) {
	u := User{UUID: "a", Nickname: "A"}
	good := &Match{ID: 1, Players: []MatchPlayer{{UUID: "a"}}, Timelines: []TimelineEvent{ev("a", 1, EvNetherEnter)}}
	decayed := &Match{ID: 2, Decayed: true, Players: []MatchPlayer{{UUID: "a"}}, Timelines: []TimelineEvent{ev("a", 1, EvNetherEnter)}}
	empty := &Match{ID: 3, Players: []MatchPlayer{{UUID: "a"}}}
	other := &Match{ID: 4, Players: []MatchPlayer{{UUID: "z"}}, Timelines: []TimelineEvent{ev("z", 1, EvNetherEnter)}}
	rep := Aggregate(u, []*Match{good, decayed, empty, other, nil}, Options{})
	if rep.MatchesAnalyzed != 1 || rep.MatchesSkipped != 4 {
		t.Errorf("analysed=%d skipped=%d", rep.MatchesAnalyzed, rep.MatchesSkipped)
	}
}

func TestSummarize(t *testing.T) {
	s := Summarize([]float64{1000, 2000, 3000, 10000})
	if s.N != 4 || s.MeanMs != 4000 || s.MedianMs != 2500 {
		t.Errorf("got %+v", s)
	}
	if got := Summarize(nil); got.N != 0 {
		t.Errorf("empty summary = %+v", got)
	}
}

func TestBastionAndFortressFilter(t *testing.T) {
	mk := func(id int, bastion, fortress int64) *Match {
		evs := []TimelineEvent{ev("a", 100000, EvNetherEnter), ev("a", fortress, EvFortressEnter)}
		if bastion > 0 {
			evs = append(evs, ev("a", bastion, EvBastionEnter))
		}
		return &Match{ID: id, Players: []MatchPlayer{{UUID: "a"}}, Timelines: evs}
	}
	matches := []*Match{
		mk(1, 150000, 300000), // fortress 150 s after bastion: kept everywhere
		mk(2, 150000, 170000), // 20 s after bastion: out of fortress only
		mk(3, 150000, 180000), // exactly 30 s after: out of fortress only
		mk(4, 150000, 180001), // just over 30 s: kept everywhere
		mk(5, 200000, 150000), // fortress first: out of fortress and bastion
		mk(6, 0, 160000),      // fortress but never a bastion: out of fortress
	}
	u := User{UUID: "a", Nickname: "A"}
	opt := Options{FortressWindow: 30 * time.Second}

	rep := Aggregate(u, matches, opt)
	f := rep.Metrics[MetricFortress]
	if f.N != 2 || f.Excluded != 4 {
		t.Errorf("fortress n=%d excluded=%d, want 2 and 4", f.N, f.Excluded)
	}
	if want := (150000.0 + 30001.0) / 2; f.MeanMs != want { // bastion -> fortress intervals
		t.Errorf("fortress mean = %v, want %v", f.MeanMs, want)
	}
	if rep.FortressFirst != 2 || rep.FortressSoon != 2 {
		t.Errorf("fortressFirst=%d fortressSoon=%d, want 2 and 2", rep.FortressFirst, rep.FortressSoon)
	}
	b := rep.Metrics[MetricBastion]
	if b.N != 4 || b.Excluded != 1 || b.MeanMs != 150000 {
		t.Errorf("bastion = %+v, want n=4 excluded=1 mean=150000", b)
	}

	opt.NoFortressFilter = true
	got := Aggregate(u, matches, opt)
	if f := got.Metrics[MetricFortress]; f.N != 4 || f.Excluded != 0 {
		t.Errorf("filter disabled, fortress: %+v", f)
	}
	if b := got.Metrics[MetricBastion]; b.N != 5 || b.Excluded != 0 {
		t.Errorf("filter disabled, bastion: %+v", b)
	}
}

func TestFortressFirstRunKeepsOtherSplitsAndDeaths(t *testing.T) {
	m := &Match{ID: 7, Players: []MatchPlayer{{UUID: "a"}}, Timelines: []TimelineEvent{
		ev("a", 100000, EvNetherEnter),
		ev("a", 150000, EvFortressEnter),
		ev("a", 250000, EvBastionEnter),
		ev("a", 300000, EvDeath),
		ev("a", 400000, EvBlind),
		ev("a", 460000, EvStrongholdEnter),
	}}
	rep := Aggregate(User{UUID: "a", Nickname: "A"}, []*Match{m}, Options{FortressWindow: 30 * time.Second})
	if rep.Metrics[MetricFortress].N != 0 || rep.Metrics[MetricBastion].N != 0 {
		t.Errorf("fortress-first run should be out of both averages: %+v", rep.Metrics)
	}
	if rep.Metrics[MetricFortressToStronghold].N != 1 || rep.DeathTotal != 1 { // fortress 150000 -> stronghold 460000
		t.Errorf("other splits and deaths must still count: %+v deaths=%d", rep.Metrics, rep.DeathTotal)
	}
}

func TestQuantile(t *testing.T) {
	if got := quantile([]float64{1, 2, 3, 4, 5}, 0.5); got != 3 {
		t.Errorf("median = %v", got)
	}
	if got := quantile([]float64{0, 10}, 0.25); math.Abs(got-2.5) > 1e-9 {
		t.Errorf("q25 = %v", got)
	}
}

func TestLatestSeason(t *testing.T) {
	mk := func(id, season int) *Match {
		return &Match{ID: id, Season: season, Players: []MatchPlayer{{UUID: "a"}}, Timelines: []TimelineEvent{ev("a", 1, EvNetherEnter)}}
	}
	rep := Aggregate(User{UUID: "a", Nickname: "A"}, []*Match{mk(1, 11), mk(2, 12), mk(3, 10)}, Options{})
	if rep.LatestSeason != 12 {
		t.Errorf("LatestSeason = %d, want 12", rep.LatestSeason)
	}
}

// A death inside a split removes that run from that split's average only.
func TestDeathExcludesOnlyItsOwnSplit(t *testing.T) {
	base := func(deathAt int64) *Match {
		evs := []TimelineEvent{
			ev("a", 100000, EvNetherEnter),
			ev("a", 150000, EvBastionEnter),
			ev("a", 300000, EvFortressEnter),
			ev("a", 400000, EvBlind),
			ev("a", 500000, EvStrongholdEnter),
			ev("a", 520000, EvEndEnter),
			ev("a", 560000, EvDragonDeath),
		}
		if deathAt > 0 {
			evs = append(evs, ev("a", deathAt, EvDeath))
		}
		return &Match{ID: 1, Players: []MatchPlayer{{UUID: "a"}}, Timelines: evs}
	}
	all := []Metric{MetricBastion, MetricFortress, MetricFortressToStronghold, MetricStrongholdToEnd, MetricEndToDragon}
	cases := []struct {
		name     string
		deathAt  int64
		excluded Metric // "" means no metric is affected
	}{
		{"no death", 0, ""},
		{"overworld death", 50000, MetricBastion},
		{"nether death", 120000, MetricBastion},
		{"bastion death", 160000, MetricFortress},
		{"fortress death", 350000, MetricFortressToStronghold},
		{"travel death", 450000, MetricFortressToStronghold},
		{"stronghold death", 510000, MetricStrongholdToEnd},
		{"end death", 540000, MetricEndToDragon},
	}
	opt := Options{FortressWindow: 30 * time.Second}
	for _, c := range cases {
		rep := Aggregate(User{UUID: "a", Nickname: "A"}, []*Match{base(c.deathAt)}, opt)
		for _, metric := range all {
			s := rep.Metrics[metric]
			wantN, wantEx := 1, 0
			if metric == c.excluded {
				wantN, wantEx = 0, 1
			}
			if s.N != wantN || s.ExcludedByDeath != wantEx {
				t.Errorf("%s: %s n=%d excludedByDeath=%d, want n=%d excludedByDeath=%d", c.name, metric, s.N, s.ExcludedByDeath, wantN, wantEx)
			}
		}
		if c.deathAt > 0 && rep.DeathTotal != 1 {
			t.Errorf("%s: the death must still be counted in the distribution", c.name)
		}
	}
}
