//go:build darwin && cgo

package apps

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>

#define DECKD_AX_NODES 20000 // a call page shows a few hundred elements; a walk stops here
#define DECKD_AX_DEPTH 64

// deckd_ax_text copies a string attribute of el into buf, cap bytes; 0 when it has none or an empty one.
static int deckd_ax_text(AXUIElementRef el, CFStringRef name, char *buf, int cap) {
	CFTypeRef v = NULL;
	buf[0] = 0;
	if (AXUIElementCopyAttributeValue(el, name, &v) != kAXErrorSuccess || v == NULL) return 0;
	int ok = CFGetTypeID(v) == CFStringGetTypeID() && CFStringGetCString((CFStringRef)v, buf, cap, kCFStringEncodingUTF8);
	CFRelease(v);
	return ok && buf[0] != 0;
}

// deckd_ax_window is the window of the app pid whose title is title, retained, or NULL; *err is then -1 when no
// window has that title, -2 when this process may not use Accessibility, -3 for another Accessibility error.
static AXUIElementRef deckd_ax_window(int pid, const char *title, int *err) {
	AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
	if (app == NULL) { *err = -3; return NULL; }
	CFTypeRef wins = NULL;
	AXError e = AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &wins);
	CFRelease(app);
	if (e == kAXErrorAPIDisabled) { *err = -2; return NULL; }
	if (e != kAXErrorSuccess || wins == NULL || CFGetTypeID(wins) != CFArrayGetTypeID()) {
		if (wins != NULL) CFRelease(wins);
		*err = (e == kAXErrorSuccess || e == kAXErrorNoValue) ? -1 : -3;
		return NULL;
	}
	AXUIElementRef found = NULL;
	char buf[1024];
	for (CFIndex i = 0; i < CFArrayGetCount((CFArrayRef)wins) && found == NULL; i++) {
		AXUIElementRef w = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)wins, i);
		if (deckd_ax_text(w, kAXTitleAttribute, buf, sizeof buf) && strcmp(buf, title) == 0) {
			found = (AXUIElementRef)CFRetain(w);
		}
	}
	CFRelease(wins);
	if (found == NULL) *err = -1;
	return found;
}

typedef struct { AXUIElementRef el; int depth; int web; } deckd_ax_node;

// deckd_ax_page walks win in reading order and visits the buttons inside its web page, never the browser's own
// around it (Safari's Mute This Tab). Without press, each button's label (its description, else its title) goes to
// out, one a line, and it returns how many. With press, it presses the first button whose label is press and returns
// 0, or -1 when none has it, -3 when the press failed.
static int deckd_ax_page(AXUIElementRef win, char *out, int cap, const char *press) {
	deckd_ax_node *stack = malloc(sizeof(deckd_ax_node) * DECKD_AX_NODES);
	if (stack == NULL) return -3;
	int top = 0, seen = 0, n = 0, used = 0, result = press != NULL ? -1 : 0, done = 0;
	char role[64], label[512];
	if (out != NULL && cap > 0) out[0] = 0;
	stack[top++] = (deckd_ax_node){(AXUIElementRef)CFRetain(win), 0, 0};
	while (top > 0) {
		deckd_ax_node nd = stack[--top];
		if (!done && seen < DECKD_AX_NODES) {
			seen++;
			deckd_ax_text(nd.el, kAXRoleAttribute, role, sizeof role);
			int web = nd.web || strcmp(role, "AXWebArea") == 0;
			int button = strcmp(role, "AXButton") == 0 || strcmp(role, "AXCheckBox") == 0 ||
				strcmp(role, "AXPopUpButton") == 0 || strcmp(role, "AXMenuButton") == 0;
			if (nd.web && button &&
				(deckd_ax_text(nd.el, kAXDescriptionAttribute, label, sizeof label) ||
				 deckd_ax_text(nd.el, kAXTitleAttribute, label, sizeof label)) &&
				strchr(label, '\n') == NULL) {
				if (press != NULL) {
					if (strcmp(label, press) == 0) {
						result = AXUIElementPerformAction(nd.el, kAXPressAction) == kAXErrorSuccess ? 0 : -3;
						done = 1;
					}
				} else if (out != NULL) {
					int len = (int)strlen(label);
					if (used + len + 2 <= cap) {
						memcpy(out + used, label, len);
						used += len;
						out[used++] = '\n';
						out[used] = 0;
						n++;
					}
				}
			}
			if (!done && nd.depth < DECKD_AX_DEPTH) {
				CFTypeRef kids = NULL;
				if (AXUIElementCopyAttributeValue(nd.el, kAXChildrenAttribute, &kids) == kAXErrorSuccess && kids != NULL) {
					if (CFGetTypeID(kids) == CFArrayGetTypeID()) {
						// last to first onto the stack, so the first child comes off first: reading order
						for (CFIndex i = CFArrayGetCount((CFArrayRef)kids) - 1; i >= 0 && top < DECKD_AX_NODES; i--) {
							AXUIElementRef c = (AXUIElementRef)CFArrayGetValueAtIndex((CFArrayRef)kids, i);
							stack[top++] = (deckd_ax_node){(AXUIElementRef)CFRetain(c), nd.depth + 1, web};
						}
					}
					CFRelease(kids);
				}
			}
		}
		CFRelease(nd.el);
	}
	free(stack);
	return press != NULL ? result : n;
}

// deckd_ax_labels writes the labels of the buttons in the web page of pid's window titled title into out and
// returns how many, or -1, -2 or -3 as deckd_ax_window says.
static int deckd_ax_labels(int pid, const char *title, char *out, int cap) {
	int err = 0;
	AXUIElementRef w = deckd_ax_window(pid, title, &err);
	if (w == NULL) return err;
	int n = deckd_ax_page(w, out, cap, NULL);
	CFRelease(w);
	return n;
}

// deckd_ax_press presses the button labelled label in the web page of pid's window titled title: 0, or -1, -2 or -3.
static int deckd_ax_press(int pid, const char *title, const char *label) {
	int err = 0;
	AXUIElementRef w = deckd_ax_window(pid, title, &err);
	if (w == NULL) return err;
	int r = deckd_ax_page(w, NULL, 0, label);
	CFRelease(w);
	return r;
}
*/
import "C"

import (
	"errors"
	"math"
	"strings"
	"sync"
	"unsafe"
)

// axMu keeps one Accessibility walk at a time: a walk takes a few hundred milliseconds, and two at once would race.
var axMu sync.Mutex

const axLabelsCap = 1 << 16

func axError(code C.int) error {
	switch code {
	case -1:
		return errNoAXWindow
	case -2:
		return ErrAccessibility
	}
	return errors.New("accessibility error")
}

// cPid is pid as C's int; ok is false for a number no process has.
func cPid(pid int) (C.int, bool) {
	if pid <= 0 || pid > math.MaxInt32 {
		return 0, false
	}
	return C.int(int32(pid)), true
}

// axLabels lists the labels of the buttons in the web page of the window titled title, in the app with pid.
func axLabels(pid int, title string) ([]string, error) {
	cp, ok := cPid(pid)
	if !ok {
		return nil, errNoAXWindow
	}
	axMu.Lock()
	defer axMu.Unlock()
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	buf := (*C.char)(C.malloc(axLabelsCap))
	defer C.free(unsafe.Pointer(buf))
	n := C.deckd_ax_labels(cp, ct, buf, axLabelsCap)
	if n < 0 {
		return nil, axError(n)
	}
	return strings.FieldsFunc(C.GoString(buf), func(r rune) bool { return r == '\n' }), nil
}

// axPress presses the button labelled label in the web page of the window titled title, in the app with pid.
func axPress(pid int, title, label string) error {
	cp, ok := cPid(pid)
	if !ok {
		return errNoAXWindow
	}
	axMu.Lock()
	defer axMu.Unlock()
	ct, cl := C.CString(title), C.CString(label)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(cl))
	if r := C.deckd_ax_press(cp, ct, cl); r != 0 {
		return axError(r)
	}
	return nil
}
