package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Granola, the meeting notes app, for a key that says whether a call is being recorded and starts a recording on a
// hold. Granola records by taking audio input, so "recording" is any of its processes doing so in CoreAudio's list
// (audioInputs): no permission, and no reading Granola's own files, which hold the notes. A recording starts by
// Granola's own link, granola://new-document, which makes a note and starts transcribing.

// Granola is the Granola app at the last read.
type Granola struct {
	Installed bool `json:"installed"`
	// Known: this Mac says which apps take audio input (macOS 14.2 and later), so Recording means something
	Known     bool      `json:"known"`
	Recording bool      `json:"recording"`
	Since     time.Time `json:"since"` // when the deck first read the recording
}

const (
	granolaEvery = 5 * time.Second
	// GranolaID is Granola's bundle id; its helpers' ids begin with it (com.granola.app.helper).
	GranolaID = "com.granola.app"
	// GranolaNew is Granola's link for a new note that starts transcribing at once.
	GranolaNew = "granola://new-document"
)

// granolaPlaces are where a Mac keeps Granola: /Applications, or the Applications folder in home.
func granolaPlaces() []string {
	out := []string{"/Applications/Granola.app"}
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(h, "Applications", "Granola.app"))
	}
	return out
}

// GranolaRecording reports whether one of the bundle ids taking audio input is Granola's.
func GranolaRecording(inputs []string) bool {
	for _, b := range inputs {
		if b == GranolaID || strings.HasPrefix(b, GranolaID+".") {
			return true
		}
	}
	return false
}

// SetAudio replaces where the poller reads which apps take audio input (CoreAudio's list), for tests.
func (p *Poller) SetAudio(f func() ([]string, bool)) {
	p.mu.Lock()
	p.audio = f
	p.mu.Unlock()
}

// SetGranolaPlaces replaces where the poller looks for Granola.app, for tests.
func (p *Poller) SetGranolaPlaces(places []string) {
	p.mu.Lock()
	p.granolaAt = places
	p.mu.Unlock()
}

// ReadGranola reads Granola now: whether it is installed and whether it records.
func (p *Poller) ReadGranola() Granola {
	p.mu.Lock()
	audio, places := p.audio, p.granolaAt
	p.mu.Unlock()
	g := Granola{}
	for _, place := range places {
		if fi, err := os.Stat(place); err == nil && fi.IsDir() {
			g.Installed = true
		}
	}
	inputs, known := audio()
	g.Known = known
	g.Recording = known && GranolaRecording(inputs)
	if g.Recording {
		g.Installed = true // recording from somewhere this read did not look
	}
	return g
}

// readGranola is the poller's read: it keeps when a recording was first seen, and reports whether anything changed.
func (p *Poller) readGranola(_ context.Context, now time.Time) bool {
	g := p.ReadGranola()
	p.mu.Lock()
	defer p.mu.Unlock()
	if g.Recording {
		g.Since = now
		if p.st.Granola.Recording {
			g.Since = p.st.Granola.Since
		}
	}
	if p.st.Granola == g {
		return false
	}
	p.st.Granola = g
	return true
}
