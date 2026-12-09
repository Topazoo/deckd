package render

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

var tilesSheet = flag.String("tiles-sheet", "", "write the mock's screens drawn by Go to this folder, one PNG per screen")

func pct(v int) *int { return &v }

// mockScreens is the pages-and-menus mock of 2026-12-08 as face keys: the same screens, so the two can be laid
// side by side.
func mockScreens() map[string][15]face.Key {
	chat := func(name, state, age string, l face.Lane) face.Key {
		return face.Key{Kind: face.Chat, Name: name, State: state, Age: age, Lane: l, Mark: face.MarkOut}
	}
	tile := func(icon, name, state string, l face.Lane, mark string) face.Key {
		return face.Key{Kind: face.Tile, Icon: icon, Name: name, State: state, Lane: l, Mark: mark}
	}
	lines := func(k face.Key, ls ...string) face.Key { k.Lines = ls; k.Name = ""; return k }
	count := func(n string, l face.Lane, ls ...string) face.Key {
		k := face.Key{Kind: face.Count, Name: n, Lines: ls, Lane: l, Mark: face.MarkPage}
		if n == "0" {
			k.Dim, k.Mark = true, ""
		}
		return k
	}
	flat := func(name, state string) face.Key { return face.Key{Kind: face.Flat, Name: name, State: state} }
	tick := func(ls ...string) face.Key {
		return face.Key{Kind: face.Flat, Icon: "check-circle", Lines: ls, Lane: face.OK}
	}
	newChat := func(name string) face.Key {
		return face.Key{Kind: face.Chat, Name: name, Badge: "plus-circle", Mark: face.MarkOut}
	}
	pr := func(repo, num, state string, l face.Lane) face.Key {
		return lines(tile("git-pull-request", "", state, l, face.MarkPage), repo, num)
	}
	doc := func(ls ...string) face.Key { return lines(tile("file-text", "", "", face.None, face.MarkOut), ls...) }
	back := tile("arrow-left", "BACK", "", face.None, "")
	x := face.Key{}
	places := []face.Key{
		tile("book-open-text", "API DOCS", "", face.None, face.MarkPage),
		tile("globe", "TEAM SITES", "", face.None, face.MarkPage),
		lines(tile("browsers", "", "", face.None, face.MarkPage), "CLAUDE", "ARTIFACTS"),
		tile("lock-key", "PROD ACCESS", "REQUEST FORM", face.None, face.MarkOut),
		tile("dots-three-outline", "MORE", "", face.None, face.MarkPage),
	}
	allChats := tile("chats-circle", "ALL CHATS", "6 OPEN", face.None, face.MarkPage)
	newKey := tile("plus-circle", "NEW CHAT", "", face.None, face.MarkPage)
	return map[string][15]face.Key{
		"home-now": {
			chat("warehouse-de", "YOUR TURN", "1H", face.Turn), chat("docs-refresh", "WORKING", "9M", face.Work),
			chat("ledger-review-decisions", "WORKING", "3M", face.Work), allChats, newKey,
			count("1", face.Turn, "PRS", "TO MERGE"), count("0", face.None, "PLANS", "TO APPLY"),
			count("0", face.None, "COMMANDS", "TO RUN"), tile("key", "AWS", "SIGNED IN", face.None, ""),
			{Kind: face.Meter, Pct: pct(27), Lines: []string{"CLAUDE USE", "RESETS MON"}, Mark: face.MarkOut},
			places[0], places[1], places[2], places[3], places[4],
		},
		"home-busy": {
			chat("warehouse-de", "YOUR TURN", "1H", face.Turn), chat("docs-refresh", "OFFERS MERGE", "14M", face.Decide),
			chat("invoices-and-receipts", "QUESTION", "3M", face.Decide), allChats, newKey,
			count("3", face.Turn, "PRS", "TO MERGE"), count("1", face.Turn, "PLANS", "TO APPLY"),
			count("2", face.Turn, "COMMANDS", "TO RUN"),
			lines(tile("key", "", "EXPIRED", face.Stall, face.MarkOut), "SIGN IN", "TO AWS"),
			tile("hourglass-medium", "CLAUDE LIMIT", "BACK AT 3PM", face.Notice, face.MarkOut),
			places[0], places[1], places[2], places[3], places[4],
		},
		"chats": {
			back, flat("ALL CHATS", "6 OPEN"), chat("warehouse-de", "YOUR TURN", "1H", face.Turn),
			chat("ledger-review-decisions", "WORKING", "3M", face.Work), chat("docs-refresh", "WORKING", "9M", face.Work),
			chat("repos-db", "WORKING", "22M", face.Work), chat("sprout-92", "SEEN", "6H", face.None),
			chat("invoices-and-receipts", "SEEN", "2D", face.None), x, x,
			x, x, x, x, lines(tile("clock-counter-clockwise", "", "", face.None, face.MarkPage), "CLOSED", "CHATS"),
		},
		"prs": {
			back, flat("MY PRS", "15 OPEN"), pr("SPROUT", "#52", "READY", face.Turn),
			pr("BANKING", "#563", "CHECKS FAIL", face.Stall), pr("API DOCS", "#652", "BEHIND MAIN", face.None),
			pr("API DOCS", "#758", "BEHIND MAIN", face.None), pr("WAREHOUSE", "#241", "NO CHECKS YET", face.None),
			pr("CARD SDK", "#397", "IN REVIEW", face.None), pr("JAVA SDK", "#170", "IN REVIEW", face.None),
			pr("PYTHON SDK", "#188", "IN REVIEW", face.None), pr("TS SDK", "#200", "IN REVIEW", face.None),
			pr("PHP SDK", "#11", "IN REVIEW", face.None), pr("PHP SDK", "#12", "IN REVIEW", face.None),
			pr("PHP SDK", "#13", "IN REVIEW", face.None), tile("caret-double-right", "NEXT", "3 MORE", face.None, face.MarkPage),
		},
		"merge": {
			back, flat("SPROUT #52", ""), {Kind: face.Tile, Quote: true, Name: "Live updates when a charge lands", Mark: face.MarkOut}, x, x,
			tick("CHECKS", "PASSED"), tick("REVIEW NOT", "REQUIRED"), tick("UP TO", "DATE"), x, x,
			x, x, lines(tile("git-merge", "", "1 SECOND", face.Turn, ""), "HOLD TO", "MERGE"), x, x,
		},
		"newchat": {
			back, flat("NEW CHAT", "PICK WHERE"), lines(tile("lifebuoy", "", "COPIED LINK", face.None, face.MarkOut), "SUPPORT", "TICKET"),
			newChat("all repos"), newChat("bank-sync"), newChat("order-service"), newChat("sprout"),
			newChat("warehouse"), newChat("wk-setup"), newChat("api-docs"), x, x, x, x, x,
		},
		"docs": {
			back, flat("API DOCS", "DOCS.EXAMPLE.COM"), doc("DOCS HOME"), doc("GETTING", "STARTED"), doc("API", "REFERENCE"),
			doc("AUTH"), doc("SANDBOX"), doc("ENROLLING", "CARDS"), doc("BANK", "LINKING"), doc("CORE", "RESOURCES"),
			doc("PRODUCT", "COVERAGE"), doc("ERROR", "STATES"), doc("USE CASES"), doc("CLIENT V2"), doc("BACKEND", "SDKS"),
		},
		"hold": {
			lines(tile("git-merge", "", "1 SECOND", face.Turn, ""), "HOLD TO", "MERGE"),
			{Kind: face.Tile, Icon: "git-merge", Lines: []string{"HOLD TO", "MERGE"}, State: "1 SECOND", Lane: face.Turn, HoldFill: 0.6},
			{Kind: face.Tile, Icon: "git-merge", Lines: []string{"HOLD TO", "MERGE"}, Name: "SPROUT #52", Lane: face.Turn, Flash: "MERGING", FlashBusy: true},
			{Kind: face.Tile, Name: "SPROUT #52", Flash: "MERGED", FlashOK: true},
			{Kind: face.Tile, Name: "BRANCH CHANGED", Flash: "NOT MERGED"},
			{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, Age: "9M"},
			{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, Age: "9M", HoldWord: "SET ASIDE", HoldFill: 0.4},
			{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, Age: "9M", Flash: "SET ASIDE", FlashOK: true},
			{Kind: face.Flat, Name: "CANCELLED", Lane: face.Quiet},
			{Kind: face.Tile, Icon: "git-merge", Lines: []string{"HOLD TO", "MERGE"}, State: "1 SECOND", Lane: face.Turn, HoldFill: 0.01},
			{Kind: face.Flat, Name: "ON HOME", State: "PAGE CLOSED", Lane: face.Quiet},
			{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, Flash: "IN FRONT", FlashOK: true},
			{Kind: face.Tile, Icon: "book-open-text", Name: "API DOCS", Mark: face.MarkOut, Lane: face.Quiet, Flash: "OPENED", FlashOK: true},
			{Kind: face.Tile, Icon: "terminal", Name: "MY SCRIPT", Lane: face.Quiet, Flash: "DONE", FlashOK: true},
			x,
		},
	}
}

// Every key of the mock draws without any text left out, and only from icons that exist.
func TestTilesDrawClean(t *testing.T) {
	needFonts(t)
	for name, keys := range mockScreens() {
		for i, k := range keys {
			_, of := Draw(k)
			for _, o := range of {
				t.Errorf("%s key %d (%s): %s %q", name, i, k.Name, o.Where, o.Text)
			}
		}
	}
	if *tilesSheet == "" {
		return
	}
	for name, keys := range mockScreens() {
		if err := writeDeck(filepath.Join(*tilesSheet, name+".png"), keys); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("screens written to %s", *tilesSheet)
}

// writeDeck lays 15 keys out as the mock does: 5 by 3, 28 px apart, on the deck's grey, corners rounded 18 px as the
// device's bezel shows them.
func writeDeck(path string, keys [15]face.Key) error {
	const gap, pad, radius = 28, 36, 18.0
	w, h := pad*2+5*keySize+4*gap, pad*2+3*keySize+2*gap
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.NRGBA{0x1f, 0x20, 0x23, 0xff}
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	for i, k := range keys {
		b, _ := Draw(k)
		key, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return err
		}
		ox, oy := pad+(i%5)*(keySize+gap), pad+(i/5)*(keySize+gap)
		for y := 0; y < keySize; y++ {
			for x := 0; x < keySize; x++ {
				cov := cornerCover(float64(x)+0.5, float64(y)+0.5, keySize, radius)
				if cov <= 0 {
					continue
				}
				r, g, bl, _ := key.At(x, y).RGBA()
				mix := func(c uint32, b uint8) uint8 { return uint8(float64(c>>8)*cov + float64(b)*(1-cov) + 0.5) }
				img.Set(ox+x, oy+y, color.NRGBA{mix(r, bg.R), mix(g, bg.G), mix(bl, bg.B), 0xff})
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// cornerCover is how much of a pixel at (x, y) lies inside a size x size square with corners of radius r.
func cornerCover(x, y, size, r float64) float64 {
	cx, cy := math.Min(math.Max(x, r), size-r), math.Min(math.Max(y, r), size-r)
	d := math.Hypot(x-cx, y-cy)
	return math.Max(0, math.Min(1, r-d+0.5))
}

// Every icon in the set reads as a path.
func TestIconsParse(t *testing.T) {
	names := Icons()
	if len(names) < 30 {
		t.Fatalf("only %d icons", len(names))
	}
	for _, n := range names {
		ops, err := iconOps(n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		if len(ops) < 3 || ops[0].op != 'M' {
			t.Errorf("%s: %d operations, first %q", n, len(ops), ops[0].op)
		}
		for _, o := range ops {
			for i := 0; i < npts(o.op); i++ {
				if x, y := o.p[i][0], o.p[i][1]; x < -1 || x > 257 || y < -1 || y > 257 {
					t.Errorf("%s: point (%v, %v) off the grid", n, x, y)
				}
			}
		}
	}
	for _, bad := range []string{"", "../x", "a/b", "no-such-icon"} {
		if _, err := iconOps(bad); err == nil {
			t.Errorf("icon %q: no error", bad)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestPathData(t *testing.T) {
	// numbers that run together, implicit lines after a move, relative commands
	ops, err := parsePathData("M1-2.5.5 10 10,10l5 0h-5v5zm1,1 2,2")
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		op   byte
		x, y float64
	}{{'M', 1, -2.5}, {'L', 0.5, 10}, {'L', 10, 10}, {'L', 15, 10}, {'L', 10, 10}, {'L', 10, 15}, {'Z', 0, 0}, {'M', 2, -1.5}, {'L', 4, 0.5}}
	if len(ops) != len(want) {
		t.Fatalf("got %d operations %+v", len(ops), ops)
	}
	for i, w := range want {
		if ops[i].op != w.op || (w.op != 'Z' && (!near(ops[i].p[0][0], w.x) || !near(ops[i].p[0][1], w.y))) {
			t.Errorf("op %d: got %c %v, want %c (%v, %v)", i, ops[i].op, ops[i].p[0], w.op, w.x, w.y)
		}
	}
	// a half circle as an arc ends where it says, in two quarter curves
	ops, err = parsePathData("M0,0 A10,10,0,0,1,20,0")
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 3 || ops[1].op != 'C' || ops[2].op != 'C' || !near(ops[2].p[2][0], 20) || !near(ops[2].p[2][1], 0) {
		t.Fatalf("arc: %+v", ops)
	}
	// the arc's middle passes through the top of the circle (sweep 1 goes through y = -10 in SVG's y-down)
	if mid := ops[1].p[2]; !near(math.Round(mid[0]*1e6)/1e6, 10) || !near(math.Round(mid[1]*1e6)/1e6, -10) {
		t.Errorf("arc middle %v", mid)
	}
	// flags written straight into the numbers after them
	if _, err := parsePathData("M0 0a5 5 0 1120 0"); err != nil {
		t.Errorf("packed flags: %v", err)
	}
	// S and T reflect the last control point
	ops, _ = parsePathData("M0 0C0 10 10 10 10 0S20 -10 20 0")
	if c := ops[2].p[0]; !near(c[0], 10) || !near(c[1], -10) {
		t.Errorf("S control point %v", c)
	}
	for _, bad := range []string{"10 10", "L5 5", "M0", "M0 0 A5 5 0 2 0 1 1", "M0 0 X1 1", "M0 0 L1e999 0"} {
		if _, err := parsePathData(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// A held chat draws its hold: what the hold does, KEEP HOLDING and the bar. It drew the plain chat, so a hold
// looked like a key that did nothing (audit 2026-12-08).
func TestAHeldChatDrawsItsHold(t *testing.T) {
	needFonts(t)
	plain := face.Key{Kind: face.Chat, Name: "billing-api", State: "YOUR TURN", Lane: face.Turn, HoldWord: "SET ASIDE"}
	held := plain
	held.HoldFill = 0.4
	a, _ := Draw(plain)
	b, of := Draw(held)
	if bytes.Equal(a, b) {
		t.Fatal("a held chat draws the same as an unheld one")
	}
	for _, o := range of {
		t.Errorf("held chat: %s %q", o.Where, o.Text)
	}
}
