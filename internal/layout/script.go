package layout

import (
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
	case !ran:
		return Key{Face: face.Key{Kind: face.Object, Head: strings.ToUpper(name), Name: "starting", Lane: face.Quiet}, Ident: ident}
	case r.Good.IsZero():
		return Key{Face: face.Key{Kind: face.Text, Lines: []string{name + " failed", r.Error}, Lane: face.Stall}, Ident: ident}
	}
	o := r.Out
	f := face.Key{Kind: face.Object, Head: firstNonEmpty(o.Head, strings.ToUpper(name)), Name: o.Name, State: o.State, HeadRight: o.Right, Lane: face.Quiet}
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

// holdWords says how long to hold: 1 SECOND, 2.5 SECONDS.
func holdWords(ms int) string {
	if ms == 1000 {
		return "1 SECOND"
	}
	return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " SECONDS"
}
