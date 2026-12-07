package main

import (
	"math"
	"sort"
	"strings"
	"time"
)

// Metric identifies one of the four timing comparisons.
type Metric string

const (
	MetricBastion           Metric = "bastion_enter"
	MetricFortress          Metric = "bastion_to_fortress"
	MetricFortressToStronghold Metric = "fortress_to_stronghold"
	MetricStrongholdToEnd   Metric = "stronghold_to_end"
	MetricEndToDragon       Metric = "end_to_dragon"
)

// DeathSplit is the part of a run in which a death happened.
type DeathSplit string

const (
	SplitOverworld  DeathSplit = "overworld"
	SplitNether     DeathSplit = "nether"
	SplitBastion    DeathSplit = "bastion"
	SplitFortress   DeathSplit = "fortress"
	SplitTravel     DeathSplit = "travel"
	SplitStronghold DeathSplit = "stronghold"
	SplitEnd        DeathSplit = "end"
)

// Label pairs a stable key with a human readable name.
type Label struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// MetricInfo lists the timing metrics in display order.
var MetricInfo = []Label{
	{string(MetricBastion), "Bastion enter (from match start)"},
	{string(MetricFortress), "Bastion enter to fortress enter"},
	{string(MetricFortressToStronghold), "Fortress enter to stronghold enter"},
	{string(MetricStrongholdToEnd), "Stronghold enter to end enter"},
	{string(MetricEndToDragon), "End enter to dragon death"},
}

// SplitInfo lists the death splits in the order a run progresses through them.
var SplitInfo = []Label{
	{string(SplitOverworld), "Overworld"},
	{string(SplitNether), "Nether"},
	{string(SplitBastion), "Bastion"},
	{string(SplitFortress), "Fortress"},
	{string(SplitTravel), "Travel to coordinates"},
	{string(SplitStronghold), "Stronghold"},
	{string(SplitEnd), "End"},
}

// Options controls how matches are selected and analysed.
type Options struct {
	Matches          int           // most recent ranked matches per player
	SkipForfeits     bool          // ignore matches the player themselves forfeited
	NoFortressFilter bool          // keep fortress entries that fall inside the exclusion window
	FortressWindow   time.Duration // fortress reached before, or within this long after, bastion entry is excluded
}

// Run holds everything extracted for one player from one match.
type Run struct {
	MatchID    int
	Splits     map[Metric]int64 // milliseconds
	Deaths     []DeathSplit
	Bastion     int64 // bastion enter time (ms since match start), valid when HasBastion
	HasBastion  bool
	Fortress    int64 // fortress enter time (ms since match start), valid when HasFortress
	HasFortress bool
}

// milestones are the events that decide which split a death belongs to.
// Later entries win when several happen at the same millisecond.
var milestones = []struct {
	event string
	split DeathSplit
}{
	{EvNetherEnter, SplitNether},
	{EvBastionEnter, SplitBastion},
	{EvFortressEnter, SplitFortress},
	{EvBlind, SplitTravel},
	{EvStrongholdEnter, SplitStronghold},
	{EvEndEnter, SplitEnd},
}

// PlayerForfeited reports whether this player (not their opponent) forfeited.
// The forfeit event carries the uuid of the player who forfeited. If the
// match is marked forfeited but has no forfeit event at all, the player who
// did not win is treated as the one who forfeited.
func (m *Match) PlayerForfeited(uuid string) bool {
	anyEvent := false
	for _, e := range m.Timelines {
		if e.Type != EvForfeit {
			continue
		}
		anyEvent = true
		if strings.EqualFold(e.UUID, uuid) {
			return true
		}
	}
	if anyEvent {
		return false
	}
	return m.Forfeited && m.Result.UUID != "" && !strings.EqualFold(m.Result.UUID, uuid)
}

// ExtractRun computes one player's split times and deaths for a match.
// Only the first occurrence of each milestone is used. Deliberate
// death_spawnpoint resets are not deaths and are ignored.
func ExtractRun(m *Match, uuid string) Run {
	run := Run{MatchID: m.ID, Splits: map[Metric]int64{}}
	first := map[string]int64{}
	var deathTimes []int64
	for _, e := range m.eventsFor(uuid) { // sorted by time
		switch e.Type {
		case EvDeath:
			deathTimes = append(deathTimes, e.Time)
		case EvDeathSpawn:
			// intentional reset: not a setback
		default:
			if _, seen := first[e.Type]; !seen {
				first[e.Type] = e.Time
			}
		}
	}

	if t, ok := first[EvBastionEnter]; ok {
		if nt, hasNether := first[EvNetherEnter]; !hasNether || t >= nt {
			run.Splits[MetricBastion] = t
			run.Bastion = t
			run.HasBastion = true
		}
	}
	if t, ok := first[EvFortressEnter]; ok {
		if nt, hasNether := first[EvNetherEnter]; !hasNether || t >= nt {
			run.Fortress = t
			run.HasFortress = true
			// The reported metric is the time from bastion enter to fortress enter.
			if run.HasBastion && t > run.Bastion {
				run.Splits[MetricFortress] = t - run.Bastion
			}
		}
	}
	// Fortress enter to stronghold enter (where in the fortress a player blinds
	// varies, so the blind itself is not used as the starting point).
	if run.HasFortress {
		if sh, ok := first[EvStrongholdEnter]; ok && sh > run.Fortress {
			run.Splits[MetricFortressToStronghold] = sh - run.Fortress
		}
	}
	addInterval(run.Splits, MetricStrongholdToEnd, first, EvStrongholdEnter, EvEndEnter)
	addInterval(run.Splits, MetricEndToDragon, first, EvEndEnter, EvDragonDeath)

	for _, dt := range deathTimes {
		run.Deaths = append(run.Deaths, classifyDeath(dt, first))
	}
	return run
}

func addInterval(dst map[Metric]int64, metric Metric, first map[string]int64, fromEv, toEv string) {
	from, ok1 := first[fromEv]
	to, ok2 := first[toEv]
	if ok1 && ok2 && to > from {
		dst[metric] = to - from
	}
}

// classifyDeath assigns a death to the split of the most recent milestone the
// player had reached by then; before any milestone it is an overworld death.
func classifyDeath(t int64, first map[string]int64) DeathSplit {
	best := SplitOverworld
	bestTime := int64(-1)
	for _, ms := range milestones {
		mt, ok := first[ms.event]
		if !ok || mt > t {
			continue
		}
		if mt >= bestTime {
			best = ms.split
			bestTime = mt
		}
	}
	return best
}

// deathAffects maps the split a death happened in to the timing metric that
// covers that stretch of the run. A run with a death in a split is left out of
// that split's average, because recovering lost items distorts the time. Deaths
// in the fortress or travel splits both affect the fortress-to-stronghold time.
var deathAffects = map[DeathSplit]Metric{
	SplitOverworld:  MetricBastion, // before entering the bastion
	SplitNether:     MetricBastion,
	SplitBastion:    MetricFortress, // bastion enter to fortress enter
	SplitFortress:   MetricFortressToStronghold,
	SplitTravel:     MetricFortressToStronghold,
	SplitStronghold: MetricStrongholdToEnd,
	SplitEnd:        MetricEndToDragon,
}

// Summary describes the distribution of one metric (values in milliseconds).
type Summary struct {
	N        int     `json:"n"`
	MeanMs   float64 `json:"meanMs"`
	MedianMs float64 `json:"medianMs"`
	Excluded int     `json:"excluded"`
	// ExcludedByDeath counts runs left out because of a death in this split.
	ExcludedByDeath int `json:"excludedByDeath"`
}

// Summarize computes count, mean and median. N is 0 for empty input.
func Summarize(vals []float64) Summary {
	if len(vals) == 0 {
		return Summary{}
	}
	sorted := append([]float64(nil), vals...)
	sort.Float64s(sorted)
	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	return Summary{N: len(sorted), MeanMs: sum / float64(len(sorted)), MedianMs: quantile(sorted, 0.5)}
}

// quantile uses linear interpolation on an already sorted slice.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return math.NaN()
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

// PlayerReport is the aggregate for one player across their analysed matches.
type PlayerReport struct {
	Nickname        string             `json:"nickname"`
	UUID            string             `json:"uuid"`
	MatchesAnalyzed int                `json:"matchesAnalyzed"`
	MatchesSkipped  int                `json:"matchesSkipped"`
	Forfeits        int                `json:"forfeits"`
	Metrics         map[Metric]Summary `json:"metrics"`
	Deaths          map[DeathSplit]int `json:"deaths"`
	DeathTotal      int                `json:"deathTotal"`
	LatestSeason    int                `json:"latestSeason"`
	// FortressFirst counts runs left out of the fortress AND bastion averages
	// (fortress before the bastion, or a fortress with no bastion).
	FortressFirst int `json:"fortressFirst"`
	// FortressSoon counts runs left out of the fortress average only
	// (fortress within the window after the bastion).
	FortressSoon int `json:"fortressSoon"`
}

// Aggregate analyses the given matches for one player.
func Aggregate(user User, matches []*Match, opt Options) PlayerReport {
	rep := PlayerReport{
		Nickname: user.Nickname,
		UUID:     user.UUID,
		Metrics:  map[Metric]Summary{},
		Deaths:   map[DeathSplit]int{},
	}
	for _, s := range SplitInfo {
		rep.Deaths[DeathSplit(s.Key)] = 0
	}
	values := map[Metric][]float64{}
	bastionExcluded := 0
	deathExcluded := map[Metric]int{}

	for _, m := range matches {
		if m != nil && m.HasPlayer(user.UUID) && m.Season > rep.LatestSeason {
			rep.LatestSeason = m.Season
		}
		if m == nil || m.Decayed || !m.HasPlayer(user.UUID) || len(m.Timelines) == 0 {
			rep.MatchesSkipped++
			continue
		}
		forfeited := m.PlayerForfeited(user.UUID)
		if opt.SkipForfeits && forfeited {
			rep.MatchesSkipped++
			continue
		}
		rep.MatchesAnalyzed++
		if forfeited {
			rep.Forfeits++
		}
		run := ExtractRun(m, user.UUID)

		// Fortress-first runs (fortress entered before the bastion, or a
		// fortress with no bastion at all) are left out of both the fortress
		// and the bastion averages. A fortress reached within the window after
		// the bastion is only left out of the fortress average. Every other
		// split and the death counts always use the whole run.
		fortressFirst := run.HasFortress && (!run.HasBastion || run.Fortress < run.Bastion)
		fortressEarly := fortressFirst ||
			(run.HasFortress && run.Fortress <= run.Bastion+opt.FortressWindow.Milliseconds())

		if !opt.NoFortressFilter {
			if fortressFirst {
				rep.FortressFirst++
			} else if fortressEarly {
				rep.FortressSoon++
			}
		}

		// Metrics whose split contained a death in this run.
		hitByDeath := map[Metric]bool{}
		for _, d := range run.Deaths {
			if metric, ok := deathAffects[d]; ok {
				hitByDeath[metric] = true
			}
		}

		for metric, v := range run.Splits {
			if !opt.NoFortressFilter {
				if metric == MetricFortress && fortressEarly {
					continue
				}
				if metric == MetricBastion && fortressFirst {
					bastionExcluded++
					continue
				}
			}
			if hitByDeath[metric] {
				deathExcluded[metric]++
				continue
			}
			values[metric] = append(values[metric], float64(v))
		}
		for _, d := range run.Deaths {
			rep.Deaths[d]++
			rep.DeathTotal++
		}
	}

	for _, info := range MetricInfo {
		metric := Metric(info.Key)
		s := Summarize(values[metric])
		s.ExcludedByDeath = deathExcluded[metric]
		switch metric {
		case MetricFortress:
			s.Excluded = rep.FortressFirst + rep.FortressSoon
		case MetricBastion:
			s.Excluded = bastionExcluded
		}
		rep.Metrics[metric] = s
	}
	return rep
}

// Comparison is the full result of comparing two players.
type Comparison struct {
	Players     [2]PlayerReport `json:"players"`
	Metrics     []Label         `json:"metrics"`
	Splits      []Label         `json:"splits"`
	Offline     bool            `json:"offline"`
	GeneratedAt time.Time       `json:"generatedAt"`
	// FortressWindowSec is the exclusion window used for fortress entries.
	FortressWindowSec int `json:"fortressWindowSec"`
	// HeadToHead is this season's ranked record between the two players, if known.
	HeadToHead *HeadToHead `json:"headToHead,omitempty"`
}

// DeathExcludedTotal is how many split values were left out because of deaths.
func (p PlayerReport) DeathExcludedTotal() int {
	n := 0
	for _, s := range p.Metrics {
		n += s.ExcludedByDeath
	}
	return n
}
