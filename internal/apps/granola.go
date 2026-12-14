package apps

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Granola exposes no recording confirmation here. Core Audio can tell us
// whether one of its processes is using input. We never read private notes.

// Granola is the Granola app at the last read.
type Granola struct {
	Installed bool      `json:"installed"`
	Known     bool      `json:"known"`
	Recording bool      `json:"recording"` // legacy field for observed input activity
	Since     time.Time `json:"since"`     // when the deck first saw input activity
	Observed  time.Time `json:"-"`         // time the input check began
}

const (
	granolaEvery = 5 * time.Second
	// GranolaID is Granola's bundle id; its helpers' ids begin with it (com.granola.app.helper).
	GranolaID = "com.granola.app"
	// GranolaNew requests a new note, which may start transcription.
	GranolaNew = "granola://new-document"
)

// Fresh allows a missed five-second poll. Known separately says whether
// this Mac could identify the apps using input.
func (g Granola) Fresh(now time.Time) bool {
	return !g.Observed.IsZero() && !g.Observed.After(now) && now.Sub(g.Observed) < 2*granolaEvery
}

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

// ReadGranola checks installation and audio input use now.
func (p *Poller) ReadGranola() Granola {
	p.mu.Lock()
	audio, places := p.audio, p.granolaAt
	p.mu.Unlock()
	g := Granola{}
	if p.cfg != nil && p.cfg.Console {
		g.Observed = p.now()
	}
	for _, place := range places {
		if fi, err := os.Stat(place); err == nil && fi.IsDir() {
			g.Installed = true
		}
	}
	inputs, known := audio()
	g.Known = known
	g.Recording = known && GranolaRecording(inputs)
	if g.Recording {
		g.Installed = true // active from somewhere this read did not look
	}
	return g
}

// readGranola preserves the start of a continuous run of input activity.
func (p *Poller) readGranola(_ context.Context, now time.Time) bool {
	g := p.ReadGranola()
	g.Observed = now
	p.mu.Lock()
	defer p.mu.Unlock()
	if g.Recording {
		g.Since = now
		if p.st.Granola.Recording {
			g.Since = p.st.Granola.Since
		}
	}
	previous := p.st.Granola
	previous.Observed = g.Observed
	p.st.Granola = g
	return previous != g
}

// GranolaTarget binds a request to a joined call or explicitly to no call.
func GranolaTarget(c Call) string {
	if c.Multiple() || c.NeedsReload() {
		return ""
	}
	if c.App != "" && c.Joined {
		return c.ID()
	}
	return "standalone"
}

// GranolaStillMatches checks the live provider just before dispatch. A
// browser may already have left the call ahead of the next poll. This
// check reads state only, without invoking a meeting control.
func (p *Poller) GranolaStillMatches(ctx context.Context, target string) bool {
	c := p.State().Call
	if target == "" || GranolaTarget(c) != target || ctx.Err() != nil {
		return false
	}
	if target == "standalone" {
		return p.VerifyNoCall(ctx) == nil
	}
	return p.VerifyCall(ctx, c) == nil
}
