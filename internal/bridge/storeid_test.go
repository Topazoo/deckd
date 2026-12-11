package bridge

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deckd takes a connection from either copy of the extension, the one loaded from its folder and the Chrome Web
// Store's, and from nothing else: another extension's id, an id without its scheme, or a web page's origin.
func TestEitherCopyOfTheExtensionConnects(t *testing.T) {
	if len(ExtensionIDs) != 2 || ExtensionIDs[0] != ExtensionID || ExtensionIDs[1] != StoreExtensionID {
		t.Fatalf("ids %q", ExtensionIDs)
	}
	b := New(ExtensionIDs, nil)
	// The first check, before the WebSocket library's own: an id is an extension's only with its scheme.
	if !b.fromExtension("chrome-extension://"+StoreExtensionID) || b.fromExtension(StoreExtensionID) || b.fromExtension("") {
		t.Fatal("fromExtension")
	}
	srv := httptest.NewServer(b)
	defer srv.Close()
	u := "ws" + strings.TrimPrefix(srv.URL, "http") + "/meet"
	for _, origin := range []string{"chrome-extension://" + ExtensionID, "chrome-extension://" + StoreExtensionID} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c, err := dial(ctx, u, origin)
		cancel()
		if err != nil {
			t.Fatalf("%s: refused: %v", origin, err)
		}
		_ = c.CloseNow()
	}
	for _, origin := range []string{"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", StoreExtensionID,
		"https://" + StoreExtensionID, "https://meet.google.com", ""} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if c, err := dial(ctx, u, origin); err == nil {
			_ = c.CloseNow()
			t.Errorf("%q: taken", origin)
		}
		cancel()
	}
}
