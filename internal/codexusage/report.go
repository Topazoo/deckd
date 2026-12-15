package codexusage

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/topazoo/deckd/internal/codexusage/model"
)

type rawWindow struct {
	Used    *float64 `json:"used_percent"`
	Minutes int      `json:"window_minutes"`
	Reset   *int64   `json:"resets_at"`
}

func parse(b []byte, now time.Time) model.Snapshot {
	if !bytes.Contains(b, []byte(`"token_count"`)) {
		return model.Snapshot{}
	}
	var event struct {
		Timestamp time.Time
		Type      string
		Payload   struct {
			Type   string
			Limits struct {
				ID                 string `json:"limit_id"`
				Primary, Secondary *rawWindow
			} `json:"rate_limits"`
		}
	}
	if json.Unmarshal(b, &event) != nil || event.Type != "event_msg" || event.Payload.Type != "token_count" || event.Payload.Limits.ID != "codex" || event.Timestamp.IsZero() || event.Timestamp.After(now) {
		return model.Snapshot{}
	}
	out := model.Snapshot{At: event.Timestamp}
	for _, w := range []*rawWindow{event.Payload.Limits.Primary, event.Payload.Limits.Secondary} {
		if w == nil || w.Used == nil || *w.Used < 0 || *w.Used > 100 || (w.Minutes != 300 && w.Minutes != 10080) {
			continue
		}
		v := &model.Window{Used: *w.Used}
		if w.Reset != nil {
			if *w.Reset <= 0 {
				continue
			}
			v.ResetsAt = time.Unix(*w.Reset, 0)
			if v.ResetsAt.After(event.Timestamp.Add(time.Duration(w.Minutes)*time.Minute + 5*time.Minute)) {
				continue
			}
		}
		if w.Minutes == 300 {
			out.Five = v
		} else {
			out.Week = v
		}
	}
	if out.Five == nil && out.Week == nil {
		return model.Snapshot{}
	}
	return out
}
