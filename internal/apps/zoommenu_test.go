package apps

import "testing"

// The deck clicks a Zoom menu item only by its whole name, and LEAVE never clicks an item that ends the meeting for
// everyone. It took the first item starting with "leave meeting" or "end meeting", so a host's menu listing "End
// meeting for all" first would have ended the call for all (audit 2026-12-08).
func TestZoomLeaveNeverEndsTheMeetingForAll(t *testing.T) {
	for _, c := range []struct {
		menu []string
		ctl  Control
		want string
	}{
		{[]string{"Mute Audio", "End Meeting for All", "Leave Meeting"}, Leave, "Leave Meeting"},
		{[]string{"End Meeting for All"}, Leave, ""},
		{[]string{"End meeting for all", "End Meeting"}, Leave, "End Meeting"},
		{[]string{"End Meeting", "Leave Meeting"}, Leave, "Leave Meeting"},
		{[]string{"Leave Meeting..."}, Leave, "Leave Meeting..."},
		{[]string{"Mute All", "Mute Audio"}, Mic, "Mute Audio"},
		{[]string{"Mute Audio for everyone"}, Mic, ""},
		{[]string{"Unmute Audio"}, Mic, "Unmute Audio"},
		{[]string{"Stop Video", "Raise Hand"}, Cam, "Stop Video"},
		{[]string{"Lower Hand"}, Hand, "Lower Hand"},
	} {
		if got := zoomItem(c.menu, c.ctl); got != c.want {
			t.Errorf("%s in %q: %q, want %q", c.ctl, c.menu, got, c.want)
		}
	}
}
