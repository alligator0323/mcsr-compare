# mcsr-compare

Compare two [MCSR Ranked](https://mcsrranked.com) players split by split, using the public API at
`api.mcsrranked.com` ([docs](https://docs.mcsrranked.com)). Written in Go with the standard library only
(no third-party modules).

It has two modes:

* `compare` prints a comparison table in the terminal.
* `serve` starts a local web page (the front end is compiled into the binary with `embed`).

## Requirements

Go 1.21 or newer. Nothing to install: `go build` needs no network access beyond the Go toolchain itself.

## Quick start

Build once (the output name depends on your system):

```
# macOS / Linux
go build -o mcsr-compare .

# Windows (PowerShell or Command Prompt)
go build -o mcsr-compare.exe .
```

Then run it (on Windows use `.\mcsr-compare.exe` instead of `./mcsr-compare`):

```
# Works with no network: uses the bundled sample (3 real ranked matches)
./mcsr-compare compare -offline Infume like_stars

# Live data from the API (first run downloads match details, later runs use the cache)
./mcsr-compare compare Infume like_stars
./mcsr-compare compare -matches 100 -stat median Infume like_stars

# Local web UI at http://127.0.0.1:8080
./mcsr-compare serve
./mcsr-compare serve -offline          # same UI, bundled data only
```

If the build seems to produce nothing, list the folder (`ls` or `dir`): the file is named exactly what you
passed to `-o`. You do not need to build at all: `go run . compare -offline Infume like_stars` and
`go run . serve` compile and run in one step.

## Flags

| Flag | Default | Meaning |
|------|---------|---------|
| `-matches N` | 50 | Most recent ranked matches analysed per player (max 500) |
| `-offline` | off | Never call the API; use the bundled sample plus any cached matches |
| `-cache PATH` | user cache dir | JSON cache file; `none` disables caching |
| `-ttl 10m` | 10m | How long a cached match list counts as fresh |
| `-skip-forfeits` | off | Ignore matches the player themselves forfeited |
| `-no-fortress-filter` | off | Keep early fortress entries in the fortress average |
| `-fortress-window 30s` | 30s | Exclude a fortress reached before, or within this long after, bastion entry |
| `-stat mean\|median` | mean | (`compare`) statistic shown in the table |
| `-json` | off | (`compare`) print the full result as JSON |
| `-addr HOST:PORT` | 127.0.0.1:8080 | (`serve`) listen address |
| `-api URL` | official API | Base URL, useful for testing against a mock server |

Flags may come before or after the player names.

## What is measured

Times are shown as minutes:seconds.tenths, so `5:01.1` is 5 minutes 1.1 seconds (301.1 s), not 5.011 minutes.

All times come from the `timelines` of `GET /matches/{id}` (milliseconds since match start) and are
computed per player, using the first occurrence of each event.

| Metric | From | To |
|--------|------|----|
| Bastion enter | match start | `nether.find_bastion` (excluding fortress-first runs) |
| Bastion to fortress | `nether.find_bastion` | `nether.find_fortress` |
| Fortress to stronghold | `nether.find_fortress` | `story.follow_ender_eye` |
| Stronghold to end | `story.follow_ender_eye` | `story.enter_the_end` |
| End to dragon death | `story.enter_the_end` | `projectelo.timeline.dragon_death` |

Averages only include matches in which the player reached both ends of the interval, and the table
shows `n` (how many matches that was) next to every value. Because only the winner normally gets a
`dragon_death` event, the end-to-dragon average reflects completed runs.

**Early fortress entries.** Two rules (`-no-fortress-filter` turns both off):

* *Fortress first.* If a player entered the fortress before the bastion, or entered a fortress but never
  entered a bastion in that match, the run is left out of **both** the bastion-to-fortress and the bastion
  enter averages.
* *Fortress soon after the bastion.* If the fortress was reached within 30 seconds after the bastion
  (`-fortress-window` changes the 30 s), the run is left out of the bastion-to-fortress average only.

Only those two averages are affected: the other splits and the death counts still use the whole run. A
single note under the table reports how many runs were excluded. With the filter turned off, a run still
needs a bastion entry before its fortress entry to produce a bastion-to-fortress time. Impossible orderings
(for example a fortress entry before the nether entry) are always ignored.

**Deaths.** Every `projectelo.timeline.death` is assigned to the split of the most recent milestone the
player had reached:

| Latest milestone before the death | Split |
|-----------------------------------|-------|
| none | Overworld |
| `story.enter_the_nether` | Nether |
| `nether.find_bastion` | Bastion |
| `nether.find_fortress` | Fortress |
| `projectelo.timeline.blind_travel` | Travel to coordinates |
| `story.follow_ender_eye` | Stronghold |
| `story.enter_the_end` | End |

**Deaths and the timing averages.** A death inside a split removes that run from that split's average,
because recovering lost items distorts the time. It does not affect later splits: once a player has made it
to the next milestone they are back at full speed.

| Death in | Run is left out of |
|----------|--------------------|
| Overworld or Nether (before the bastion) | Bastion enter |
| Bastion | Bastion enter to fortress enter |
| Fortress | Fortress enter to stronghold enter |
| Travel to coordinates | Fortress enter to stronghold enter |
| Stronghold | Stronghold enter to end enter |
| End | End enter to dragon death |

The death itself is still counted in the death distribution, and a run still contributes all its other
splits. The notes under the table report how many values were left out this way.

`projectelo.timeline.death_spawnpoint` is a deliberate reset (it restores health without losing items),
so it is **not** counted as a death. A forfeit is only attributed to the player who forfeited: the `projectelo.timeline.forfeit` event carries
that player's uuid, so a win by opponent forfeit is not counted against the winner. (If a match is marked
forfeited but has no forfeit event, the player who did not win is treated as the one who forfeited.)
Forfeited matches are included by default for the splits the player reached; `-skip-forfeits` leaves out
matches the player forfeited. Decayed matches and matches without a timeline are skipped.

## Head-to-head record

Both outputs show the two players' ranked record against each other this season (for example
`Infume 2 - 0 like_stars`). The season is the newest season seen in either player's recent matches. The
record comes from `GET /users/{a}/versus/{b}/matches?type=2&season=N` (paged with `before`); matches from
other seasons and decayed matches are ignored, and a match with no winner counts as a draw. If that request
fails, the comparison is still shown without the record. Offline, the record is counted from the bundled and
cached matches.

## Data, caching and rate limits

* Matches come from `GET /users/{id}/matches?type=2&count=..&before=..` (ranked only, paged with
  `before`), then `GET /matches/{id}` for each.
* Everything is stored in one JSON file (default: `mcsr-compare/cache.json` inside your OS user cache
  directory). Finished matches are cached forever; nicknames for 24 hours; match lists for `-ttl`.
  The file is written atomically, and a corrupt file, or one written by an older version of the tool, is moved to `cache.json.bad` and the cache starts fresh.
* A sliding-window limiter keeps requests to 450 per 10 minutes (the API allows 500). HTTP 429 and 5xx
  responses are retried with back-off. If the API is unreachable, stale cached lists are used.
* `-offline` reads `sample/sample.json` (embedded in the binary) plus whatever is already cached, so a
  previously downloaded set of matches can be re-analysed with no network.

## Web UI

A "Need a name?" box lists 10 random players from the top 50 of the Elo leaderboard (`GET /leaderboard`) so
you can try the tool without knowing any names; clicking a name fills a username box and "Shuffle" picks a
new random ten. The leaderboard is cached for an hour (it is kept in the same JSON cache file); offline, the
box shows the bundled sample players instead.

`serve` exposes the page at `/` and a JSON API at `/api/compare?p1=..&p2=..&matches=..`, `/api/players/random` and `/api/info`.
The web UI accepts at most 100 matches per player (the command line allows 500): an uncached comparison
of 100 matches makes at most 209 API requests, so a single request cannot exhaust the rate limit and
two in a row still fit. Larger values get a 400 error. It only listens on localhost by default. Requests are processed one at a time so the rate limit is
shared fairly. The mean/median toggle works in the browser without a new request.

## Tests

```
go vet ./...
go test ./...
```

The tests cover timeline parsing and death classification, the outlier filter, summary statistics, the
rate limiter (with a fake clock), the cache, API pagination, retries and caching against a local fake
server, the bundled sample data with hand-checked expected values, the HTTP handlers and the CLI.

## Layout

```
main.go        command line, flags, subcommands
types.go       API and timeline types, event constants
client.go      HTTP client for api.mcsrranked.com
limiter.go     sliding-window rate limiter
cache.go       JSON file cache
source.go      live (cached) and offline data sources
analyze.go     metric extraction and aggregation
service.go     builds per-player reports and the comparison
render.go      terminal table output
server.go      HTTP server and JSON API
embedded.go    go:embed declarations
web/           embedded front end (HTML, CSS, JS)
sample/        bundled offline dataset
```

## Notes on how this was built

This section of the README is the only portion of the entire project that has been written by Garrett Payne instead of Claude, and here's why. This project was developed exclusively by an AI coding assistant (Claude) through a chat conversation for Garrett's CSCE 120 Honors Project. The assignment was to use *only* AI coding assistants to develop a substantial software project written in Go, without restriction on subject matter. 
