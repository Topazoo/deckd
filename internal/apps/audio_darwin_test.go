//go:build darwin && cgo

package apps

import (
	"strings"
	"sync"
	"testing"
)

// CoreAudio's own list on this Mac: bundle ids with no spaces or empty lines, and safe to read from several
// goroutines at once (the C side has one buffer).
func TestAudioInputsOnThisMac(t *testing.T) {
	ids, ok := audioInputs()
	if !ok {
		t.Skip("this macOS keeps no list of the processes using audio (before 14.2)")
	}
	for _, id := range ids {
		if id == "" || strings.ContainsAny(id, " \t\n") {
			t.Fatalf("not a bundle id: %q", id)
		}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := audioInputs(); !ok {
				t.Error("a second reader could not read")
			}
		}()
	}
	wg.Wait()
}
