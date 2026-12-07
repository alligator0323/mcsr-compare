package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// cacheVersion 2: matches now store their season number.
const cacheVersion = 2

// autosaveEvery is how many new cache entries trigger a write to disk.
const autosaveEvery = 25

type userEntry struct {
	User      User      `json:"user"`
	FetchedAt time.Time `json:"fetchedAt"`
}

type listEntry struct {
	IDs       []int     `json:"ids"`
	Requested int       `json:"requested"`
	FetchedAt time.Time `json:"fetchedAt"`
}

type boardEntry struct {
	Players   []LeaderPlayer `json:"players"`
	FetchedAt time.Time      `json:"fetchedAt"`
}

type cacheFile struct {
	Board   *boardEntry          `json:"board,omitempty"`
	Version int                  `json:"version"`
	Users   map[string]userEntry `json:"users"`
	Lists   map[string]listEntry `json:"lists"`
	Matches map[string]*Match    `json:"matches"`
}

func newCacheFile() cacheFile {
	return cacheFile{
		Version: cacheVersion,
		Users:   map[string]userEntry{},
		Lists:   map[string]listEntry{},
		Matches: map[string]*Match{},
	}
}

// Cache is a JSON-file-backed cache of users, match lists and matches.
// Match details never change once a match is over, so they are kept
// forever; users and match lists carry a timestamp so callers can expire them.
// It is safe for concurrent use. An empty path makes it memory-only.
type Cache struct {
	mu      sync.Mutex
	path    string
	data    cacheFile
	dirty   bool
	unsaved int
}

// OpenCache loads the cache at path. A missing file gives an empty cache.
// If the file is corrupt it is moved aside and an informational error is
// returned together with a usable empty cache.
func OpenCache(path string) (*Cache, error) {
	c := &Cache{path: path, data: newCacheFile()}
	if path == "" {
		return c, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("cannot read cache %s: %w (continuing without it)", path, err)
	}
	var f cacheFile
	if err := json.Unmarshal(raw, &f); err != nil || f.Version != cacheVersion {
		_ = os.Rename(path, path+".bad")
		return c, fmt.Errorf("cache %s was unreadable or from another version; moved to %s.bad and starting fresh", path, path)
	}
	if f.Users == nil {
		f.Users = map[string]userEntry{}
	}
	if f.Lists == nil {
		f.Lists = map[string]listEntry{}
	}
	if f.Matches == nil {
		f.Matches = map[string]*Match{}
	}
	c.data = f
	return c, nil
}

func (c *Cache) GetUser(key string) (userEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.data.Users[key]
	return e, ok
}

func (c *Cache) PutUser(key string, u User) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Users[key] = userEntry{User: u, FetchedAt: time.Now().UTC()}
	c.touchLocked()
}

func (c *Cache) GetBoard() (boardEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data.Board == nil {
		return boardEntry{}, false
	}
	return *c.data.Board, true
}

func (c *Cache) PutBoard(players []LeaderPlayer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Board = &boardEntry{Players: append([]LeaderPlayer(nil), players...), FetchedAt: time.Now().UTC()}
	c.touchLocked()
}

func (c *Cache) GetList(uuid string) (listEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.data.Lists[uuid]
	return e, ok
}

func (c *Cache) PutList(uuid string, ids []int, requested int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Lists[uuid] = listEntry{IDs: append([]int(nil), ids...), Requested: requested, FetchedAt: time.Now().UTC()}
	c.touchLocked()
}

func (c *Cache) GetMatch(id int) (*Match, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.data.Matches[strconv.Itoa(id)]
	return m, ok
}

func (c *Cache) PutMatch(m *Match) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data.Matches[strconv.Itoa(m.ID)] = m
	c.touchLocked()
}

// AllMatches returns every cached match (in no particular order).
func (c *Cache) AllMatches() []*Match {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]*Match, 0, len(c.data.Matches))
	for _, m := range c.data.Matches {
		out = append(out, m)
	}
	return out
}

// touchLocked marks the cache dirty and autosaves every few changes.
func (c *Cache) touchLocked() {
	c.dirty = true
	c.unsaved++
	if c.unsaved >= autosaveEvery {
		_ = c.saveLocked() // best effort; Save() reports errors
	}
}

// Save writes the cache to disk if anything changed.
func (c *Cache) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saveLocked()
}

func (c *Cache) saveLocked() error {
	if c.path == "" || !c.dirty {
		return nil
	}
	raw, err := json.Marshal(c.data)
	if err != nil {
		return err
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mcsr-cache-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, c.path); err != nil {
		os.Remove(tmpName)
		return err
	}
	c.dirty = false
	c.unsaved = 0
	return nil
}
