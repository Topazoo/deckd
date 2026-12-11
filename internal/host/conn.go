package host

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"
)

// conn is deckd's end of one running extension: requests and notifications go out on its standard input, one JSON
// message per line, and answers come back from what it prints.
type conn struct {
	out   chan []byte   // lines to write, in order
	quit  chan struct{} // closed to write what is queued and then close its input
	done  chan struct{} // closed when the connection ends
	ready chan struct{} // closed once deckd has its manifest (or gave up on it): notifications wait for it
	once  sync.Once
	mu    sync.Mutex
	next  int64
	waits map[int64]chan reply
}

type reply struct {
	result json.RawMessage
	err    error
}

// errClosed is a request to an extension that stopped.
var errClosed = errors.New("the extension stopped")

func newConn() *conn {
	return &conn{out: make(chan []byte, 64), quit: make(chan struct{}), done: make(chan struct{}),
		ready: make(chan struct{}), waits: map[int64]chan reply{}}
}

// writeTo writes the queued lines to w until the connection ends or its input is closed, then closes w.
func (c *conn) writeTo(w io.WriteCloser) {
	defer w.Close()
	for {
		select {
		case line := <-c.out:
			if _, err := w.Write(line); err != nil {
				return
			}
		case <-c.quit:
			for {
				select {
				case line := <-c.out:
					if _, err := w.Write(line); err != nil {
						return
					}
				default:
					return
				}
			}
		case <-c.done:
			return
		}
	}
}

// closeInput writes what is queued and closes the extension's standard input: what it waits for after shutdown.
func (c *conn) closeInput() {
	select {
	case <-c.quit:
	default:
		close(c.quit)
	}
}

// end ends the connection: every request still waiting fails.
func (c *conn) end() { c.once.Do(func() { close(c.done) }) }

// notify sends a notification without waiting: when the extension is not reading, it is dropped.
func (c *conn) notify(method string, params any) bool {
	line, err := encode(message{JSONRPC: "2.0", Method: method, Params: raw(params)})
	if err != nil {
		return false
	}
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.out <- line:
		return true
	default:
		return false
	}
}

// call sends a request and waits for its answer, until ctx ends or the extension stops.
func (c *conn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch := make(chan reply, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	c.waits[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waits, id)
		c.mu.Unlock()
	}()
	line, err := encode(message{JSONRPC: "2.0", ID: json.RawMessage(strconv.FormatInt(id, 10)), Method: method, Params: raw(params)})
	if err != nil {
		return nil, err
	}
	select {
	case c.out <- line:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errClosed
	}
	select {
	case r := <-ch:
		return r.result, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errClosed
	}
}

// answer hands an answer to the request waiting for it; false when none is.
func (c *conn) answer(id json.RawMessage, result json.RawMessage, e *rpcError) bool {
	n, err := strconv.ParseInt(string(id), 10, 64)
	if err != nil {
		return false
	}
	c.mu.Lock()
	ch := c.waits[n]
	delete(c.waits, n)
	c.mu.Unlock()
	if ch == nil {
		return false
	}
	r := reply{result: result}
	if e != nil {
		r.err = e
	}
	ch <- r // buffered for one, and removed from waits: a second answer finds nothing
	return true
}

// refuse answers a request from the extension with an error: deckd takes notifications only.
func (c *conn) refuse(id json.RawMessage, code int, why string) {
	line, err := encode(message{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: why}})
	if err == nil {
		select {
		case c.out <- line:
		default:
		}
	}
}

func encode(m message) ([]byte, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func raw(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// readLine reads one line of at most limit bytes. A longer one is read to its end and reported as too long, so the
// next line is read whole.
func readLine(r *bufio.Reader, limit int) (line []byte, tooLong bool, err error) {
	for {
		chunk, more, err := r.ReadLine()
		if err != nil {
			return nil, false, err
		}
		if !tooLong {
			if len(line)+len(chunk) > limit {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if !more {
			return line, tooLong, nil
		}
	}
}
