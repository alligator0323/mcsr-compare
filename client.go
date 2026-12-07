package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaseURL = "https://api.mcsrranked.com"

// APIClient is a minimal client for api.mcsrranked.com using only net/http.
type APIClient struct {
	BaseURL    string
	HTTP       *http.Client
	Limiter    *RateLimiter
	UserAgent  string
	MaxRetries int
}

// NewAPIClient returns a client with a 450-requests-per-10-minutes budget
// (the API allows 500).
func NewAPIClient(baseURL string) *APIClient {
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	return &APIClient{
		BaseURL:    baseURL,
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		Limiter:    NewRateLimiter(450, 10*time.Minute),
		UserAgent:  "mcsr-compare/1.0 (university coursework)",
		MaxRetries: 3,
	}
}

func backoff(attempt int) time.Duration {
	return time.Duration(attempt+1) * 2 * time.Second
}

func retryAfter(h http.Header, fallback time.Duration) time.Duration {
	if v := h.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return fallback
}

func envMessage(env envelope) string {
	var s string
	if len(env.Data) > 0 && json.Unmarshal(env.Data, &s) == nil {
		return s
	}
	return ""
}

// get performs a rate limited GET, retrying on 429 and 5xx, and decodes the
// "data" field of the response envelope into out.
func (c *APIClient) get(ctx context.Context, path string, q url.Values, out interface{}) error {
	target := strings.TrimRight(c.BaseURL, "/") + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if c.Limiter != nil {
			if err := c.Limiter.Wait(ctx); err != nil {
				return err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = err
			if serr := sleepCtx(ctx, backoff(attempt)); serr != nil {
				return serr
			}
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if rerr != nil {
			lastErr = rerr
			if serr := sleepCtx(ctx, backoff(attempt)); serr != nil {
				return serr
			}
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests {
			lastErr = &APIError{HTTPStatus: resp.StatusCode, Message: "rate limited"}
			if serr := sleepCtx(ctx, retryAfter(resp.Header, 30*time.Second)); serr != nil {
				return serr
			}
			continue
		}
		if resp.StatusCode >= 500 {
			lastErr = &APIError{HTTPStatus: resp.StatusCode}
			if serr := sleepCtx(ctx, backoff(attempt)); serr != nil {
				return serr
			}
			continue
		}

		var env envelope
		decodeErr := json.Unmarshal(body, &env)
		if resp.StatusCode == http.StatusNotFound {
			if msg := envMessage(env); msg != "" {
				return fmt.Errorf("%w: %s", ErrNotFound, msg)
			}
			return ErrNotFound
		}
		if resp.StatusCode >= 400 {
			return &APIError{HTTPStatus: resp.StatusCode, Message: envMessage(env)}
		}
		if decodeErr != nil {
			return fmt.Errorf("decode response for %s: %w", path, decodeErr)
		}
		if env.Status != "success" {
			return &APIError{HTTPStatus: resp.StatusCode, Message: envMessage(env)}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode data for %s: %w", path, err)
		}
		return nil
	}
	return fmt.Errorf("giving up on %s after %d attempts: %w", path, c.MaxRetries+1, lastErr)
}

// User fetches GET /users/{identifier} (nickname or UUID).
func (c *APIClient) User(ctx context.Context, identifier string) (User, error) {
	var u User
	err := c.get(ctx, "/users/"+url.PathEscape(identifier), nil, &u)
	return u, err
}

// matchSummary is one entry of GET /users/{identifier}/matches.
type matchSummary struct {
	ID      int  `json:"id"`
	Decayed bool `json:"decayed"`
}

// MatchList fetches one page of a player's ranked matches (type=2), newest
// first. If before > 0 only matches older than that match id are returned.
func (c *APIClient) MatchList(ctx context.Context, uuid string, count, before int) ([]matchSummary, error) {
	q := url.Values{}
	q.Set("type", "2")
	q.Set("count", strconv.Itoa(count))
	if before > 0 {
		q.Set("before", strconv.Itoa(before))
	}
	var page []matchSummary
	err := c.get(ctx, "/users/"+url.PathEscape(uuid)+"/matches", q, &page)
	return page, err
}

// Match fetches GET /matches/{id}, including the timeline.
func (c *APIClient) Match(ctx context.Context, id int) (*Match, error) {
	var m Match
	if err := c.get(ctx, "/matches/"+strconv.Itoa(id), nil, &m); err != nil {
		return nil, err
	}
	if m.ID == 0 {
		m.ID = id
	}
	return &m, nil
}

// parseLeaderboard accepts the leaderboard payload either as an object with a
// "users" array (the documented shape) or as a bare array of users.
func parseLeaderboard(raw json.RawMessage) ([]LeaderPlayer, error) {
	var obj struct {
		Users []LeaderPlayer `json:"users"`
	}
	users := obj.Users
	if err := json.Unmarshal(raw, &obj); err == nil && len(obj.Users) > 0 {
		users = obj.Users
	} else {
		var arr []LeaderPlayer
		if err := json.Unmarshal(raw, &arr); err != nil {
			return nil, fmt.Errorf("unexpected leaderboard format")
		}
		users = arr
	}
	out := make([]LeaderPlayer, 0, len(users))
	for _, u := range users {
		if u.Nickname != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("leaderboard response contained no players")
	}
	return out, nil
}

// Leaderboard fetches GET /leaderboard (the Elo leaderboard, best player first).
func (c *APIClient) Leaderboard(ctx context.Context) ([]LeaderPlayer, error) {
	var raw json.RawMessage
	if err := c.get(ctx, "/leaderboard", nil, &raw); err != nil {
		return nil, err
	}
	return parseLeaderboard(raw)
}
