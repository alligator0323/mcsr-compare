// Command mcsr-compare compares two MCSR Ranked players using the public
// API at api.mcsrranked.com. See README.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"
)

const usage = `mcsr-compare - compare two MCSR Ranked players

Usage:
  mcsr-compare compare [flags] <player1> <player2>   print a terminal table
  mcsr-compare serve   [flags]                       start the local web UI

Common flags (run a command with -h to see all of them):
  -matches N      recent ranked matches per player (default 50, max 500)
  -offline        use only the bundled sample data and cached matches
  -cache PATH     JSON cache file ("none" disables the cache)

Try it without a network connection:
  mcsr-compare compare -offline Infume like_stars
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "compare":
		return runCompare(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

// commonFlags are shared by compare and serve.
type commonFlags struct {
	cachePath        string
	matches          int
	offline          bool
	listTTL          time.Duration
	baseURL          string
	skipForfeits     bool
	noFortressFilter bool
	fortressWindow   time.Duration
}

func (c *commonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&c.cachePath, "cache", "", `cache file (default: your user cache directory; "none" disables)`)
	fs.IntVar(&c.matches, "matches", defaultMatches, "number of recent ranked matches to analyse per player")
	fs.BoolVar(&c.offline, "offline", false, "never call the API; use bundled sample data plus cached matches")
	fs.DurationVar(&c.listTTL, "ttl", 10*time.Minute, "how long a cached match list is considered fresh")
	fs.StringVar(&c.baseURL, "api", defaultBaseURL, "API base URL")
	fs.BoolVar(&c.skipForfeits, "skip-forfeits", false, "ignore matches the player themselves forfeited")
	fs.BoolVar(&c.noFortressFilter, "no-fortress-filter", false, "keep early fortress entries in the fortress average")
	fs.DurationVar(&c.fortressWindow, "fortress-window", 30*time.Second, "exclude a fortress reached before, or within this long after, entering the bastion")
}

func (c *commonFlags) options() Options {
	return Options{
		Matches:          c.matches,
		SkipForfeits:     c.skipForfeits,
		NoFortressFilter: c.noFortressFilter,
		FortressWindow:   c.fortressWindow,
	}.normalize()
}

func (c *commonFlags) cacheFile() string {
	switch c.cachePath {
	case "none":
		return ""
	case "":
		dir, err := os.UserCacheDir()
		if err != nil {
			return "mcsr-compare-cache.json"
		}
		return filepath.Join(dir, "mcsr-compare", "cache.json")
	}
	return c.cachePath
}

// build creates the data source selected by the flags.
func (c *commonFlags) build(stderr io.Writer) (Source, []string, error) {
	cache, err := OpenCache(c.cacheFile())
	if err != nil {
		fmt.Fprintln(stderr, "warning:", err)
	}
	if c.offline {
		ds, err := LoadSample()
		if err != nil {
			return nil, nil, err
		}
		off := NewOfflineSource(ds, cache)
		return off, off.KnownPlayers(), nil
	}
	return NewCachedSource(NewAPIClient(c.baseURL), cache, c.listTTL), nil, nil
}

func flush(src Source) {
	if f, ok := src.(interface{ Flush() error }); ok {
		if err := f.Flush(); err != nil {
			fmt.Fprintln(os.Stderr, "warning: could not save cache:", err)
		}
	}
}

// parseInterspersed lets flags appear before, between or after the
// positional arguments (the standard flag package stops at the first one).
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func runCompare(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	cf.register(fs)
	stat := fs.String("stat", "mean", "statistic to show: mean or median")
	asJSON := fs.Bool("json", false, "print the full result as JSON instead of tables")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) != 2 {
		fmt.Fprintln(stderr, "usage: mcsr-compare compare [flags] <player1> <player2>")
		return 2
	}
	if *stat != "mean" && *stat != "median" {
		fmt.Fprintln(stderr, "error: -stat must be mean or median")
		return 2
	}
	src, _, err := cf.build(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	progress := func(msg string) { fmt.Fprintln(stderr, msg) }
	cmp, err := CompareNames(ctx, src, pos[0], pos[1], cf.options(), cf.offline, progress)
	flush(src)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(cmp); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		return 0
	}
	RenderComparison(stdout, cmp, *stat)
	return 0
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	cf.register(fs)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) != 0 {
		fmt.Fprintln(stderr, "usage: mcsr-compare serve [flags]")
		return 2
	}
	src, players, err := cf.build(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	srv := NewServer(src, cf.options(), cf.offline, players)
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	fmt.Fprintf(stdout, "Serving on http://%s (Ctrl+C to stop)\n", *addr)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(sctx)
	}
	flush(src)
	return 0
}
