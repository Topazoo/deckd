package live

import (
	"context"

	"github.com/topazoo/deckd/internal/engine/model"
	"github.com/topazoo/deckd/internal/intake/tail"
)

// A deck start reads only the end of each transcript (backfillBytes, further back to find a turn's prompt), so a
// restart forgot what a chat mentioned before that: 58 of 68 PRs and most links (audit 2026-12-08). The rest is read
// here, in the background, one transcript at a time, into a session of its own; what it mentions is then merged into
// the live one (model.Merge): PRs, links and their titles, Slack threads, Jira keys and files, never the turn's state.
// On the 8 open chats over 2 MB a full read took 7.8 s in all, 3.2 s for the largest (797 MB).

// earlierJob is one transcript's earlier part to read.
type earlierJob struct {
	id    string
	path  string
	end   int64          // where the live tail started: the read stops there
	model *model.Session // the live session at the start: a transcript replaced since gets nothing
}

// earlierQueue holds the reads waiting: one per transcript first seen, so it stays as small as the open chats.
const earlierQueue = 256

// readEarlier reads each job's transcript up to its end and hands the mentions to the hub.
func (h *Hub) readEarlier(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-h.earlier:
			m := model.New(j.id)
			tl := tail.New(j.path, m)
			tl.SetOffset(j.end)
			if _, err := tl.Backfill(j.end); err != nil {
				h.cfg.Log("earlier part of %s: %v", j.id, err)
				continue
			}
			select {
			case h.merges <- func(h *Hub) {
				if s := h.sessions[j.id]; s != nil && s.Model == j.model {
					s.Model.Merge(m)
				}
			}:
			case <-ctx.Done():
				return
			}
		}
	}
}

// readLater asks for a transcript's part before end to be read in the background. A full queue drops the ask: the
// chat keeps what the start read.
func (h *Hub) readLater(s *Session, end int64) {
	select {
	case h.earlier <- earlierJob{id: s.ID(), path: s.Path, end: end, model: s.Model}:
	default:
		h.cfg.Log("earlier part of %s: too many waiting, not read", s.ID())
	}
}
