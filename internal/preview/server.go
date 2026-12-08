package preview

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server shows the deck in a browser page on 127.0.0.1: the keys as the device would show them, a click for a tap,
// press and hold for a hold. What guards it:
//   - it listens on 127.0.0.1 only, and refuses any request whose Host is not that address (DNS rebinding);
//   - every request carries a token made fresh for each run: in the page's address for the page and its image
//     stream, in a header for presses;
//   - a press must come from the page itself: Origin must be this server, and Sec-Fetch-Site same-origin when the
//     browser sends it. A cross-site request cannot set the header without a preflight this server never answers;
//   - the page may not be framed, sends no referrer and is never cached;
//   - deckd preview runs actions as dry runs unless it is started with -live.
type Server struct {
	Token string
	Press func(i int, down bool) // forwards a press to the deck runtime

	mu      sync.Mutex
	images  map[int]string // key index -> data URL
	clients map[chan string]bool
	addr    string
}

// New makes a server with a fresh token.
func New(press func(i int, down bool)) *Server {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return &Server{Token: hex.EncodeToString(b[:]), Press: press, images: map[int]string{}, clients: map[chan string]bool{}}
}

// SetImage takes a key's new image (the runtime's Send goes here).
func (s *Server) SetImage(i int, dataURL string) {
	msg, _ := json.Marshal(map[string]any{"i": i, "img": dataURL})
	s.mu.Lock()
	s.images[i] = dataURL
	for c := range s.clients {
		select {
		case c <- string(msg):
		default: // a slow page misses a frame; the next one carries the state
		}
	}
	s.mu.Unlock()
}

// Listen serves on 127.0.0.1:port (0 picks a free port) and returns the page's address.
func (s *Server) Listen(port int) (string, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", err
	}
	s.addr = ln.Addr().String()
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.page)
	mux.HandleFunc("/events", s.events)
	mux.HandleFunc("/key", s.key)
	srv := &http.Server{Handler: s.guard(mux), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10}
	go srv.Serve(ln)
	return "http://" + s.addr + "/?t=" + s.Token, nil
}

// maxWatchers is how many pages may follow the keys at once.
const maxWatchers = 8

// guard refuses requests addressed to another host name (DNS rebinding) and any request without the token.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		if r.Host != s.addr {
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		tok := r.URL.Query().Get("t")
		if r.URL.Path == "/key" {
			tok = r.Header.Get("X-Deck-Token")
			if r.Header.Get("Origin") != "http://"+s.addr || !sameOrigin(r) {
				http.Error(w, "not from the preview page", http.StatusForbidden)
				return
			}
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) != 1 {
			http.Error(w, "no token", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c := make(chan string, 64)
	s.mu.Lock()
	if len(s.clients) >= maxWatchers {
		s.mu.Unlock()
		http.Error(w, "too many pages open", http.StatusTooManyRequests)
		return
	}
	s.clients[c] = true
	for i, img := range s.images {
		msg, _ := json.Marshal(map[string]any{"i": i, "img": img})
		fmt.Fprintf(w, "data: %s\n\n", msg)
	}
	s.mu.Unlock()
	fl.Flush()
	defer func() {
		s.mu.Lock()
		delete(s.clients, c)
		s.mu.Unlock()
	}()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c:
			fmt.Fprintf(w, "data: %s\n\n", msg)
			fl.Flush()
		}
	}
}

func (s *Server) key(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	i, err := strconv.Atoi(r.URL.Query().Get("i"))
	ev := r.URL.Query().Get("ev")
	if err != nil || i < 0 || i >= 15 || (ev != "down" && ev != "up") {
		http.Error(w, "bad press", http.StatusBadRequest)
		return
	}
	s.Press(i, ev == "down")
	w.WriteHeader(http.StatusNoContent)
}

// sameOrigin is false when the browser says the request came from another site.
func sameOrigin(r *http.Request) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "" || site == "same-origin"
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	fmt.Fprint(w, strings.ReplaceAll(pageHTML, "{{TOKEN}}", s.Token))
}

const pageHTML = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>deckd preview</title>
<style>
  body { margin: 0; min-height: 100vh; display: grid; place-items: center; background: #111214; font: 14px -apple-system, sans-serif; color: #a9afb7; }
  .deck { display: grid; grid-template-columns: repeat(5, 144px); gap: 18px; padding: 28px; background: #1c1d20; border-radius: 28px; }
  img { width: 144px; height: 144px; border-radius: 14px; background: #000; user-select: none; -webkit-user-drag: none; cursor: pointer; }
  img.down { outline: 2px solid #f3ebdd; outline-offset: 2px; }
  p { text-align: center; margin-top: 14px; }
</style></head><body><div>
<div class="deck" id="deck"></div>
<p>Click to tap. Press and hold for a hold. The bottom-right key is HOME in every view.</p>
</div>
<script>
const token = "{{TOKEN}}", deck = document.getElementById("deck"), keys = []
for (let i = 0; i < 15; i++) {
  const img = document.createElement("img"); img.alt = "key " + (i + 1); keys.push(img); deck.appendChild(img)
  const press = down => { img.classList.toggle("down", down); fetch("/key?i=" + i + "&ev=" + (down ? "down" : "up"), { method: "POST", headers: { "X-Deck-Token": token } }) }
  img.addEventListener("pointerdown", e => { e.preventDefault(); img.setPointerCapture(e.pointerId); press(true) })
  img.addEventListener("pointerup", () => press(false))
  img.addEventListener("pointercancel", () => press(false))
}
const es = new EventSource("/events?t=" + token)
es.onmessage = e => { const m = JSON.parse(e.data); if (keys[m.i]) keys[m.i].src = m.img }
</script></body></html>`
