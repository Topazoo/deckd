package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

// The private socket has a single owner, the actual Stream Deck plugin.
// Preview windows never advertise themselves as attached hardware.
func easelSocket() string { return filepath.Join(stateDir(), "easel.sock") }

func listenEasel(path string) (*net.UnixListener, error) {
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return nil, errors.New("expected a private deckd state directory")
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, errors.New("refusing to overwrite a non-socket")
		}
		if conn, err := net.DialTimeout("unix", path, 300*time.Millisecond); err == nil {
			_ = conn.Close()
			return nil, errors.New("another plugin owns the easel")
		} else if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}
func serveEasel(ctx context.Context, path string, handle func(easel.Request) easel.Response) error {
	listener, err := listenEasel(path)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	defer listener.Close()
	slots := make(chan struct{}, 8)
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		go func() {
			defer func() { _ = conn.Close(); <-slots }()
			if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
				return
			}
			raw, err := bufio.NewReader(io.LimitReader(conn, easel.MaxMessage+1)).ReadBytes('\n')
			var q easel.Request
			if err != nil || easel.Decode(raw, &q) != nil {
				_ = json.NewEncoder(conn).Encode(easel.Response{Error: "invalid easel message"})
				return
			}
			_ = json.NewEncoder(conn).Encode(handle(q))
		}()
	}
}
func sendOne(path string, q easel.Request) easel.Response {
	return sendUntil(path, q, time.Now().Add(2*time.Second))
}
func sendUntil(path string, q easel.Request, until time.Time) easel.Response {
	raw, err := json.Marshal(q)
	if err != nil || len(raw)+1 > easel.MaxMessage {
		return easel.Response{Error: "use a smaller board or patch one branch"}
	}
	connection := net.Dialer{Timeout: 500 * time.Millisecond, Deadline: until}
	conn, err := connection.Dial("unix", path)
	if err != nil {
		r := easel.Response{OK: q.Op == "status", Reason: "deckd plugin unavailable", Disposition: "unavailable"}
		if !r.OK {
			r.Error = r.Reason
		}
		return r
	}
	defer conn.Close()
	if err := conn.SetDeadline(until); err != nil {
		return easel.Response{Error: "deadline unavailable"}
	}
	var result easel.Response
	if _, err = conn.Write(append(raw, '\n')); err != nil || json.NewDecoder(io.LimitReader(conn, easel.MaxMessage)).Decode(&result) != nil {
		return easel.Response{Error: "no reply from deckd"}
	}
	return result
}
func easelClient(path string, q easel.Request) easel.Response {
	if q.Op != "follow" {
		return sendOne(path, q)
	}
	if q.Seconds == 0 {
		q.Seconds = 8
	}
	if !easel.ValidID(q.ID) || q.Seconds < 1 || q.Seconds > 15 || q.After < 0 {
		return easel.Response{Error: "invalid selection request"}
	}
	q.Op = "status"
	until := time.Now().Add(time.Duration(q.Seconds) * time.Second)
	for {
		r := sendUntil(path, q, until)
		r.Changed = r.OK && r.Ready && r.Visible && r.Cursor != q.After
		if !r.Ready || !r.OK || r.Changed || !r.Visible || time.Now().After(until) {
			return r
		}
		remaining := time.Until(until)
		time.Sleep(min(150*time.Millisecond, remaining))
		if !time.Now().Before(until) {
			return r
		}
	}
}

func easelCmd(args []string) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, "deckd easel rpc < request.json | status [id] | draw < board.json | render < board.json > image.png | patch ID < patch.json | clear ID | example [name] | mcp [ChatGPT|Claude|Codex|Local]")
		return 2
	}
	if len(args) < 1 {
		return usage()
	}
	path := easelSocket()
	if args[0] == "rpc" && len(args) == 1 {
		return scriptRPC(path, os.Stdin, os.Stdout)
	}
	if args[0] == "hint" && len(args) == 2 {
		easelHint(path, args[1], os.Stdin, os.Stdout)
		return 0
	}
	if args[0] == "mcp" {
		source := "Local"
		if len(args) > 2 {
			return usage()
		}
		if len(args) == 2 {
			source = args[1]
		}
		if !easel.SourceOK(source) {
			return usage()
		}
		if err := easel.ServeWithPreview(os.Stdin, os.Stdout, source, func(q easel.Request) easel.Response { return easelClient(path, q) }, easelPreview); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if args[0] == "render" && len(args) == 1 {
		var b easel.Board
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, easel.MaxMessage+1))
		if err != nil || easel.Decode(raw, &b) != nil || b.Source != "" {
			fmt.Fprintln(os.Stderr, "expected one board without source")
			return 2
		}
		data, note, err := easelPreview(b)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		fmt.Fprintln(os.Stderr, note)
		if _, err := os.Stdout.Write(data); err != nil {
			return 1
		}
		return 0
	}
	if args[0] == "example" {
		for _, b := range easel.Examples() {
			if len(args) == 1 {
				fmt.Println(b.ID)
				continue
			}
			if len(args) == 2 && b.ID == args[1] {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				if err := enc.Encode(b); err != nil {
					return 1
				}
				return 0
			}
		}
		if len(args) == 1 {
			return 0
		}
		return usage()
	}
	q := easel.Request{Op: args[0], Source: scriptSource(os.Getenv("DECKD_EXTENSION_NAME"))}
	switch q.Op {
	case "status", "clear", "patch":
		if len(args) == 2 {
			q.ID = args[1]
		} else if len(args) > 2 || q.Op != "status" {
			return usage()
		}
	case "draw":
		if len(args) != 1 {
			return usage()
		}
	default:
		return usage()
	}
	if q.Op == "draw" || q.Op == "patch" {
		buf, err := io.ReadAll(io.LimitReader(os.Stdin, easel.MaxMessage+1))
		if err != nil {
			return 1
		}
		var target any
		if q.Op == "draw" {
			q.Board = &easel.Board{}
			target = q.Board
		} else {
			q.Patch = &easel.Patch{}
			target = q.Patch
		}
		if err := easel.Decode(buf, target); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		if q.Board != nil && q.Board.Source != "" {
			return usage()
		}
	}
	r := easelClient(path, q)
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		return 1
	}
	if !r.OK {
		return 1
	}
	return 0
}
