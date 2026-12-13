package device

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Event is one message from the Stream Deck app (SDK version 2 and 3 shapes).
type Event struct {
	Event   string `json:"event"`
	Action  string `json:"action"`
	Context string `json:"context"`
	Device  string `json:"device"`
	Payload struct {
		Coordinates *struct {
			Column int `json:"column"`
			Row    int `json:"row"`
		} `json:"coordinates"`
		Controller string `json:"controller"`
	} `json:"payload"`
	DeviceInfo *struct {
		Name string `json:"name"`
		Type int    `json:"type"`
		Size struct {
			Columns int `json:"columns"`
			Rows    int `json:"rows"`
		} `json:"size"`
	} `json:"deviceInfo"`
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

// Conn is the plugin's WebSocket to the Stream Deck app on 127.0.0.1. One goroutine writes, so messages keep their
// order; Send never blocks the caller.
type Conn struct {
	c       *websocket.Conn
	out     chan []byte
	done    chan struct{}
	mu      sync.Mutex
	stalled error // the write the app did not take in time, which closed the socket (Stalled)
}

var ErrFull = errors.New("send queue full")

// writeTimeout is how long one write may wait for the app to take it before the socket is closed.
var writeTimeout = 5 * time.Second

// WriteTimeout is how long one write may wait for the app to take it, for the log.
func WriteTimeout() time.Duration { return writeTimeout }

// Dial connects and registers the plugin.
func Dial(ctx context.Context, port int, registerEvent, uuid string) (*Conn, error) {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(dctx, fmt.Sprintf("ws://127.0.0.1:%d", port), nil)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(4 << 20)
	reg, _ := json.Marshal(map[string]string{"event": registerEvent, "uuid": uuid})
	wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
	defer wcancel()
	if err := c.Write(wctx, websocket.MessageText, reg); err != nil {
		_ = c.CloseNow()
		return nil, err
	}
	k := &Conn{c: c, out: make(chan []byte, 256), done: make(chan struct{})}
	go k.writer(ctx)
	return k, nil
}

func (k *Conn) writer(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-k.done:
			return
		case b := <-k.out:
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err := k.c.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil { // not a socket the app closed
					k.mu.Lock()
					k.stalled = err
					k.mu.Unlock()
				}
				_ = k.c.CloseNow()
				return
			}
		}
	}
}

// Stalled is the write the app did not take within writeTimeout, which closed the socket, if one did. A socket the
// app closed itself, as it does when it quits or stops the plugin, is not a stall.
func (k *Conn) Stalled() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.stalled
}

// Backlog is how many messages still wait to be written to the app: a moving key's frame is dropped rather than
// queued behind many (Runtime.AnimFrame).
func (k *Conn) Backlog() int { return len(k.out) }

// Send queues one message.
func (k *Conn) Send(msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	select {
	case k.out <- b:
		return nil
	default:
		return ErrFull
	}
}

// Read hands every event to f until the socket closes or ctx ends.
func (k *Conn) Read(ctx context.Context, f func(Event)) error {
	defer close(k.done)
	for {
		_, data, err := k.c.Read(ctx)
		if err != nil {
			return err
		}
		var ev Event
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		f(ev)
	}
}

// Close closes the socket.
func (k *Conn) Close() { _ = k.c.Close(websocket.StatusNormalClosure, "") }
