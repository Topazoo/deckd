//go:build darwin && cgo

package apps

/*
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#define SLACK_ROWS 128
typedef struct { char id[256], label[512]; } slack_row;
typedef struct {
	const char *workspace;
	uint64_t deadline;
	int nodes, count;
	slack_row rows[SLACK_ROWS];
} slack_walk;

static int slack_text(AXUIElementRef el, CFStringRef key, char *out, int cap) {
	CFTypeRef val = NULL;
	out[0] = 0;
	if (AXUIElementCopyAttributeValue(el, key, &val) != kAXErrorSuccess || !val) return 0;
	CFTypeRef text = CFGetTypeID(val) == CFURLGetTypeID() ? CFURLGetString((CFURLRef)val) : val;
	int ok = text && CFGetTypeID(text) == CFStringGetTypeID()
		&& CFStringGetCString((CFStringRef)text, out, cap, kCFStringEncodingUTF8) && out[0];
	if (!ok) out[0] = 0;
	CFRelease(val);
	return ok;
}

// A hard limit on IPC and tree size. Read labels only from outline rows under
// the matching workspace's web area. Never read the message list or editor.
static int slack_done(slack_walk *s) {
	return s->nodes >= 800 || s->count >= SLACK_ROWS ||
		clock_gettime_nsec_np(CLOCK_MONOTONIC) >= s->deadline;
}

static void slack_scan(slack_walk *s, AXUIElementRef el, int depth, int web, int outline) {
	if (depth > 40 || slack_done(s)) return;
	s->nodes++;
	// Messaging timeouts are per element and aren't inherited by children.
	AXUIElementSetMessagingTimeout(el, 0.04f);
	char role[64];
	if (!slack_text(el, kAXRoleAttribute, role, sizeof role)) return;
	if (!strcmp(role, "AXWebArea")) {
		char url[2048];
		if (!slack_text(el, kAXURLAttribute, url, sizeof url) ||
		    strncmp(url, s->workspace, strlen(s->workspace))) return;
		web = 1;
	}
	if (web && !strcmp(role, "AXOutline")) outline = 1;
	if (outline && !strcmp(role, "AXRow")) {
		slack_row *r = &s->rows[s->count];
		if (!slack_text(el, kAXDescriptionAttribute, r->label, sizeof r->label) &&
		    !slack_text(el, kAXTitleAttribute, r->label, sizeof r->label)) return;
		if (!slack_text(el, CFSTR("AXDOMIdentifier"), r->id, sizeof r->id))
			slack_text(el, kAXIdentifierAttribute, r->id, sizeof r->id);
		s->count++;
		return;
	}
	if (!strcmp(role, "AXTable") || !strcmp(role, "AXList") || !strcmp(role, "AXTextArea") ||
	    !strcmp(role, "AXStaticText") || !strcmp(role, "AXTextField") || !strcmp(role, "AXButton")) return;
	CFTypeRef children = NULL;
	if (AXUIElementCopyAttributeValue(el, kAXChildrenAttribute, &children) != kAXErrorSuccess || !children) return;
	if (CFGetTypeID(children) == CFArrayGetTypeID()) {
		CFArrayRef kids = (CFArrayRef)children;
		for (CFIndex i = 0; i < CFArrayGetCount(kids) && !slack_done(s); ++i)
			slack_scan(s, (AXUIElementRef)CFArrayGetValueAtIndex(kids, i), depth+1, web, outline);
	}
	CFRelease(children);
}

static slack_walk *slack_read(int pid, const char *workspace) {
	if (!AXIsProcessTrusted()) return NULL;
	AXUIElementRef app = AXUIElementCreateApplication(pid);
	if (!app) return NULL;
	AXUIElementSetMessagingTimeout(app, 0.08f);
	CFTypeRef window = NULL;
	AXUIElementCopyAttributeValue(app, kAXMainWindowAttribute, &window);
	CFRelease(app);
	if (!window) return NULL;
	slack_walk *s = calloc(1, sizeof(slack_walk));
	if (s && CFGetTypeID(window) == AXUIElementGetTypeID()) {
		s->workspace = workspace;
		s->deadline = clock_gettime_nsec_np(CLOCK_MONOTONIC) + 350000000;
		slack_scan(s, (AXUIElementRef)window, 0, 0, 0);
	}
	CFRelease(window);
	return s;
}
*/
import "C"

import "unsafe"

func slackSidebar(pid int, team string) []sidebarRow {
	cp, ok := cPid(pid)
	if !ok || !axMu.TryLock() {
		return nil // a Safari call is using Accessibility
	}
	defer axMu.Unlock()
	workspace := C.CString("https://app.slack.com/client/" + team + "/")
	defer C.free(unsafe.Pointer(workspace))
	s := C.slack_read(cp, workspace)
	if s == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(s))
	rows := make([]sidebarRow, int(s.count))
	for i := range rows {
		row := &s.rows[i]
		rows[i] = sidebarRow{C.GoString(&row.id[0]), C.GoString(&row.label[0])}
	}
	return rows
}
