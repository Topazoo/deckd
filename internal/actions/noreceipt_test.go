package actions

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/topazoo/deckd/internal/layout"
)

var noReceiptRuns atomic.Int32

func init() {
	run := func(context.Context, *Env, layout.Action) Result { noReceiptRuns.Add(1); return Result{OK: true} }
	Register("testGoNoReceipt", Handler{Effect: Go, Run: run})
	Register("testDoNoReceipt", Handler{Effect: Do, Run: run})
}

// A Go press (bring a chat or tab forward, open a link, mute) runs when its receipt cannot be written, as on a full
// disk: every chat, tab and mute key said NO RECEIPT and did nothing (audit 2026-12-08, lifecycle 7). A Do hold still
// needs its receipt first, as SECURITY.md's check 4 says.
func TestAGoPressRunsWithoutItsReceipt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o500); err != nil { // a folder the receipts cannot be written in
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	env := &Env{Receipts: NewReceipts(filepath.Join(dir, "receipts.jsonl"))}
	before := noReceiptRuns.Load()
	if out := env.Perform(context.Background(), layout.Action{Kind: "testGoNoReceipt", Label: "raise a chat"}, false); !out.OK {
		t.Fatalf("a Go press said %q", out.Word)
	}
	if noReceiptRuns.Load() != before+1 {
		t.Fatal("a Go press did not run")
	}
	if out := env.Perform(context.Background(), layout.Action{Kind: "testDoNoReceipt", Label: "merge"}, true); out.OK || out.Word != "NO RECEIPT" {
		t.Fatalf("a Do hold without its receipt said %+v", out)
	}
	if noReceiptRuns.Load() != before+1 {
		t.Fatal("a Do hold ran without its receipt")
	}
	env.Receipts = nil
	if out := env.Perform(context.Background(), layout.Action{Kind: "testGoNoReceipt"}, false); !out.OK {
		t.Fatalf("with no receipts at all, a Go press said %q", out.Word)
	}
}
