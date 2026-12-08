package config

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Watch reads the settings file again after each change, once the file has been quiet for a moment, including a save
// that renames a new file over it, as editors do. A file that does not read comes with its error.
func TestWatchReadsTheFileAgainAfterAChange(t *testing.T) {
	old := settleFor
	settleFor = 30 * time.Millisecond
	t.Cleanup(func() { settleFor = old })
	dir := t.TempDir()
	_ = os.Chmod(dir, 0o700)
	path := filepath.Join(dir, "config.json")
	write := func(s string) {
		tmp := filepath.Join(dir, ".config.json.tmp")
		if err := os.WriteFile(tmp, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"gates":["merge"]}`)
	var mu sync.Mutex
	var got []string
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan struct{})
	go func() {
		_ = Watch(ctx, path, ready, func(c *Config, err error) {
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				got = append(got, "error")
				return
			}
			got = append(got, c.Gates[0])
		})
	}()
	<-ready
	wait := func(want ...string) {
		t.Helper()
		for i := 0; i < 300; i++ {
			mu.Lock()
			n := len(got)
			mu.Unlock()
			if n >= len(want) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(100 * time.Millisecond) // nothing more comes
		mu.Lock()
		defer mu.Unlock()
		if len(got) != len(want) {
			t.Fatalf("got %q, want %q", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
	}
	write(`{"gates":["apply"]}`)
	wait("apply")
	write(`{"gates":["merge"],}`) // a stray comma
	wait("apply", "error")
	for _, g := range []string{"a", "b", "merge"} { // three saves close together read once
		write(`{"gates":["` + g + `"]}`)
	}
	wait("apply", "error", "merge")
	if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wait("apply", "error", "merge")
}

// Same says whether two settings are the same once read: what a change must differ by to need a restart.
func TestSame(t *testing.T) {
	a, b := &Config{Gates: []string{"merge"}}, &Config{Gates: []string{"merge"}}
	a.fill()
	b.fill()
	if !Same(a, b) {
		t.Fatal("the same settings differ")
	}
	b.Tools = []string{"aws"}
	if Same(a, b) {
		t.Fatal("different tools are the same")
	}
}
