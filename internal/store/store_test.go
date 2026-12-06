package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "links.json")

	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, c := range []string{"one", "two", "three"} {
		if err := s.Create(ctx, Link{Code: c, URL: "https://x.com/" + c, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Create(ctx, Link{Code: "one", URL: "https://dup"}); err != ErrConflict {
		t.Fatalf("duplicate: err=%v", err)
	}
	s.IncrementClicks(ctx, "two")
	s.Delete(ctx, "one")
	s.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := s2.List(ctx, 10)
	if len(list) != 2 || list[0].Code != "three" || list[1].Code != "two" || list[1].Clicks != 1 {
		t.Fatalf("after restart: %+v", list)
	}
	if _, err := s2.Get(ctx, "one"); err != ErrNotFound {
		t.Fatalf("deleted link still exists: %v", err)
	}
}
