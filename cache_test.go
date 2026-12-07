package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "cache.json")
	c, err := OpenCache(path)
	if err != nil {
		t.Fatal(err)
	}
	c.PutUser("infume", User{UUID: "u1", Nickname: "Infume"})
	c.PutList("u1", []int{3, 2, 1}, 10)
	c.PutMatch(&Match{ID: 3, Timelines: []TimelineEvent{{UUID: "u1", Time: 5, Type: EvNetherEnter}}})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	c2, err := OpenCache(path)
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := c2.GetUser("infume"); !ok || e.User.UUID != "u1" {
		t.Errorf("user not restored: %+v %v", e, ok)
	}
	if e, ok := c2.GetList("u1"); !ok || len(e.IDs) != 3 || e.Requested != 10 {
		t.Errorf("list not restored: %+v %v", e, ok)
	}
	if m, ok := c2.GetMatch(3); !ok || len(m.Timelines) != 1 {
		t.Errorf("match not restored: %+v %v", m, ok)
	}
}

func TestCacheCorruptFileIsMovedAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := OpenCache(path)
	if err == nil {
		t.Error("expected a warning for a corrupt cache")
	}
	if c == nil {
		t.Fatal("cache must still be usable")
	}
	if _, statErr := os.Stat(path + ".bad"); statErr != nil {
		t.Errorf("corrupt file was not moved aside: %v", statErr)
	}
}

func TestMemoryOnlyCache(t *testing.T) {
	c, err := OpenCache("")
	if err != nil {
		t.Fatal(err)
	}
	c.PutMatch(&Match{ID: 1})
	if err := c.Save(); err != nil {
		t.Errorf("memory-only Save should be a no-op, got %v", err)
	}
}
