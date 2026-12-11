// Package store holds links, either in a single JSON file (Store) or in
// PostgreSQL (Postgres).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("link not found")
	ErrConflict = errors.New("code already in use")
)

type Link struct {
	Code      string     `json:"code"`
	URL       string     `json:"url"`
	Clicks    int64      `json:"clicks"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// Expired reports whether the link is past its expiry time.
func (l Link) Expired(now time.Time) bool {
	return l.ExpiresAt != nil && now.After(*l.ExpiresAt)
}

type Store struct {
	mu    sync.RWMutex
	path  string // empty = in-memory only (used by tests)
	links map[string]*Link
	seq   map[string]int64 // creation order, for stable sorting
	next  int64
}

// Open loads data from the JSON file, creating it if it does not exist.
// A path of ":memory:" or "" means nothing is written to disk.
func Open(path string) (*Store, error) {
	if path == ":memory:" {
		path = ""
	}
	s := &Store{path: path, links: map[string]*Link{}, seq: map[string]int64{}}
	if path == "" {
		return s, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.save()
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var list []Link
	if len(b) > 0 {
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("corrupt data file (%s): %w", path, err)
		}
	}
	// The file is stored oldest-first, so order is restored as-is.
	for i := range list {
		l := list[i]
		s.links[l.Code] = &l
		s.seq[l.Code] = s.next
		s.next++
	}
	return s, nil
}

// Ping reports whether the store is usable; the file store always is.
func (s *Store) Ping(context.Context) error { return nil }

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save()
}

func (s *Store) Create(_ context.Context, l Link) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.links[l.Code]; ok {
		return ErrConflict
	}
	s.links[l.Code] = &l
	s.seq[l.Code] = s.next
	s.next++
	return s.save()
}

func (s *Store) Get(_ context.Context, code string) (Link, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	l, ok := s.links[code]
	if !ok {
		return Link{}, ErrNotFound
	}
	return *l, nil
}

func (s *Store) IncrementClicks(_ context.Context, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[code]
	if !ok {
		return ErrNotFound
	}
	l.Clicks++
	return s.save()
}

// List returns up to limit links, newest first.
func (s *Store) List(_ context.Context, limit int) ([]Link, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.sorted()
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) Delete(_ context.Context, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.links[code]; !ok {
		return ErrNotFound
	}
	delete(s.links, code)
	delete(s.seq, code)
	return s.save()
}

// sorted returns a copy of all links, oldest first. Caller must hold the lock.
func (s *Store) sorted() []Link {
	out := make([]Link, 0, len(s.links))
	for _, l := range s.links {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return s.seq[out[i].Code] < s.seq[out[j].Code] })
	return out
}

// save writes to a temp file and renames it, so the data file is never left
// half-written if the process dies mid-write. Caller must hold the write lock.
func (s *Store) save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.sorted(), "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
