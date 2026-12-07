package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Source provides the data the analysis needs. CachedSource talks to the
// live API (through the JSON cache); OfflineSource only uses local data.
type Source interface {
	ResolveUser(ctx context.Context, name string) (User, error)
	// RecentMatchIDs returns up to limit ranked match ids, newest first.
	RecentMatchIDs(ctx context.Context, uuid string, limit int) ([]int, error)
	Match(ctx context.Context, id int) (*Match, error)
}

func userKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func clipIDs(ids []int, limit int) []int {
	if len(ids) > limit {
		return ids[:limit]
	}
	return ids
}

// CachedSource reads through the JSON cache and falls back to the API.
type CachedSource struct {
	API     *APIClient
	Cache   *Cache
	UserTTL time.Duration // how long a resolved nickname stays valid
	ListTTL time.Duration // how long a match list stays valid
	BoardTTL time.Duration // how long the leaderboard stays valid
}

// NewCachedSource builds a source with sensible expiry times.
func NewCachedSource(api *APIClient, cache *Cache, listTTL time.Duration) *CachedSource {
	return &CachedSource{API: api, Cache: cache, UserTTL: 24 * time.Hour, ListTTL: listTTL, BoardTTL: time.Hour}
}

func (s *CachedSource) ResolveUser(ctx context.Context, name string) (User, error) {
	key := userKey(name)
	entry, cached := s.Cache.GetUser(key)
	if cached && time.Since(entry.FetchedAt) < s.UserTTL {
		return entry.User, nil
	}
	u, err := s.API.User(ctx, name)
	if err != nil {
		if cached && ctx.Err() == nil && !errors.Is(err, ErrNotFound) {
			return entry.User, nil // stale beats nothing
		}
		return User{}, err
	}
	if u.UUID == "" {
		return User{}, fmt.Errorf("api returned no uuid for %q", name)
	}
	s.Cache.PutUser(key, u)
	s.Cache.PutUser(userKey(u.Nickname), u)
	return u, nil
}

func (s *CachedSource) RecentMatchIDs(ctx context.Context, uuid string, limit int) ([]int, error) {
	entry, cached := s.Cache.GetList(uuid)
	if cached && entry.Requested >= limit && time.Since(entry.FetchedAt) < s.ListTTL {
		return clipIDs(entry.IDs, limit), nil
	}
	ids, err := s.fetchList(ctx, uuid, limit)
	if err != nil {
		if cached && ctx.Err() == nil {
			return clipIDs(entry.IDs, limit), nil // stale beats nothing
		}
		return nil, err
	}
	s.Cache.PutList(uuid, ids, limit)
	return ids, nil
}

// fetchList pages through GET /users/{uuid}/matches?type=2 using "before".
func (s *CachedSource) fetchList(ctx context.Context, uuid string, limit int) ([]int, error) {
	var ids []int
	before := 0
	for len(ids) < limit {
		count := limit - len(ids)
		if count > 100 {
			count = 100
		}
		page, err := s.API.MatchList(ctx, uuid, count, before)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		minID := page[0].ID
		for _, p := range page {
			if p.ID < minID {
				minID = p.ID
			}
			if !p.Decayed {
				ids = append(ids, p.ID)
			}
		}
		if len(page) < count {
			break // last page
		}
		if before != 0 && minID >= before {
			break // the API did not advance; avoid looping forever
		}
		before = minID
	}
	return clipIDs(ids, limit), nil
}

func (s *CachedSource) Match(ctx context.Context, id int) (*Match, error) {
	if m, ok := s.Cache.GetMatch(id); ok {
		return m, nil
	}
	m, err := s.API.Match(ctx, id)
	if err != nil {
		return nil, err
	}
	s.Cache.PutMatch(m)
	return m, nil
}

func clipPlayers(p []LeaderPlayer, n int) []LeaderPlayer {
	if n >= 0 && len(p) > n {
		return p[:n]
	}
	return p
}

// TopPlayers returns the first n players of the Elo leaderboard.
func (s *CachedSource) TopPlayers(ctx context.Context, n int) ([]LeaderPlayer, error) {
	entry, cached := s.Cache.GetBoard()
	if cached && len(entry.Players) >= n && time.Since(entry.FetchedAt) < s.BoardTTL {
		return clipPlayers(entry.Players, n), nil
	}
	players, err := s.API.Leaderboard(ctx)
	if err != nil {
		if cached && ctx.Err() == nil {
			return clipPlayers(entry.Players, n), nil // stale beats nothing
		}
		return nil, err
	}
	s.Cache.PutBoard(players)
	return clipPlayers(players, n), nil
}

// Flush persists the cache.
func (s *CachedSource) Flush() error { return s.Cache.Save() }

// Dataset is the format of the bundled sample file.
type Dataset struct {
	Description string   `json:"description"`
	Matches     []*Match `json:"matches"`
}

// LoadSample parses the embedded sample dataset.
func LoadSample() (*Dataset, error) {
	var ds Dataset
	if err := json.Unmarshal(sampleJSON, &ds); err != nil {
		return nil, fmt.Errorf("parse embedded sample data: %w", err)
	}
	return &ds, nil
}

// OfflineSource serves players and matches from memory: the bundled sample
// plus anything already in the cache. It never touches the network.
type OfflineSource struct {
	users    map[string]User
	matches  map[int]*Match
	byPlayer map[string][]int
}

// NewOfflineSource indexes the sample dataset and (optionally) a cache.
func NewOfflineSource(ds *Dataset, cache *Cache) *OfflineSource {
	s := &OfflineSource{
		users:    map[string]User{},
		matches:  map[int]*Match{},
		byPlayer: map[string][]int{},
	}
	var all []*Match
	if ds != nil {
		all = append(all, ds.Matches...)
	}
	if cache != nil {
		all = append(all, cache.AllMatches()...)
	}
	for _, m := range all {
		if m == nil {
			continue
		}
		if _, dup := s.matches[m.ID]; dup {
			continue
		}
		s.matches[m.ID] = m
		for _, p := range m.Players {
			s.byPlayer[p.UUID] = append(s.byPlayer[p.UUID], m.ID)
			u := User{UUID: p.UUID, Nickname: p.Nickname}
			s.users[userKey(p.Nickname)] = u
			s.users[userKey(p.UUID)] = u
		}
	}
	for uuid := range s.byPlayer {
		ids := s.byPlayer[uuid]
		sort.Sort(sort.Reverse(sort.IntSlice(ids)))
	}
	return s
}

// KnownPlayers lists the nicknames available offline, sorted.
func (s *OfflineSource) KnownPlayers() []string {
	var names []string
	seen := map[string]bool{}
	for key, u := range s.users {
		if key == userKey(u.Nickname) && !seen[u.UUID] {
			seen[u.UUID] = true
			names = append(names, u.Nickname)
		}
	}
	sort.Strings(names)
	return names
}

// TopPlayers has no leaderboard offline, so it returns the players that are
// available in the offline data.
func (s *OfflineSource) TopPlayers(ctx context.Context, n int) ([]LeaderPlayer, error) {
	var out []LeaderPlayer
	for _, name := range s.KnownPlayers() {
		out = append(out, LeaderPlayer{Nickname: name})
	}
	return clipPlayers(out, n), nil
}

func (s *OfflineSource) ResolveUser(ctx context.Context, name string) (User, error) {
	if u, ok := s.users[userKey(name)]; ok {
		return u, nil
	}
	return User{}, fmt.Errorf("%w: %q is not in the offline data (available: %s)",
		ErrNotFound, name, strings.Join(s.KnownPlayers(), ", "))
}

func (s *OfflineSource) RecentMatchIDs(ctx context.Context, uuid string, limit int) ([]int, error) {
	return clipIDs(s.byPlayer[uuid], limit), nil
}

func (s *OfflineSource) Match(ctx context.Context, id int) (*Match, error) {
	if m, ok := s.matches[id]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("%w: match %d is not in the offline data", ErrNotFound, id)
}
