package apps

import (
	"strings"
	"testing"
)

func TestInputGainKeyIsStableAndSafeForAFileName(t *testing.T) {
	uid := strings.Repeat("af", 32)
	if a, b := InputGainKey("5-"+uid), InputGainKey("472-"+uid); a != b || a != uid {
		t.Fatalf("different record after reconnect: %q %q", a, b)
	}
	if InputGainKey("5-"+strings.Repeat("ab", 32)) == uid {
		t.Fatal("input object ID was recycled")
	}
	for _, token := range []string{"input/name", "../.folder", "1-" + strings.Repeat("/", 64), "speaker"} {
		if key := InputGainKey(token); len(key) != 64 || strings.ContainsAny(key, "./\\") {
			t.Fatalf("unsafe key: %q", key)
		}
	}
}

func TestCoreAudioRequestShape(t *testing.T) {
	for _, tc := range []struct {
		target, op string
		level      int
		valid      bool
	}{
		{"", "", 0, true}, {"a", "", 10, false},
		{"a", "mute", -1, true}, {"a", "mute", 82, true}, {"a", "unmute", 82, true},
		{"a", "unmute", 0, false}, {"a", "mute", 0, false}, {"a", "mute", -3, false},
		{"a", "on", 100, true}, {"a", "on", 0, false}, {"a", "off", 0, true}, {"a", "off", 10, false},
		{"a", "restore", 0, false}, {"a", "restore", 101, false}, {"a", "restore", 73, true},
		{"", "unmute", 22, false}, {"a\x00b", "on", 14, false}, {"a", "toggle", 100, false},
	} {
		if got := validAudioRequest(tc.target, tc.op, tc.level); got != tc.valid {
			t.Errorf("%+v got %v", tc, got)
		}
	}
}
