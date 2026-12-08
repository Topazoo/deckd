package preview

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOnlyThePreviewPageCanPressKeys(t *testing.T) {
	var presses atomic.Int32
	s := New(func(i int, down bool) { presses.Add(1) })
	page, err := s.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(page)
	base := "http://" + u.Host
	press := func(mod func(r *http.Request)) int {
		r, _ := http.NewRequest("POST", base+"/key?i=3&ev=down", nil)
		r.Header.Set("X-Deck-Token", s.Token)
		r.Header.Set("Origin", base)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if mod != nil {
			mod(r)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := press(nil); code != http.StatusNoContent || presses.Load() != 1 {
		t.Fatalf("the page's own press: %d, presses %d", code, presses.Load())
	}
	refused := map[string]func(r *http.Request){
		"no token":       func(r *http.Request) { r.Header.Del("X-Deck-Token") },
		"wrong token":    func(r *http.Request) { r.Header.Set("X-Deck-Token", strings.Repeat("0", 32)) },
		"token in query": func(r *http.Request) { r.Header.Del("X-Deck-Token"); r.URL.RawQuery += "&t=" + s.Token },
		"other origin":   func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"no origin":      func(r *http.Request) { r.Header.Del("Origin") },
		"cross site":     func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"rebound host":   func(r *http.Request) { r.Host = "evil.example:" + u.Port() },
		"bad key":        func(r *http.Request) { r.URL.RawQuery = "i=99&ev=down" },
		"GET":            func(r *http.Request) { r.Method = "GET" },
	}
	for name, mod := range refused {
		if code := press(mod); code < 400 {
			t.Errorf("%s: answered %d", name, code)
		}
	}
	if presses.Load() != 1 {
		t.Fatalf("refused requests pressed keys: %d", presses.Load())
	}
	// The page itself needs the token too, and may not be framed.
	resp, err := http.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("page without token: %d", resp.StatusCode)
	}
	resp, _ = http.Get(page)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") || !strings.Contains(string(body), "X-Deck-Token") {
		t.Fatalf("page: %d %q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
	}
}
