package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Server serves the embedded web UI and a small JSON API.
type Server struct {
	src     Source
	opt     Options
	offline bool
	players []string // nicknames available offline (for hints)

	mu sync.Mutex // serialises comparisons so the rate limit is not raced
}

// NewServer creates a server. players may be nil.
func NewServer(src Source, opt Options, offline bool, players []string) *Server {
	opt = opt.normalize()
	if opt.Matches > webMaxMatches {
		opt.Matches = webMaxMatches
	}
	return &Server{src: src, opt: opt, offline: offline, players: players}
}

// Handler returns the HTTP handler for the whole site.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/info", s.handleInfo)
	mux.HandleFunc("/api/compare", s.handleCompare)
	mux.HandleFunc("/api/players/random", s.handleRandomPlayers)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"offline":        s.offline,
		"players":        s.players,
		"defaultMatches": s.opt.Matches,
		"maxMatches":     webMaxMatches,
	})
}

func (s *Server) handleCompare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	q := r.URL.Query()
	p1, p2 := q.Get("p1"), q.Get("p2")
	if p1 == "" || p2 == "" {
		writeError(w, http.StatusBadRequest, "both p1 and p2 are required")
		return
	}
	if len(p1) > 64 || len(p2) > 64 {
		writeError(w, http.StatusBadRequest, "player names are limited to 64 characters")
		return
	}
	opt := s.opt
	if v := q.Get("matches"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "matches must be a positive integer")
			return
		}
		if n > webMaxMatches {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"matches is limited to %d per player so one comparison stays well inside the API rate limit (450 requests per 10 minutes)",
				webMaxMatches))
			return
		}
		opt.Matches = n
	}
	if q.Get("skipForfeits") == "1" {
		opt.SkipForfeits = true
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()

	s.mu.Lock()
	defer s.mu.Unlock()
	cmp, err := CompareNames(ctx, s.src, p1, p2, opt, s.offline, nil)
	if f, ok := s.src.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
	if err != nil {
		status := http.StatusBadGateway
		switch {
		case errors.Is(err, ErrInvalidInput):
			status = http.StatusBadRequest
		case errors.Is(err, ErrNotFound):
			status = http.StatusNotFound
		case errors.Is(err, context.Canceled):
			status = 499
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cmp)
}

const (
	leaderboardPool = 50 // suggestions come from the top 50
	randomCount     = 10 // how many to suggest
)

// leaderboardSource is implemented by sources that can list top players.
type leaderboardSource interface {
	TopPlayers(ctx context.Context, n int) ([]LeaderPlayer, error)
}

// pickRandom chooses n distinct players from pool. perm returns a random
// permutation of 0..k-1 (rand.Perm in production, fixed in tests).
func pickRandom(pool []LeaderPlayer, n int, perm func(int) []int) []LeaderPlayer {
	if n > len(pool) {
		n = len(pool)
	}
	out := make([]LeaderPlayer, 0, n)
	for _, i := range perm(len(pool))[:n] {
		out = append(out, pool[i])
	}
	return out
}

func (s *Server) handleRandomPlayers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	lb, ok := s.src.(leaderboardSource)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this data source has no leaderboard")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	pool, err := lb.TopPlayers(ctx, leaderboardPool)
	if err != nil {
		writeError(w, http.StatusBadGateway, "could not load the leaderboard: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"players":  pickRandom(pool, randomCount, rand.Perm),
		"poolSize": len(pool),
		"offline":  s.offline,
	})
}
