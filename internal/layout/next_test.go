package layout

import (
	"fmt"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
)

// NEXT keeps one ident on every part of a list: an ident with the part's number changed after each tap, and the guard
// after a key changes dropped a quick second tap with no word (audit 2026-12-08).
func TestNextKeepsOneIdentOnEveryPart(t *testing.T) {
	var ss []live.SessionSnap
	for i := 0; i < 30; i++ {
		ss = append(ss, chat(fmt.Sprintf("a%03d", i), fmt.Sprintf("chat %d", i), "work", "WORKING", time.Duration(i)*time.Minute))
	}
	x := inp(t, snapOf(ss...), NewMemory())
	x.View = View{Name: "chats"}
	idents := map[string]bool{}
	for p := 0; p < 3; p++ {
		x.View.Page = p
		k := Layout(x)
		if k[13].Tap == nil || k[13].Tap.Kind != "page" {
			t.Fatalf("part %d: key 13 is not NEXT: %+v", p, k[13].Face)
		}
		idents[k[13].Ident] = true
	}
	if len(idents) != 1 || !idents["page:chats:next"] {
		t.Fatalf("NEXT idents %v, want only page:chats:next", idents)
	}
}
