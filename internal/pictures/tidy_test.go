package pictures

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Tidy lets go of pictures not drawn for a while without waiting for another picture to be drawn.
func TestTidyLetsGoWithoutADraw(t *testing.T) {
	s := New("", nil, nil, nil)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	s.pics["old"] = &picture{used: now.Add(-forget - time.Minute), pixels: 100}
	s.pics["new"] = &picture{used: now.Add(-time.Minute), pixels: 100}
	old := tidyEvery
	tidyEvery = 5 * time.Millisecond
	defer func() { tidyEvery = old }()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Tidy(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.Lock()
		_, kept := s.pics["old"]
		_, fresh := s.pics["new"]
		s.mu.Unlock()
		if !kept && fresh {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after 2 s: old kept %v, new kept %v", kept, fresh)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

// CleanCache deletes fetched pictures unused for cacheKeep and fetches that never finished, and keeps the rest.
func TestCleanCacheKeepsWhatIsUsed(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	write := func(name string, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := write("aaaaaaaaaaaaaaaaaaaaaaaa.gif", cacheKeep+time.Hour)
	fresh := write("bbbbbbbbbbbbbbbbbbbbbbbb.png", time.Hour)
	stuck := write("cccccccccccccccccccccccc.gif.part", time.Hour)
	going := write("dddddddddddddddddddddddd.gif.part", time.Second)
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if n := CleanCache(dir, now); n != 2 {
		t.Errorf("deleted %d, want 2", n)
	}
	for p, want := range map[string]bool{old: false, fresh: true, stuck: false, going: true, filepath.Join(dir, "folder"): true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s: kept %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}
