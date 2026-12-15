package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/topazoo/deckd/deck/easel"
	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/device"
	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/layout"
)

// Run all language bindings against one real server, with synthetic call
// data, an isolated home and no native device, credentials or Perform hook.
func TestEaselLanguageParity(t *testing.T) {
	exe := os.Getenv("DECKD_TEST_BIN")
	if exe == "" {
		t.Skip("use scripts/test-easel.sh to exercise all client processes")
	}
	if !filepath.IsAbs(exe) {
		t.Fatal("expected absolute executable")
	}
	raw, err := os.ReadFile("../integrations/deck-easel/examples/orbit-transfer.json")
	if err != nil {
		t.Fatal(err)
	}
	var board sdk.Board
	if err := json.Unmarshal(raw, &board); err != nil {
		t.Fatal(err)
	}
	if err := sdk.Validate(board); err != nil {
		t.Fatal(err)
	}
	var call atomic.Bool
	r := device.New(device.Config{Cfg: &config.Config{Easel: true}, Snap: func() live.Snapshot { return live.Snapshot{} }, Apps: func() apps.State {
		if call.Load() {
			return apps.State{Call: apps.Call{App: "meet", Joined: true, Mic: "on", Cam: "off"}}
		}
		return apps.State{}
	}, Draw: func(f face.Key) ([]byte, error) { return json.Marshal(f) }, Send: func(any) error { return nil }})
	handle := func(event string) {
		var ev device.Event
		if err := json.Unmarshal([]byte(event), &ev); err != nil {
			t.Fatal(err)
		}
		r.Handle(ev)
	}
	handle(`{"event":"deviceDidConnect","device":"fixture","deviceInfo":{"name":"simulated","type":0,"size":{"columns":5,"rows":3}}}`)
	for i := range layout.N {
		handle(fmt.Sprintf(`{"event":"willAppear","device":"fixture","context":"k%d","payload":{"coordinates":{"column":%d,"row":%d}}}`, i, i%layout.Cols, i/layout.Cols))
	}
	r.Frame()
	path, _ := testEaselServer(t, r.Easel)
	home := filepath.Dir(path)
	if err := os.Mkdir(filepath.Join(home, ".deckd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(home, ".deckd", "easel.sock")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("DECKD_BIN", exe)
	t.Setenv("DECKD_CONFIG", filepath.Join(home, "settings.json"))
	c := sdk.Client{Name: "go-sdk"}
	ctx := t.Context()
	png, err := c.Render(ctx, board)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Fatal("render", err)
	}
	s, err := c.Draw(ctx, board)
	if err != nil || !s.Visible || s.Revision != 1 {
		t.Fatal(s, err)
	}
	r.Frame()
	handle(`{"event":"keyDown","context":"k7"}`)
	handle(`{"event":"keyUp","context":"k7"}`)
	r.Frame()
	if got, err := c.Follow(ctx, board.ID, s.Cursor, 1); err != nil || !got.Changed || strings.Join(got.Selection, "/") != "inspect" {
		t.Fatal("child navigation", got, err)
	}
	call.Store(true)
	r.Frame()
	if r.View().Name != "call" {
		t.Fatal("did not switch to call", r.View())
	}
	// These clients deliberately use the same board and node IDs. Their
	// separate namespaces must not overwrite the Go client's revision.
	py := `import sys,json
sys.path.insert(0,"../sdk/python")
import deckd as d
b=json.load(sys.stdin)
e=d.easel
a=e.draw(b)
assert a["disposition"]=="library_only" and a["revision"]==1
assert e.patch(b["id"],{"revision":1,"path":["down"],"value":"20 ms"})["revision"]==2
assert e.status(b["id"])["revision"]==2
assert not e.follow(b["id"],0,1)["visible"]
assert e.clear(b["id"])["ok"]
sys.stdout.buffer.write(e.render(b))`
	js := `import {easel as e} from "../sdk/typescript/deckd.mjs"
import {readFileSync} from "node:fs"
import assert from "node:assert/strict"
const b=JSON.parse(readFileSync(0,"utf8"))
const a=await e.draw(b)
assert.equal(a.disposition,"library_only")
assert.equal(a.revision,1)
assert.equal((await e.patch(b.id,{revision:1,path:["down"],value:"20 ms"})).revision,2)
assert.equal((await e.status(b.id)).revision,2)
assert.equal((await e.follow(b.id,0,1)).visible,false)
assert.ok((await e.clear(b.id)).ok)
process.stdout.write(await e.render(b))`
	for name, argv := range map[string][]string{"python3": {"-B", "-c", py}, "node": {"--input-type=module", "-e", js}} {
		cmd := exec.CommandContext(ctx, name, argv...)
		cmd.Env = append(os.Environ(), "DECKD_EXTENSION_NAME="+name)
		cmd.Stdin = bytes.NewReader(raw)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		got, err := cmd.Output()
		if err != nil || !bytes.Equal(got, png) {
			t.Fatalf("%s render mismatch (%d/%d), %v %s", name, len(got), len(png), err, stderr.String())
		}
	}
	value := "20 ms"
	got, err := c.Patch(ctx, board.ID, sdk.Patch{Revision: 1, Path: []string{"down"}, Value: &value})
	if err != nil || got.Revision != 2 || got.Disposition != "library_only" {
		t.Fatal(got, err)
	}
	if result, err := c.Status(ctx, board.ID); err != nil || result.Visible || result.Revision != 2 {
		t.Fatal(result, err)
	}
	if _, err := c.Clear(ctx, board.ID); err != nil {
		t.Fatal(err)
	}
}
