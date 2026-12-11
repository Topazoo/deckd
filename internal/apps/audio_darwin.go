//go:build darwin && cgo

package apps

/*
#cgo LDFLAGS: -framework CoreAudio -framework CoreFoundation
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <string.h>

// The properties by their four-character codes, so this builds with SDKs older than macOS 14.2's, where they are
// kAudioHardwarePropertyProcessObjectList, kAudioProcessPropertyIsRunningInput and kAudioProcessPropertyBundleID.
#define DECKD_PROCESSES 0x70727323 // 'prs#'
#define DECKD_INPUT     0x70697269 // 'piri'
#define DECKD_BUNDLE    0x70626964 // 'pbid'
#define DECKD_MAX       512

static char deckd_inputs[16384];

// deckd_audio_inputs lists the bundle ids of the processes taking audio input now, one a line, in a buffer it owns
// (the caller copies it before the next call). *status is 0, or -1 when this macOS keeps no list of the processes
// using audio (before 14.2).
static const char *deckd_audio_inputs(int *status) {
	deckd_inputs[0] = 0;
	*status = -1;
	AudioObjectPropertyAddress list = {DECKD_PROCESSES, kAudioObjectPropertyScopeGlobal, 0};
	UInt32 size = 0;
	if (AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &list, 0, NULL, &size) != noErr) {
		return deckd_inputs;
	}
	AudioObjectID ids[DECKD_MAX];
	if (size > sizeof(ids)) {
		size = sizeof(ids);
	}
	if (size > 0 && AudioObjectGetPropertyData(kAudioObjectSystemObject, &list, 0, NULL, &size, ids) != noErr) {
		return deckd_inputs;
	}
	size_t used = 0;
	for (UInt32 i = 0; i < size / sizeof(AudioObjectID); i++) {
		UInt32 running = 0, rs = sizeof(running);
		AudioObjectPropertyAddress in = {DECKD_INPUT, kAudioObjectPropertyScopeGlobal, 0};
		if (AudioObjectGetPropertyData(ids[i], &in, 0, NULL, &rs, &running) != noErr || running == 0) {
			continue;
		}
		CFStringRef bundle = NULL;
		UInt32 bs = sizeof(bundle);
		AudioObjectPropertyAddress b = {DECKD_BUNDLE, kAudioObjectPropertyScopeGlobal, 0};
		if (AudioObjectGetPropertyData(ids[i], &b, 0, NULL, &bs, &bundle) != noErr || bundle == NULL) {
			continue;
		}
		char one[256];
		Boolean ok = CFStringGetCString(bundle, one, sizeof(one), kCFStringEncodingUTF8);
		CFRelease(bundle);
		size_t n = ok ? strlen(one) : 0;
		if (n == 0 || used + n + 2 > sizeof(deckd_inputs)) {
			continue;
		}
		memcpy(deckd_inputs + used, one, n);
		used += n;
		deckd_inputs[used++] = '\n';
		deckd_inputs[used] = 0;
	}
	*status = 0;
	return deckd_inputs;
}
*/
import "C"

import (
	"strings"
	"sync"
)

var audioMu sync.Mutex // guards the C buffer between a call and Go's copy of it

// audioInputs is the bundle ids of the apps taking audio input now (a microphone, mostly), from CoreAudio's list of
// the processes using audio, which needs no permission. ok is false before macOS 14.2, which keeps no such list.
func audioInputs() (bundles []string, ok bool) {
	audioMu.Lock()
	defer audioMu.Unlock()
	var status C.int
	s := C.GoString(C.deckd_audio_inputs(&status))
	if status != 0 {
		return nil, false
	}
	return strings.Fields(s), true
}
