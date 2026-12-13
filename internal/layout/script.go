package layout

import (
	"github.com/topazoo/deckd/internal/config"
	"strconv"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/scripts"
)

// scriptLanes are the colours a script's output names: the protocol's lanes, and the names keys take in the libraries
// (your-turn, busy, stuck, done, alert, warning, idle), so either works (customization review, E8).
var scriptLanes = map[string]face.Lane{"decide": face.Decide, "stall": face.Stall, "turn": face.Turn, "work": face.Work, "ok": face.OK,
	"quiet": face.Quiet, "notice": face.Notice, "warn": face.Warn, "your-turn": face.Turn, "busy": face.Work, "stuck": face.Stall,
	"done": face.OK, "alert": face.Notice, "warning": face.Warn, "idle": face.Quiet}

// scriptKeys draws a script tile ("script:<name>" in the grid) from the script's last output.
func scriptKeys(name string) Tile {
	return TileFunc(func(in Input, n int) []Key {
		return []Key{scriptKey(in, name)}
	})
}

func scriptKey(in Input, name string) Key {
	sc, configured := in.Cfg.Scripts[name]
	r, ran := in.Ext["script:"+name].(scripts.Result)
	ident := "script:" + name
	switch {
	case !configured:
		return Key{Face: face.Key{Kind: face.Text, Lines: []string{"no script", name}, Lane: face.Stall}, Ident: ident}
	case sc.HoldOnly():
		return holdOnlyKey(name, sc)
	case !ran:
		return Key{Face: face.Key{Kind: face.Object, Head: strings.ToUpper(name), Name: "starting", Lane: face.Quiet}, Ident: ident}
	case r.Good.IsZero():
		return Key{Face: face.Key{Kind: face.Text, Lines: []string{name + " failed", r.Error}, Lane: face.Stall}, Ident: ident}
	}
	o := r.Out
	f := face.Key{Kind: face.Object, Head: firstNonEmpty(o.Head, strings.ToUpper(name)), Name: o.Name, State: o.State, HeadRight: o.Right, Lane: face.Quiet}
	if o.Icon != "" || scriptPicture(o.Image) { // a button with its picture: the name its words, the state its line
		f = face.Key{Kind: face.Tile, Icon: o.Icon, Name: firstNonEmpty(o.Name, o.Head, strings.ToUpper(name)), State: o.State, Lane: face.Quiet}
		if scriptPicture(o.Image) {
			f.Image, f.Icon = o.Image, ""
		}
	}
	if l, ok := scriptLanes[o.Lane]; ok {
		f.Lane = l
	}
	stale := !r.OK || in.Now.Sub(r.Good) > 3*sc.Interval()
	if stale {
		m := int(in.Now.Sub(r.Good).Minutes())
		f.StaleMin = &m
	}
	k := Key{Face: f, Ident: ident + "|" + o.Name + "|" + o.State}
	switch {
	case o.Open != "":
		k.Tap = &Action{Kind: "url", URL: o.Open, Label: name}
	case o.Copy != "":
		k.Tap = &Action{Kind: "copy", Text: o.Copy, Label: name}
	}
	if sc.Hold != nil && o.Armed && !stale {
		ms := sc.Hold.Ms
		if ms < int(DoHold/time.Millisecond) {
			ms = int(DoHold / time.Millisecond)
		}
		k.Hold = &Action{Kind: "run", Text: name, Label: firstNonEmpty(sc.Hold.Label, name)}
		k.HoldMs = ms
		k.Ident += "|armed"
		if k.Tap == nil { // a key whose only action is a hold says so when tapped
			k.Tap = &Action{Kind: "say", Lines: []string{"HOLD FOR", holdWords(ms), "TO RUN " + strings.ToUpper(k.Hold.Label)}}
		}
	}
	return k
}

// holdOnlyKey is a script with a hold and no command: a button, always armed, whose hold runs the settings' command,
// with its title and icon from the settings. A tap says to hold.
func holdOnlyKey(name string, sc config.Script) Key {
	ms := max(sc.Hold.Ms, int(DoHold/time.Millisecond))
	label := firstNonEmpty(sc.Hold.Label, name)
	return Key{Face: face.Key{Kind: face.Tile, Icon: firstNonEmpty(sc.Icon, "terminal"), Name: firstNonEmpty(sc.Title, strings.ToUpper(name)),
		State: "HOLD " + holdWords(ms), Lane: face.Quiet},
		Tap:    &Action{Kind: "say", Lines: []string{"HOLD FOR", holdWords(ms), "TO RUN " + strings.ToUpper(label)}},
		Hold:   &Action{Kind: "run", Text: name, Label: label},
		HoldMs: ms, Ident: "script:" + name + "|armed"}
}

// holdWords says how long to hold: 1 SECOND, 2.5 SECONDS.
func holdWords(ms int) string {
	if ms == 1000 {
		return "1 SECOND"
	}
	return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " SECONDS"
}

// scriptPicture says whether a script's image is a picture address deckd reads: a full path, ~/, an https address or
// a data:image address, as an extension's key takes.
func scriptPicture(a string) bool {
	switch {
	case a == "":
		return false
	case strings.HasPrefix(a, "https://"):
		return config.WebURL(a)
	case strings.HasPrefix(a, "data:"):
		return strings.HasPrefix(a, "data:image/") && strings.Contains(a, ";base64,")
	}
	return strings.HasPrefix(a, "/") || strings.HasPrefix(a, "~/")
}
