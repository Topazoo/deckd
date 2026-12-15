package apps

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestConsoleGranolaObservation(t *testing.T) {
	p := newPoller(&fake{}, "")
	p.cfg.Console = true
	p.SetGranolaPlaces([]string{t.TempDir()})
	known, active := true, false
	p.SetAudio(func() ([]string, bool) {
		if active {
			return []string{GranolaID + ".helper"}, known
		}
		return nil, known
	})
	now := t0
	p.now = func() time.Time { return now }
	if read := p.ReadGranola(); !read.Observed.Equal(t0) || !read.Fresh(t0) || read.Fresh(t0.Add(-time.Nanosecond)) || read.Fresh(t0.Add(10*time.Second)) {
		t.Fatalf("freshness: %+v", read)
	}
	if (Granola{}).Fresh(t0) {
		t.Fatal("missing observation treated as current")
	}
	ctx := context.Background()
	if !p.readGranola(ctx, t0) {
		t.Fatal("first read not reported")
	}
	now = t0.Add(5 * time.Second)
	if p.readGranola(ctx, now) || !p.State().Granola.Observed.Equal(now) {
		t.Fatalf("timestamp only: %+v", p.State().Granola)
	}
	active = true
	start := now.Add(5 * time.Second)
	if !p.readGranola(ctx, start) || p.readGranola(ctx, start.Add(5*time.Second)) {
		t.Fatal("activity should produce exactly one update")
	}
	g := p.State().Granola
	if !g.Since.Equal(start) || !g.Observed.After(start) {
		t.Fatalf("input start moved: %+v", g)
	}
	if data, err := json.Marshal(g); err != nil || strings.Contains(strings.ToLower(string(data)), "observed") {
		t.Fatalf("observation escaped: %s %v", data, err)
	}
	known = false
	if !p.readGranola(ctx, start.Add(10*time.Second)) || p.State().Granola.Known || p.State().Granola.Recording {
		t.Fatalf("lost audio: %+v", p.State().Granola)
	}
}
