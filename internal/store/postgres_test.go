package store

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// Runs only when TEST_DATABASE_URL points at a disposable database.
func TestPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	p, err := OpenPostgres(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	code := "t" + time.Now().Format("150405.000000")
	l := Link{Code: code, URL: "https://go.dev", CreatedAt: time.Now().UTC().Truncate(time.Second)}
	if err := p.Create(ctx, l); err != nil {
		t.Fatal(err)
	}
	if err := p.Create(ctx, l); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := p.IncrementClicks(ctx, code); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()

	got, err := p.Get(ctx, code)
	if err != nil || got.Clicks != 20 || !got.CreatedAt.Equal(l.CreatedAt) {
		t.Fatalf("get: %+v %v", got, err)
	}
	list, err := p.List(ctx, 1)
	if err != nil || len(list) != 1 || list[0].Code != code {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := p.Delete(ctx, code); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(ctx, code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}
