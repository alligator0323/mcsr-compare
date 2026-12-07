package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeAPI imitates the parts of api.mcsrranked.com that the client uses.
func fakeAPI(t *testing.T) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	var flaky int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case path == "/users/Infume":
			fmt.Fprint(w, `{"status":"success","data":{"uuid":"u1","nickname":"Infume","eloRate":2400}}`)
		case path == "/users/Flaky":
			if atomic.AddInt32(&flaky, 1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				fmt.Fprint(w, `{"status":"error","data":"slow down"}`)
				return
			}
			fmt.Fprint(w, `{"status":"success","data":{"uuid":"u2","nickname":"Flaky"}}`)
		case path == "/leaderboard":
			fmt.Fprint(w, `{"status":"success","data":{"season":{"number":12},"users":[`+
				`{"uuid":"x1","nickname":"P1","eloRate":2500,"eloRank":1},`+
				`{"uuid":"x2","nickname":"P2","eloRate":2450,"eloRank":2},`+
				`{"uuid":"x3","nickname":"P3","eloRate":2400,"eloRank":3},`+
				`{"uuid":"x4","nickname":"P4","eloRate":2390,"eloRank":4}]}}`)
		case path == "/users/u1/versus/u2/matches":
			if r.URL.Query().Get("type") != "2" || r.URL.Query().Get("season") != "12" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"status":"error","data":"bad query"}`)
				return
			}
			pl := `"players":[{"uuid":"u1","nickname":"A"},{"uuid":"u2","nickname":"B"}]`
			fmt.Fprint(w, `{"status":"success","data":[`+
				`{"id":4,"season":11,"result":{"uuid":"u1","time":1},`+pl+`},`+ // other season: ignored
				`{"id":3,"season":12,"result":{"uuid":"u1","time":1},`+pl+`},`+
				`{"id":2,"season":12,"result":{"uuid":"u2","time":1},`+pl+`},`+
				`{"id":1,"season":12,"result":{"uuid":null,"time":0},`+pl+`}]}`)
		case path == "/users/nobody":
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"status":"error","data":"User not found"}`)
		case path == "/users/u1/matches":
			if r.URL.Query().Get("type") != "2" {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"status":"error","data":"type must be 2"}`)
				return
			}
			count, _ := strconv.Atoi(r.URL.Query().Get("count"))
			before, _ := strconv.Atoi(r.URL.Query().Get("before"))
			var items []string
			for id := 5; id >= 1 && len(items) < count; id-- {
				if before > 0 && id >= before {
					continue
				}
				items = append(items, fmt.Sprintf(`{"id":%d,"decayed":%v}`, id, id == 3))
			}
			fmt.Fprintf(w, `{"status":"success","data":[%s]}`, strings.Join(items, ","))
		case strings.HasPrefix(path, "/matches/"):
			id := strings.TrimPrefix(path, "/matches/")
			fmt.Fprintf(w, `{"status":"success","data":{"id":%s,"players":[{"uuid":"u1","nickname":"Infume"}],"timelines":[{"uuid":"u1","time":1000,"type":"story.enter_the_nether"}]}}`, id)
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"status":"error","data":"unknown route"}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func testSource(t *testing.T, baseURL string) *CachedSource {
	t.Helper()
	api := NewAPIClient(baseURL)
	api.Limiter = NewRateLimiter(1000, time.Minute)
	cache, err := OpenCache("")
	if err != nil {
		t.Fatal(err)
	}
	return NewCachedSource(api, cache, time.Minute)
}

func TestPaginationSkipsDecayedAndFollowsBefore(t *testing.T) {
	srv, _ := fakeAPI(t)
	src := testSource(t, srv.URL)
	ids, err := src.RecentMatchIDs(context.Background(), "u1", 4)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{5, 4, 2, 1}; !reflect.DeepEqual(ids, want) {
		t.Errorf("ids = %v, want %v", ids, want)
	}
}

func TestCachedSourceAvoidsRepeatRequests(t *testing.T) {
	srv, hits := fakeAPI(t)
	src := testSource(t, srv.URL)
	ctx := context.Background()

	if _, err := src.ResolveUser(ctx, "Infume"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.RecentMatchIDs(ctx, "u1", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Match(ctx, 5); err != nil {
		t.Fatal(err)
	}
	before := atomic.LoadInt32(hits)

	u, err := src.ResolveUser(ctx, "  infume ")
	if err != nil || u.UUID != "u1" {
		t.Fatalf("cached user: %+v %v", u, err)
	}
	if _, err := src.RecentMatchIDs(ctx, "u1", 2); err != nil {
		t.Fatal(err)
	}
	m, err := src.Match(ctx, 5)
	if err != nil || len(m.Timelines) != 1 {
		t.Fatalf("cached match: %+v %v", m, err)
	}
	if after := atomic.LoadInt32(hits); after != before {
		t.Errorf("expected no extra requests, got %d more", after-before)
	}
}

func TestNotFoundIsReported(t *testing.T) {
	srv, _ := fakeAPI(t)
	src := testSource(t, srv.URL)
	_, err := src.ResolveUser(context.Background(), "nobody")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestRetriesAfterRateLimit(t *testing.T) {
	srv, _ := fakeAPI(t)
	api := NewAPIClient(srv.URL)
	api.Limiter = NewRateLimiter(1000, time.Minute)
	u, err := api.User(context.Background(), "Flaky")
	if err != nil || u.UUID != "u2" {
		t.Errorf("got %+v, %v", u, err)
	}
}

func TestTopPlayersAreCached(t *testing.T) {
	srv, hits := fakeAPI(t)
	src := testSource(t, srv.URL)
	ctx := context.Background()

	top, err := src.TopPlayers(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].Nickname != "P1" || top[2].Nickname != "P3" || top[0].EloRank != 1 {
		t.Errorf("top = %+v", top)
	}
	before := atomic.LoadInt32(hits)
	if again, err := src.TopPlayers(ctx, 2); err != nil || len(again) != 2 {
		t.Fatalf("cached top: %+v %v", again, err)
	}
	if after := atomic.LoadInt32(hits); after != before {
		t.Errorf("leaderboard should come from the cache, got %d extra requests", after-before)
	}
}

func TestParseLeaderboardShapes(t *testing.T) {
	obj, err := parseLeaderboard([]byte(`{"users":[{"nickname":"A","eloRank":1},{"nickname":""}]}`))
	if err != nil || len(obj) != 1 || obj[0].Nickname != "A" {
		t.Errorf("object shape: %+v %v", obj, err)
	}
	arr, err := parseLeaderboard([]byte(`[{"nickname":"B"},{"nickname":"C"}]`))
	if err != nil || len(arr) != 2 {
		t.Errorf("array shape: %+v %v", arr, err)
	}
	if _, err := parseLeaderboard([]byte(`"oops"`)); err == nil {
		t.Error("expected an error for an unexpected format")
	}
}

func TestVersusRecord(t *testing.T) {
	srv, _ := fakeAPI(t)
	src := testSource(t, srv.URL)
	h, err := src.Versus(context.Background(), "u1", "u2", 12)
	if err != nil {
		t.Fatal(err)
	}
	want := HeadToHead{Season: 12, Total: 3, WinsA: 1, WinsB: 1, Draws: 1}
	if h != want {
		t.Errorf("got %+v, want %+v", h, want)
	}
}
