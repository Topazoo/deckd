package layout

import (
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
	"strings"
	"time"
)

func init() { RegisterPage("consoleaudio", audioDirectory) }

func audioFresh(in Input) bool {
	at := in.Apps.MacMic.Observed
	return !at.IsZero() && !at.After(in.Now) && in.Now.Sub(at) < 10*time.Second
}
func outputLabel(in Input) string {
	m := in.Apps.MacMic
	switch {
	case !audioFresh(in):
		return "Checking"
	case m.OutputMute == "on":
		return "Output muted"
	case m.OutputKnown:
		return "Output " + itoa(m.OutputVolume) + "%"
	case m.OutputMute == "off":
		return "Output on"
	}
	return "Output unknown"
}
func macControl(in Input) Key {
	m := in.Apps.MacMic
	if !audioFresh(in) || (!m.Known && m.InputMute == "") {
		return Key{Face: face.Key{Kind: face.Tile, Icon: "input-settings", Name: "Mac input", State: "Tap to check", Lane: face.Warn}, Tap: &Action{Kind: "refresh", Text: "mic", Label: "read microphone"}, Ident: "audio:refresh"}
	}
	muted := m.InputMute == "on" || m.Known && m.Volume == 0
	gain := m.GainWritable
	can := m.DeviceID != "" && (gain || m.MuteWritable && m.InputMute != "") && (m.InputMute != "on" || m.MuteWritable) && (!m.Known || m.Volume != 0 || gain)
	f := face.Key{Kind: face.Tile, Icon: "mac-input", Name: "Mic on", State: "Mac input", Lane: face.OK}
	want := "off"
	if m.Known {
		f.State = "Mac · " + itoa(m.Volume) + "%"
	}
	if m.InputMute == "" {
		f.Name = "Mic gain"
		f.Lane = face.Quiet
	}
	if muted {
		want = "on"
		f.Icon = "mac-input-muted"
		f.Name = "Muted"
		f.State = "Mac input"
		f.Lane = face.Turn
	}
	if !can {
		return flatKey(f.Icon, f.Name, "Read only", face.Warn, "audio:locked")
	}
	return Key{Face: f, Tap: &Action{Kind: "macMic", Text: want, InputTarget: m.DeviceID, Label: "Mac microphone " + want}, Ident: "mic:" + m.DeviceID + ":" + want}
}
func audioDevice(name string) string {
	if name == "" {
		return "Unread"
	}
	if strings.HasPrefix(name, "MacBook") {
		return "Built-in"
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(name, " Microphone"), " Speakers"))
}
func audioDirectory(in Input) (string, string, []Key) {
	m := in.Apps.MacMic
	status := "Checking"
	if !audioFresh(in) {
		m = apps.MacMic{}
	} else {
		status = m.Observed.Local().Format("15:04:05")
	}
	level := func(n int, known bool) string {
		if !known {
			return "Unread"
		}
		return itoa(n) + "%"
	}
	onOff := func(s string) string {
		switch s {
		case "on":
			return "Muted"
		case "off":
			return "On"
		}
		return "Unknown"
	}
	outputLane := face.Quiet
	if m.OutputMute == "on" {
		outputLane = face.Turn
	}
	refresh := Key{Ident: "audio:read", Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "Refresh"}, Tap: &Action{Kind: "refresh", Text: "mic", Label: "refresh audio"}}
	mic := macControl(in)
	if mic.Ident == "audio:refresh" {
		mic = flatKey("mac-input", "Mic", "Checking", face.Quiet, "audio:unread")
	}
	return "Mac audio", status, []Key{
		mic, meetingSetting("sound", "input-settings", "Sound", "Mac settings"), refresh,
		flatKey("mac-input", "Input", audioDevice(m.InputName), face.Quiet, "audio:input"),
		flatKey("microphone", "Gain", level(m.Volume, m.Known), face.Quiet, "audio:gain"),
		flatKey("broadcast", "Output", audioDevice(m.OutputName), face.Quiet, "audio:output"),
		flatKey("sliders", "Volume", level(m.OutputVolume, m.OutputKnown), face.Quiet, "audio:volume"),
		flatKey("toggle", "Speakers", onOff(m.OutputMute), outputLane, "audio:mute"),
	}
}

// A short page ends where its content ends. Never insert unrelated commands
// or change the meaning of a spare key as the length of the list fluctuates.
func consoleBackdrop(in Input, keys *[N]Key) {
	name := in.View.Name
	if name == "" || name == "home" || strings.Contains(name, ":") || fits(pageLayout(in.Cfg, name)) {
		return
	}
	if !builtin[name] && !strings.HasPrefix(name, "console") {
		switch name {
		case "callsetup", "meetings", "autoapprove", "browser", "slack", "aws":
		default:
			return
		}
	}
	if name == "gallery" && len(in.Cfg.Gallery.Items) > 0 && keys[11].Face.Kind == face.Blank {
		keys[11] = landscapeKey(in)
	}
	scene := "idle"
	for _, k := range keys {
		switch {
		case k.Face.Lane == face.Stall:
			scene = "failed"
		case k.Face.Lane == face.Turn && scene != "failed":
			scene = "waiting"
		case k.Face.Lane == face.Work && scene == "idle":
			scene = "working"
		}
	}
	// Whenever a directory fits in exactly two rows, separate them with
	// one continuous picture. Never move pinned controls, guards or pagers.
	if keys[0].Ident == "back" && keys[1].Face.Title && !(name == "consoleaws" && in.View.ID == "") {
		twoRows := true
		for i, k := range keys {
			if (k.Face.Kind == face.Blank) != (i >= 2*Cols) || (k.Tap != nil && k.Tap.Kind == "page") {
				twoRows = false
				break
			}
		}
		if twoRows {
			copy(keys[2*Cols:], keys[Cols:2*Cols])
			for i := range Cols {
				f := face.Key{Kind: face.Flat, Icon: "scenery", Head: scene, Col: i, Wide: Cols, Tall: 1}
				keys[Cols+i] = Key{Ident: "scene:" + name + ":" + itoa(i), Face: f}
			}
			return
		}
	}
	// One horizon for the whole page. Above it use a quiet star field,
	// even if the final row has room for only part of the waterfront.
	horizonRow := 0
	for i, k := range keys {
		if k.Face.Kind == face.Blank {
			horizonRow = i / Cols
		}
	}
	for i, k := range keys {
		if k.Face.Kind != face.Blank {
			continue
		}
		f := face.Key{Kind: face.Flat, Icon: "scenery", Head: scene, Col: i % Cols, Wide: Cols, Tall: 1, Row: horizonRow - i/Cols}
		keys[i] = Key{Ident: "scene:" + name + ":" + itoa(i), Face: f}
	}
}
