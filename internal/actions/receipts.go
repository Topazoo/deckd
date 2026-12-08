package actions

import (
	"encoding/json"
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

// Receipts appends receipts to a JSON-lines file, readable only by you.
type Receipts struct {
	mu   sync.Mutex
	path string
}

// NewReceipts makes the log at path; its folder is created if missing.
func NewReceipts(path string) *Receipts {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	return &Receipts{path: path}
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
	f, err := os.OpenFile(r.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}
