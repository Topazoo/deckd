package app

import (
	"errors"
	"testing"

	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/host"
	"github.com/topazoo/deckd/internal/wire"
)

// deckd doctor's line for an extension says what it adds, and which tiles the grid names that it does not have.
func TestDoctorsExtensionLine(t *testing.T) {
	r := host.Report{Name: "counter", Manifest: host.Manifest{Protocol: 1, Version: "1.0.0", Tiles: []string{"count"},
		Pages: []string{"count"}, Actions: []host.ActionSpec{{Kind: "add", Effect: wire.Go}, {Kind: "reset", Effect: wire.Do}}}}
	if got, want := extensionLine(r), "counter: protocol 1, version 1.0.0; tiles count; pages count; actions add (go), reset (do)"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	r.Manifest = host.Manifest{Protocol: 1}
	r.Missing = []string{"later"}
	if got, want := extensionLine(r), "counter: protocol 1, version (none); tiles (none); pages (none); actions (none); the grid or place names later, which it does not have"; got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if got := extensionLine(host.Report{Name: "x", Err: errors.New("initialize: no answer")}); got != "x: initialize: no answer" {
		t.Fatalf("an error: %q", got)
	}
}

// deckd frame -view takes an extension's page as <extension>:<page>[:<id>], and deckd's own as <page>[:<id>].
func TestFrameViewNamesAnExtensionsPage(t *testing.T) {
	cfg := &config.Config{Extensions: map[string]config.Extension{"counter": {Command: []string{"/bin/true"}}}}
	for view, want := range map[string][2]string{
		"home":                   {"home", ""},
		"pr:acme/sky#3":          {"pr", "acme/sky#3"},
		"counter:count":          {"counter:count", ""},
		"counter:detail:north:1": {"counter:detail", "north:1"},
		"page:tools":             {"page:tools", ""}, // a page of the settings, by its whole name
	} {
		if v := frameView(view, cfg); v.Name != want[0] || v.ID != want[1] {
			t.Errorf("%s: %q %q, want %q %q", view, v.Name, v.ID, want[0], want[1])
		}
	}
}
