package main

import (
	"context"
	"fmt"
	"time"
)

const (
	defaultMatches = 50
	maxMatches     = 500
)

// webMaxMatches is the most matches per player the web UI may request. With
// nothing cached, one comparison needs at most worstCaseRequests(n) API calls;
// at 100 that is 209, so even two uncached comparisons in a row fit inside the
// limiter's budget of 450 requests per 10 minutes (the API allows 500).
const webMaxMatches = 100

// worstCaseRequests is an upper bound on the API requests one uncached
// comparison makes: two user lookups, the match-list pages and match details
// for both players, and the head-to-head pages.
func worstCaseRequests(matches int) int {
	pages := (matches + 99) / 100
	return 2 + 2*pages + 2*matches + maxVersusPages
}

// normalize applies defaults and limits to user supplied options.
func (o Options) normalize() Options {
	if o.Matches < 1 {
		o.Matches = defaultMatches
	}
	if o.Matches > maxMatches {
		o.Matches = maxMatches
	}
	if o.FortressWindow < 0 {
		o.FortressWindow = 0
	}
	return o
}

func say(progress func(string), format string, args ...interface{}) {
	if progress != nil {
		progress(fmt.Sprintf(format, args...))
	}
}

// BuildReport loads one player's recent ranked matches and aggregates them.
func BuildReport(ctx context.Context, src Source, name string, opt Options, progress func(string)) (PlayerReport, error) {
	opt = opt.normalize()
	user, err := src.ResolveUser(ctx, name)
	if err != nil {
		return PlayerReport{}, fmt.Errorf("player %q: %w", name, err)
	}
	ids, err := src.RecentMatchIDs(ctx, user.UUID, opt.Matches)
	if err != nil {
		return PlayerReport{}, fmt.Errorf("match list for %s: %w", user.Nickname, err)
	}
	say(progress, "%s: %d ranked matches to load", user.Nickname, len(ids))

	matches := make([]*Match, 0, len(ids))
	failed := 0
	for i, id := range ids {
		m, err := src.Match(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return PlayerReport{}, ctx.Err()
			}
			failed++
			say(progress, "skipping match %d: %v", id, err)
			continue
		}
		matches = append(matches, m)
		if (i+1)%10 == 0 || i+1 == len(ids) {
			say(progress, "%s: loaded %d/%d matches", user.Nickname, i+1, len(ids))
		}
	}
	rep := Aggregate(user, matches, opt)
	rep.MatchesSkipped += failed
	return rep, nil
}

// CompareNames builds reports for both players and combines them.
func CompareNames(ctx context.Context, src Source, a, b string, opt Options, offline bool, progress func(string)) (*Comparison, error) {
	if userKey(a) == "" || userKey(b) == "" {
		return nil, fmt.Errorf("%w: two player names are required", ErrInvalidInput)
	}
	if userKey(a) == userKey(b) {
		return nil, fmt.Errorf("%w: choose two different players", ErrInvalidInput)
	}
	ra, err := BuildReport(ctx, src, a, opt, progress)
	if err != nil {
		return nil, err
	}
	rb, err := BuildReport(ctx, src, b, opt, progress)
	if err != nil {
		return nil, err
	}
	cmp := &Comparison{
		Players:     [2]PlayerReport{ra, rb},
		Metrics:     MetricInfo,
		Splits:      SplitInfo,
		Offline:     offline,
		GeneratedAt: time.Now().UTC(),

		FortressWindowSec: int(opt.normalize().FortressWindow / time.Second),
	}

	// Head-to-head record for the current season, taken to be the newest
	// season seen in either player's recent matches. Failure here is not fatal.
	if vs, ok := src.(VersusSource); ok {
		season := ra.LatestSeason
		if rb.LatestSeason > season {
			season = rb.LatestSeason
		}
		if season > 0 {
			h, err := vs.Versus(ctx, ra.UUID, rb.UUID, season)
			switch {
			case err == nil:
				cmp.HeadToHead = &h
			case ctx.Err() != nil:
				return nil, ctx.Err()
			default:
				say(progress, "head-to-head record unavailable: %v", err)
			}
		}
	}
	return cmp, nil
}
