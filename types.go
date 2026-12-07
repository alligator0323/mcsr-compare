package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Timeline event types, as emitted by api.mcsrranked.com in GET /matches/{id}.
const (
	EvDeath           = "projectelo.timeline.death"
	EvDeathSpawn      = "projectelo.timeline.death_spawnpoint" // deliberate reset, NOT a death
	EvNetherEnter     = "story.enter_the_nether"
	EvBastionEnter    = "nether.find_bastion"
	EvFortressEnter   = "nether.find_fortress"
	EvBlind           = "projectelo.timeline.blind_travel"
	EvStrongholdEnter = "story.follow_ender_eye"
	EvEndEnter        = "story.enter_the_end"
	EvDragonDeath     = "projectelo.timeline.dragon_death"
	EvForfeit         = "projectelo.timeline.forfeit"
)

// ErrNotFound is returned when the API reports that a user or match does not exist.
var ErrNotFound = errors.New("not found")

// ErrInvalidInput marks problems with what the caller asked for.
var ErrInvalidInput = errors.New("invalid input")

// User is the subset of GET /users/{identifier} that this tool needs.
type User struct {
	UUID     string `json:"uuid"`
	Nickname string `json:"nickname"`
	EloRate  int    `json:"eloRate"`
}

// LeaderPlayer is one entry of the Elo leaderboard (GET /leaderboard).
type LeaderPlayer struct {
	Nickname string `json:"nickname"`
	EloRank  int    `json:"eloRank"`
	EloRate  int    `json:"eloRate"`
}

// MatchPlayer is one participant of a match.
type MatchPlayer struct {
	UUID     string `json:"uuid"`
	Nickname string `json:"nickname"`
	EloRate  int    `json:"eloRate,omitempty"`
}

// TimelineEvent is one entry of a match timeline. Time is in milliseconds
// since the match started.
type TimelineEvent struct {
	UUID string `json:"uuid"`
	Time int64  `json:"time"`
	Type string `json:"type"`
}

// Match is the subset of GET /matches/{id} that this tool needs. It is also
// the format stored in the cache and in the bundled sample dataset.
type Match struct {
	ID   int `json:"id"`
	Type int `json:"type"`
	Season int `json:"season"`
	Seed struct {
		Overworld string `json:"overworld"`
		Nether    string `json:"nether"`
	} `json:"seed"`
	Players []MatchPlayer `json:"players"`
	Result  struct {
		UUID string `json:"uuid"`
		Time int64  `json:"time"`
	} `json:"result"`
	Forfeited bool            `json:"forfeited"`
	Decayed   bool            `json:"decayed"`
	Date      int64           `json:"date"`
	Timelines []TimelineEvent `json:"timelines"`
}

// HasPlayer reports whether uuid took part in the match.
func (m *Match) HasPlayer(uuid string) bool {
	for _, p := range m.Players {
		if strings.EqualFold(p.UUID, uuid) {
			return true
		}
	}
	return false
}

// eventsFor returns the timeline events belonging to uuid, ordered by time.
func (m *Match) eventsFor(uuid string) []TimelineEvent {
	var evs []TimelineEvent
	for _, e := range m.Timelines {
		if strings.EqualFold(e.UUID, uuid) {
			evs = append(evs, e)
		}
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Time < evs[j].Time })
	return evs
}

// envelope is the wrapper around every API response.
type envelope struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
}

// APIError describes a non-success API response.
type APIError struct {
	HTTPStatus int
	Message    string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("api error (HTTP %d)", e.HTTPStatus)
	}
	return fmt.Sprintf("api error (HTTP %d): %s", e.HTTPStatus, e.Message)
}
