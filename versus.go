package main

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

const (
	versusPageSize = 100
	maxVersusPages = 5
)

// HeadToHead is the ranked record of two players against each other in one
// season. WinsA belongs to the first player of the comparison.
type HeadToHead struct {
	Season int `json:"season"`
	Total  int `json:"total"`
	WinsA  int `json:"winsA"`
	WinsB  int `json:"winsB"`
	Draws  int `json:"draws"`
}

// VersusSource is implemented by sources that can report head-to-head records.
type VersusSource interface {
	Versus(ctx context.Context, uuidA, uuidB string, season int) (HeadToHead, error)
}

// add tallies one match between a and b. Decayed matches and matches from
// other seasons are ignored; a match with no winner counts as a draw.
func (h *HeadToHead) add(m *Match, a, b string) {
	if m == nil || m.Decayed {
		return
	}
	if m.Season != 0 && m.Season != h.Season {
		return
	}
	if len(m.Players) > 0 && !(m.HasPlayer(a) && m.HasPlayer(b)) {
		return
	}
	h.Total++
	switch {
	case strings.EqualFold(m.Result.UUID, a):
		h.WinsA++
	case strings.EqualFold(m.Result.UUID, b):
		h.WinsB++
	default:
		h.Draws++
	}
}

// VersusMatches fetches one page of GET /users/{a}/versus/{b}/matches for a
// season (ranked only), newest first.
func (c *APIClient) VersusMatches(ctx context.Context, a, b string, season, count, before int) ([]*Match, error) {
	q := url.Values{}
	q.Set("type", "2")
	q.Set("season", strconv.Itoa(season))
	q.Set("count", strconv.Itoa(count))
	if before > 0 {
		q.Set("before", strconv.Itoa(before))
	}
	var page []*Match
	err := c.get(ctx, "/users/"+url.PathEscape(a)+"/versus/"+url.PathEscape(b)+"/matches", q, &page)
	return page, err
}

// Versus counts the ranked matches between two players in a season.
func (s *CachedSource) Versus(ctx context.Context, uuidA, uuidB string, season int) (HeadToHead, error) {
	h := HeadToHead{Season: season}
	seen := map[int]bool{}
	before := 0
	for page := 0; page < maxVersusPages; page++ {
		matches, err := s.API.VersusMatches(ctx, uuidA, uuidB, season, versusPageSize, before)
		if err != nil {
			return HeadToHead{}, err
		}
		if len(matches) == 0 {
			break
		}
		minID := 0
		for i, m := range matches {
			if m == nil {
				continue
			}
			if i == 0 || minID == 0 || m.ID < minID {
				minID = m.ID
			}
			if seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			h.add(m, uuidA, uuidB)
		}
		if len(matches) < versusPageSize {
			break
		}
		if minID == 0 || (before != 0 && minID >= before) {
			break // the API did not advance; avoid looping forever
		}
		before = minID
	}
	return h, nil
}

// Versus counts matches between two players in the offline data.
func (s *OfflineSource) Versus(ctx context.Context, uuidA, uuidB string, season int) (HeadToHead, error) {
	h := HeadToHead{Season: season}
	for _, m := range s.matches {
		if m.HasPlayer(uuidA) && m.HasPlayer(uuidB) {
			h.add(m, uuidA, uuidB)
		}
	}
	return h, nil
}
