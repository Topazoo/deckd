package actions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Receipt is one line of the receipts log: an action about to run (phase start) or what it did (phase end).
type Receipt struct {
	At      time.Time `json:"at"`
	Phase   string    `json:"phase"`
	Kind    string    `json:"kind"`
	Effect  string    `json:"effect,omitempty"`
	Label   string    `json:"label,omitempty"`
	Session string    `json:"session,omitempty"`
	Hold    bool      `json:"hold,omitempty"`
	Target  string    `json:"target,omitempty"`
	Cmd     []string  `json:"cmd,omitempty"`
	Checks  any       `json:"checks,omitempty"`
	OK      *bool     `json:"ok,omitempty"`
	Word    string    `json:"word,omitempty"`
	Out     string    `json:"out,omitempty"`
	DryRun  bool      `json:"dryRun,omitempty"`
}

// Receipts appends receipts to a JSON-lines file, readable only by you. The file starts again once it passes max,
// keeping keep old files beside it (receipts.jsonl.1 the newest), as deckd.log does: it grew without a bound (about
// 35 KB a day on one Mac, growth review of 2026-12-12, M1), and at that rate one file holds about a year.
type Receipts struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
}

// The receipts file's size before it starts again, and how many old files are kept.
const (
	receiptsMax  = 16 << 20
	receiptsKeep = 3
)

// NewReceipts makes the log at path; its folder is created if missing.
func NewReceipts(path string) *Receipts {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	return &Receipts{path: path, max: receiptsMax, keep: receiptsKeep}
}

// Path is the log's file.
func (r *Receipts) Path() string { return r.path }

// Write appends one receipt. A failure to write is returned to the caller, which stops the action: an action whose
// receipt cannot be written does not run.
func (r *Receipts) Write(x Receipt) error {
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, err := os.Stat(r.path); err == nil && st.Size()+int64(len(b)+1) > r.max {
		r.rotate()
	}
	f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// rotate moves the file to .1, .1 to .2 and so on, dropping the oldest past keep. A rename that fails is passed
// over: the write then appends to the file as it is, since an action with no receipt does not run, and a receipt
// matters more than the file's size.
func (r *Receipts) rotate() {
	_ = os.Remove(fmt.Sprintf("%s.%d", r.path, r.keep))
	for i := r.keep - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", r.path, i), fmt.Sprintf("%s.%d", r.path, i+1))
	}
	_ = os.Rename(r.path, r.path+".1")
}
