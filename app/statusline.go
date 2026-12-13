package app

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
)

// statusline is the command Claude Code runs as its statusLine. It reads the status JSON Claude Code sends on stdin,
// keeps only the usage figures (the five-hour and weekly percentages, a spend limit's share and dollars, and their reset
// times), writes them to ~/.deckd/statusline.json for the deck's usage key, and prints nothing, so the status line
// itself stays empty.
// It always exits 0, so a problem here never breaks Claude Code's own display.
func statusline() int {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0
	}
	keepUsage(io.LimitReader(os.Stdin, 1<<20), filepath.Join(home, ".deckd"))
	return 0
}

// window is one usage window as Claude Code reports it: the share used and when it resets (epoch seconds, or a time
// in text). A spend limit (rate_limits.spend_limit, which Claude Code sends behind a Claude apps gateway that sets one)
// also has the dollars spent, the limit in dollars and its period, which can lag the share by some minutes or be
// missing. Nothing else from the status JSON (folders, session ids, model, cost) is kept.
type window struct {
	Used     *float64        `json:"used_percentage"`
	ResetsAt json.RawMessage `json:"resets_at,omitempty"`
	UsedUSD  *float64        `json:"used_usd,omitempty"`
	LimitUSD *float64        `json:"limit_usd,omitempty"`
	Period   string          `json:"period,omitempty"`
}

// windows are the usage windows the deck keeps.
var windows = []string{"five_hour", "seven_day", "spend_limit"}

// tidy drops what the deck cannot use: a reset time of another shape, dollars that are not a plain amount, a period
// other than the three Claude Code names.
func (w window) tidy() window {
	if !plainTime(w.ResetsAt) {
		w.ResetsAt = nil
	}
	dollars := func(v *float64) *float64 {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
			return nil
		}
		return v
	}
	w.UsedUSD, w.LimitUSD = dollars(w.UsedUSD), dollars(w.LimitUSD)
	if w.LimitUSD != nil && *w.LimitUSD == 0 {
		w.LimitUSD = nil
	}
	switch w.Period {
	case "", "daily", "weekly", "monthly":
	default:
		w.Period = ""
	}
	return w
}

// keepUsage reads Claude Code's status JSON from r and writes only the usage windows to dir/statusline.json, replacing
// the file in one step (a rename), readable only by you. It reports whether it wrote. When the input carries no
// figures (before the first reply, or a plan without limits), the last file is left as it is.
func keepUsage(r io.Reader, dir string) bool {
	b, err := io.ReadAll(r)
	if err != nil {
		return false
	}
	var in struct {
		RateLimits map[string]window `json:"rate_limits"`
	}
	if json.Unmarshal(b, &in) != nil {
		return false
	}
	keep := map[string]window{}
	for _, k := range windows {
		w, ok := in.RateLimits[k]
		if !ok || w.Used == nil || math.IsNaN(*w.Used) || math.IsInf(*w.Used, 0) {
			continue
		}
		keep[k] = w.tidy()
	}
	if len(keep) == 0 {
		return false
	}
	out, err := json.Marshal(map[string]any{"rate_limits": keep})
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".statusline-*.json") // created 0600
	if err != nil {
		return false
	}
	_, werr := tmp.Write(out)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), filepath.Join(dir, "statusline.json")) != nil {
		_ = os.Remove(tmp.Name())
		return false
	}
	return true
}

// plainTime reports whether a reset time is a bare number or a short string, the two shapes the deck reads.
func plainTime(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 40 {
		return false
	}
	var n float64
	var s string
	return json.Unmarshal(raw, &n) == nil || json.Unmarshal(raw, &s) == nil
}
