package layout

import (
	"fmt"
	"strings"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/face"
)

func init() {
	RegisterTile("consolemeeting", one(consoleMeetingKey))
	RegisterTile("consolemic", one(consoleMicKey))
	RegisterTile("consolecamera", one(consoleCameraKey))
	RegisterPage("callsetup", callSetup)
}

// App names are confined to the manual launchers. In the normal page the
// provider supplies one mark and a snapshot of the available controls.
func providerName(app string) string {
	switch app {
	case "meet":
		return "Meet"
	case "teams":
		return "Teams"
	case "zoom":
		return "Zoom"
	}
	return ""
}
func providerMark(c apps.Call) string {
	if providerName(c.App) != "" {
		return c.App
	}
	return "users"
}
func meetingLive(c apps.Call) bool {
	return !c.Multiple() && !c.NeedsReload() && c.App != "" && c.Joined
}

// An outdated browser can report presence without a valid control target.
// Give the device its own seat even when no call action can be sent.
func separateMacMic(c apps.Call) bool {
	return c.Multiple() || c.Joined || c.NeedsReload() || (c.App != "" && c.Err != "" && c.Err != "NO MENU")
}

func systemMicMuted(in Input) bool {
	return audioFresh(in) && (macMuted(in) || in.Apps.MacMic.InputMute == "on")
}

// Reuse the direction, freshness and input identity checks from Mac audio.
// A positive gain alone does not prove the hardware mute switch is open.
func meetingMacMic(in Input) Key {
	k := macControl(in)
	if k.Tap != nil && k.Tap.Kind == "macMic" {
		switch {
		case k.Tap.Text == "on":
			k.Face.Name, k.Face.State, k.Face.Lane = "Mac muted", "Tap to unmute", face.Stall
		case in.Apps.MacMic.InputMute == "off":
			k.Face.Name, k.Face.State = "Mac mic on", "Tap to mute"
		default:
			k.Face.Name = "Mac gain"
		}
	} else if k.Tap == nil {
		k.Face.Name = "Mac mic"
		if systemMicMuted(in) {
			k.Face.Name = "Mac muted"
		}
	}
	return k
}

func reloadHint(c apps.Call) string {
	if c.Err == apps.ReloadTab {
		return "Reload tab"
	}
	return "Reload ext"
}

func elapsedCall(t, now time.Time) string {
	if t.IsZero() || now.Before(t) {
		return "In call"
	}
	n := int(now.Sub(t).Seconds())
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%02d:%02d", n/60, n%60)
}

func granolaAudio(in Input) bool {
	g := in.Apps.Granola
	return g.Fresh(in.Now) && g.Known && g.Recording
}

func consoleMeetingKey(in Input) Key {
	c := in.Apps.Call
	k := hubKey("consolemeeting", "users", "No meeting", "Controls", face.Quiet)
	switch {
	case c.Multiple():
		k.Face.Name, k.Face.State, k.Face.Lane = "Multiple calls", "Check calls", face.Warn
	case c.NeedsReload():
		k.Face.Icon, k.Face.Name, k.Face.State, k.Face.Lane = "browsers", "Call setup", reloadHint(c), face.Warn
	case meetingLive(c):
		k.Face.Icon, k.Face.Name, k.Face.State = providerMark(c), "In call", elapsedCall(c.Since, in.Now)
		k.Ident, k.Face.Lane = "call:consolemeeting", face.Work
		if c.Share == "on" {
			k.Face.Name, k.Face.Lane = "Sharing", face.Turn
		}
		if c.Err != "" {
			k.Face.State, k.Face.Lane = "Check access", face.Warn
		}
	case granolaAudio(in):
		k.Face.Name, k.Face.Icon, k.Face.State, k.Face.Lane = "Granola", "granola", "Audio active", face.Work
	case c.Err != "":
		k.Face.State, k.Face.Lane = "Check access", face.Warn
	case in.Apps.Pairing.Code != "":
		k.Face.State, k.Face.Lane = "Pair request", face.Turn
	default:
		if _, ok := joinKey(in); ok {
			k.Face.Name, k.Face.State, k.Face.Lane = "Meeting", "Join soon", face.Turn
		} else if c.App != "" {
			k.Face.State = "Lobby open"
		} else if log, ok := lastMeeting(in); ok {
			n := len(log.rows)
			k.Face.Name, k.Face.State, k.Face.Lane = "Last call", itoa(n)+plural(n, " mark", " marks"), face.Work
			if strings.HasPrefix(log.id, "granola:") {
				k.Face.Name = "Last note"
			}
		}
	}
	k.Face.Rec = granolaAudio(in)
	if separateMacMic(c) && systemMicMuted(in) {
		// This stays a navigation key. Never unmute from a tap meant to open Meeting.
		k.Face.Icon, k.Face.Name = "mac-input-muted", "Mac muted"
		k.Face.State, k.Face.Lane = "Mic controls", face.Stall
	}
	return k
}

func meetingControl(c apps.Call, k Key) Key {
	for _, a := range []*Action{k.Tap, k.Hold} {
		if a != nil && (a.Kind == "call" || a.Kind == "callfront" || a.Kind == "leave") {
			a.ID = c.ID()
		}
	}
	k.Ident += ":" + c.ID()
	return k
}

func missingControl(icon, title, reason string) Key {
	k := flatKey(icon, title, reason, face.Quiet, "meeting:inactive:"+icon)
	if reason == "Multiple calls" {
		k.Face.Lane = face.Warn
	}
	return k
}
func unavailable(in Input, icon, title string) Key {
	c := in.Apps.Call
	switch {
	case c.Multiple():
		return missingControl(icon, title, "Multiple calls")
	case c.NeedsReload():
		return missingControl(icon, title, reloadHint(c))
	case c.Err != "":
		return missingControl(icon, title, "Check setup")
	case !meetingLive(c):
		return missingControl(icon, title, "No meeting")
	default:
		return missingControl(icon, title, "Unavailable")
	}
}

// In a meeting the mic controls only that meeting. A muted Mac is an
// independent warning, never permission to turn on an input for every app.
func consoleMicKey(in Input) Key {
	c := in.Apps.Call
	// An idle legacy browser worker can report a reload with no meeting at
	// all. It must not disable the ordinary Mac input key on Home.
	idleReload := c.NeedsReload() && c.App == "" && !c.Joined && !c.Multiple() &&
		(in.View.Name == "home" || in.View.Name == "")
	if !separateMacMic(c) || idleReload {
		k := macControl(in)
		if idleReload {
			k = meetingMacMic(in)
		}
		if k.Tap != nil && k.Tap.Kind == "macMic" {
			k.Tap.ID = "no-call"
		}
		return k
	}
	if !meetingLive(c) || c.Mic != "on" && c.Mic != "off" {
		return unavailable(in, "microphone", "Call mic")
	}
	want := "off"
	f := face.Key{Kind: face.Tile, Icon: "microphone", Name: "Call mic on", State: "Tap to mute", Lane: face.OK}
	if c.Mic == "off" {
		want = "on"
		f.Icon = "microphone-slash"
		f.Name = "Call muted"
		f.State = "Tap to unmute"
		f.Lane = face.Turn
	}
	if systemMicMuted(in) {
		f.State = "Mac muted"
		f.Lane = face.Warn
	}
	return meetingControl(c, Key{Face: f, Ident: "call:mic", Tap: &Action{Kind: "call", Text: "mic", Want: want, Label: "call microphone " + want}})
}

func consoleCameraKey(in Input) Key {
	c := in.Apps.Call
	if !meetingLive(c) || c.Cam != "on" && c.Cam != "off" {
		return unavailable(in, "video-camera-slash", "Camera")
	}
	k := callCamKey(in)
	k.Face.Name, k.Face.State = "Camera on", "Tap to stop"
	if c.Cam == "off" {
		k.Face.Name, k.Face.State = "Camera off", "Tap to start"
	}
	return meetingControl(c, k)
}

func meetingReturn(in Input) Key {
	c := in.Apps.Call
	switch {
	case c.Multiple():
		return Key{Face: face.Key{Kind: face.Tile, Icon: "warning", Name: "Multiple calls", State: "Tap to rescan", Lane: face.Warn}, Tap: &Action{Kind: "refresh", Text: "call", Label: "rescan calls"}, Ident: "meeting:multiple"}
	case c.NeedsReload():
		return Key{Face: face.Key{Kind: face.Tile, Icon: "browsers", Name: reloadHint(c), State: "Tap to rescan", Lane: face.Warn}, Tap: &Action{Kind: "refresh", Text: "call", Label: "rescan calls"}, Ident: "meeting:reload"}
	case meetingLive(c):
		k := Key{Face: face.Key{Kind: face.Tile, Icon: providerMark(c), Name: "Return", State: elapsedCall(c.Since, in.Now), Mark: face.MarkOut, Lane: face.Work}, Ident: "call:front", Tap: &Action{Kind: "callfront", Label: "return to call"}}
		return meetingControl(c, k)
	}
	if k, ok := joinKey(in); ok {
		k.Face.Icon, k.Face.Name, k.Face.State = "calendar-soon", "Join", "Scheduled"
		return k
	}
	if c.App != "" && c.Err == "" {
		return meetingControl(c, Key{Face: face.Key{Kind: face.Tile, Icon: providerMark(c), Name: "Lobby", State: "Open call", Mark: face.MarkOut, Lane: face.Quiet}, Tap: &Action{Kind: "callfront", Label: "show lobby"}, Ident: "meeting:lobby"})
	}
	if k, ok := meetTabKey(in); ok {
		k.Face.Icon, k.Face.Name, k.Face.State = "meet", "Open tab", "Not joined"
		k.Ident = "meeting:open-tab"
		return k
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "No meeting", State: "Tap to rescan"}, Tap: &Action{Kind: "refresh", Text: "call", Label: "rescan calls"}, Ident: "meeting:rescan"}
}

func meetingCalendar(in Input) Key {
	if k, ok := meetingsKey(in); ok {
		k.Face.Icon, k.Face.Name = "calendar-day", "Agenda"
		return k
	}
	return Key{Face: face.Key{Kind: face.Tile, Icon: "calendar-day", Name: "Calendar", State: "Open agenda", Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "meetingApp", Text: "calendar", Label: "open Calendar"}, Ident: "meeting:calendar"}
}

// Opening existing notes and requesting a new transcription have separate
// gestures and separate keys. The only signal Core Audio verifies is input use.
func meetingNotes(in Input) (Key, Key) {
	g := in.Apps.Granola
	open := Key{Face: face.Key{Kind: face.Tile, Icon: "granola", Name: "Granola", State: "Open notes", Mark: face.MarkOut, Lane: face.Quiet}, Tap: &Action{Kind: "granolaFront", Label: "open Granola"}, Ident: "meeting:notes"}
	if !g.Installed {
		open.Face.Icon, open.Face.Name, open.Face.State = "notebook", "Notes", "Open app"
		open.Tap = &Action{Kind: "meetingApp", Text: "notes", Label: "open Notes"}
		return open, missingControl("waveform", "Granola", "Not detected")
	}
	if granolaAudio(in) {
		state := "Active"
		if !g.Since.IsZero() && !g.Since.After(in.Now) {
			state = elapsedCall(g.Since, in.Now)
		}
		k := flatKey("waveform", "Input active", state, face.OK, "granola:input")
		if !in.Cfg.ConsoleStill {
			k.Face.Anim = "input-pulse"
			k.Face.Fps = min(8, in.Cfg.Frames())
		}
		return open, k
	}
	if in.Apps.Call.Multiple() {
		return open, missingControl("waveform", "Transcribe", "Multiple calls")
	}
	if in.Apps.Call.NeedsReload() {
		return open, missingControl("waveform", "Transcribe", reloadHint(in.Apps.Call))
	}
	if !g.Known || !g.Fresh(in.Now) {
		return open, Key{Face: face.Key{Kind: face.Tile, Icon: "waveform", Name: "Audio status", State: "Tap to check", Lane: face.Warn}, Tap: &Action{Kind: "granolaRefresh", Label: "check Granola input"}, Ident: "granola:check"}
	}
	id := apps.GranolaTarget(in.Apps.Call)
	return open, Key{Face: face.Key{Kind: face.Tile, Icon: "waveform", Name: "Transcribe", State: "Hold 1s", Lane: face.Quiet, HoldWord: "NEW NOTE"},
		Tap:  &Action{Kind: "say", Lines: []string{"HOLD TO START", "A NEW NOTE", "WITH AUDIO"}},
		Hold: &Action{Kind: "granola", ID: id, Label: "request a new Granola transcription"}, HoldMs: int(DoHold.Milliseconds()), Ident: "granola:new:" + id}
}

// One layout for every call, with a dedicated row for follow-up work.
// Never replace a missing toggle with navigation to another application.
func consoleMeetingPage(in Input) [N]Key {
	if page, ok := meetingReviewPage(in); ok {
		return page
	}
	var k [N]Key
	c := in.Apps.Call
	k[0] = backKey()
	k[0].Face.Name = "Back"
	k[1] = meetingReturn(in)
	if separateMacMic(c) {
		k[2] = meetingMacMic(in)
	} else {
		k[2] = meetingCalendar(in)
	}
	k[3] = hubKey("consoleaudio", "input-settings", "Audio", outputLabel(in), face.Quiet)
	if !separateMacMic(c) && systemMicMuted(in) {
		k[3].Face.State, k[3].Face.Lane = "Mac muted", face.Warn
	}
	k[4] = hubKey("callsetup", "gear", "Setup", "Apps + access", face.Quiet)
	switch {
	case in.Apps.Pairing.Code != "":
		k[4].Face.State, k[4].Face.Lane = "Pair request", face.Turn
	case c.NeedsReload():
		k[4].Face.State, k[4].Face.Lane = reloadHint(c), face.Warn
	case !c.Multiple() && (c.Err != "" || in.Apps.ExtensionRefused):
		k[4].Face.State, k[4].Face.Lane = "Check setup", face.Warn
	}
	k[5], k[6] = meetingNotes(in)
	k[7], k[8], k[9] = meetingMarks(in)
	k[10] = unavailable(in, "phone-x", "Leave")
	if review, ok := meetingReviewKey(in); ok {
		if k[1].Ident == "meeting:rescan" {
			k[1] = review
		} else {
			k[10] = review
		}
	}
	k[11] = unavailable(in, "hand-palm", "Raise hand")
	k[12] = unavailable(in, "monitor-arrow-up", "Share")
	k[13], k[14] = consoleCameraKey(in), consoleMicKey(in)
	if !meetingLive(c) {
		return k
	}
	if c.Leave {
		leave := leaveKey(c)
		leave.Face.Name, leave.Face.State, leave.Face.HoldWord = "Leave", "Hold 1s", "LEAVE"
		k[10] = meetingControl(c, leave)
	}
	if hand := handKey(c); hand.Tap != nil {
		hand.Face.Name, hand.Face.State = "Raise hand", "Hand down"
		if c.Hand == "up" {
			hand.Face.Name, hand.Face.State = "Hand up", "Tap to lower"
		}
		k[11] = meetingControl(c, hand)
	}
	if c.Share == "on" || c.Share == "off" {
		share := shareKey(in)
		share.Face.Name, share.Face.State = "Share", "Pick screen"
		if c.Share == "on" {
			share.Face.Name, share.Face.State, share.Face.Lane = "Sharing", "Tap to stop", face.Turn
		}
		k[12] = meetingControl(c, share)
	}
	return k
}
func meetingProvider(in Input, app string) Key {
	c := in.Apps.Call
	name := providerName(app)
	k := Key{Face: face.Key{Kind: face.Tile, Icon: app, Name: name, State: "Open", Lane: face.Quiet, Mark: face.MarkOut},
		Ident: "meeting:launch:" + app}
	switch {
	case c.App == app && c.NeedsReload():
		return missingControl(app, name, reloadHint(c))
	case c.App == app:
		k.Tap, k.Ident, k.Face.State = &Action{Kind: "callfront", Label: "return to " + name}, "meeting:tab:"+app, "Open tab"
		if meetingLive(c) {
			k.Face.State, k.Face.Lane, k.Ident = elapsedCall(c.Since, in.Now), face.Work, "call:front"
		}
		return meetingControl(c, k)
	case app == "meet":
		if tab, ok := meetTabKey(in); ok {
			k.Tap, k.Ident, k.Face.State = tab.Tap, "meeting:tab:meet", "Open tab"
		} else {
			k.Tap = &Action{Kind: "url", URL: "https://meet.google.com/", Label: "open Meet"}
		}
	case app == "teams":
		k.Tap = &Action{Kind: "url", URL: "https://teams.microsoft.com/", Label: "open Teams on the web"}
		k.Face.State = "Web"
	case app == "zoom":
		k.Tap = &Action{Kind: "meetingApp", Text: "zoom", Label: "open Zoom"}
	}
	return k
}

func meetingSetting(id, icon, name, state string) Key {
	return Key{Face: face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Lane: face.Quiet, Mark: face.MarkOut},
		Tap: &Action{Kind: "settings", Text: id, Label: "open " + id + " settings"}, Ident: "meeting:settings:" + id}
}

func callSetup(in Input) (string, string, []Key) {
	items := []Key{meetingProvider(in, "meet"), meetingProvider(in, "teams"), meetingProvider(in, "zoom")}
	refresh := Key{Face: face.Key{Kind: face.Tile, Icon: "circle-notch", Name: "Rescan", State: "Check calls", Lane: face.Quiet}, Tap: &Action{Kind: "refresh", Text: "call", Label: "check for calls"}, Ident: "setup:refresh"}
	bridge := flatKey("browsers", "Web controls", "Offline", face.Quiet, "setup:bridge")
	if p, ok := pairKey(in); ok {
		bridge = p
	} else if in.Apps.Call.NeedsReload() {
		bridge.Face.State, bridge.Face.Lane = reloadHint(in.Apps.Call), face.Warn
	} else if in.Apps.ExtensionRefused {
		bridge.Face.State, bridge.Face.Lane = "Pair browser", face.Turn
	} else if in.Apps.Extension {
		bridge.Face.State, bridge.Face.Lane = "Connected", face.OK
	}
	notes, _ := meetingNotes(in)
	items = append(items, refresh, bridge, meetingCalendar(in), notes, macControl(in),
		meetingSetting("sound", "input-settings", "Sound", "Mac settings"),
		meetingSetting("camera", "video-camera", "Camera", "Mac access"),
		meetingSetting("screen", "monitor-arrow-up", "Screen", "Mac access"),
		meetingSetting("automation", "permission", "Automation", "Mac access"),
		meetingSetting("accessibility", "fingerprint", "Accessibility", "Mac access"))
	return "Call setup", "Apps + access", items
}
