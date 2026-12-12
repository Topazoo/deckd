package actions

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The receipts file starts again past its size, keeping its newest old files beside it; no receipt is lost from the
// files kept, and the newest is in the file itself.
func TestReceiptsStartAgainPastTheirSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipts.jsonl")
	r := NewReceipts(path)
	r.max, r.keep = 400, 3
	for i := 0; i < 60; i++ {
		if err := r.Write(Receipt{At: time.Unix(int64(i), 0).UTC(), Phase: "start", Kind: "copy", Label: "receipt"}); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := os.Stat(path); err != nil || st.Size() > r.max {
		t.Fatalf("the file: %v, %v", st, err)
	}
	for _, old := range []string{".1", ".2", ".3"} {
		if _, err := os.Stat(path + old); err != nil {
			t.Fatalf("%s: %v", old, err)
		}
	}
	if _, err := os.Stat(path + ".4"); !os.IsNotExist(err) {
		t.Fatalf(".4 kept: %v", err)
	}
	last := lastAt(t, path)
	if last != 59 {
		t.Fatalf("the newest receipt is %d, not 59", last)
	}
	if lastAt(t, path+".1") >= firstAt(t, path) {
		t.Fatal(".1 is not older than the file")
	}
}

func lines(t *testing.T, path string) []Receipt {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []Receipt
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var x Receipt
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		out = append(out, x)
	}
	return out
}

func firstAt(t *testing.T, path string) int64 { return lines(t, path)[0].At.Unix() }

func lastAt(t *testing.T, path string) int64 {
	l := lines(t, path)
	return l[len(l)-1].At.Unix()
}
