// Package replay answers the replay harness's NDJSON exchange (tools/replay/ADAPTER.md) with the Go engine, for
// deckd replay. Records go into the session models through live.Replay, the hub's own feed and snapshot code, so the
// harness scores the engine the deck runs rather than a copy of its rules.
//
// Lanes. The harness counts decide, stall and turn as "needs you". The Go engine's lanes have the same five names
// (model.Lane*), so a view's lane is the engine's own lane, unchanged, and its state is the engine's own word
// (model.Session.View). The states, by lane:
//
//	decide  APPROVE? (the live status says waiting and no question is open); ANSWER? and PLAN OK? (an
//	        AskUserQuestion or ExitPlanMode call has no result yet); an offered "! " command at the end of a
//	        finished turn (MERGE, APPLY, APPROVE, RUN, RELEASE, SIGN IN, with " +n" when there are more); SIGN
//	        (live only: a 1Password prompt for the session's git, which transcripts do not show)
//	stall   LIMIT (a usage limit and no open turn); API ERROR (another API error, for 30 minutes, while not busy)
//	turn    YOUR TURN (a finished turn whose last recorded origin is the person's, for 180 minutes; task reports and
//	        isMeta prompts such as /loop fires and peer messages leave the origin as it was); RESUME (a usage
//	        limit whose reset time has passed, no open turn; only the person's prompt clears the limit)
//	work    WORKING or STEP n/m (busy with an open turn); BACKGROUND (busy with no open turn)
//	quiet   QUIET (YOUR TURN after 180 minutes); IDLE (anything else, such as a finished turn that a /loop fire or
//	        another agent started)
//
// What the layout adds on top of the lane (dimming a wait the person has seen, and greying it to QUIET two hours after they
// looked) needs the focused tab, which transcripts do not record, so it is not part of a replayed view.
package replay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/engine/model"
)

// Protocol is the version of the exchange this package speaks.
const Protocol = 1

// lanes maps the engine's lanes to the harness's lane names: the same five words.
var lanes = map[string]string{
	model.LaneDecide: "decide", model.LaneStall: "stall", model.LaneTurn: "turn", model.LaneWork: "work", model.LaneQuiet: "quiet",
}

// View is one session's answer: what its key shows.
type View struct {
	Lane  string `json:"lane"`
	State string `json:"state"`
	Since *int64 `json:"since"` // epoch milliseconds; null when the engine does not know
	Ask   *Ask   `json:"ask"`
	Gates []Gate `json:"gates"`
}

// Ask is the one-word action the key would ask for.
type Ask struct {
	Verb string  `json:"verb"`
	Obj  *string `json:"obj"`
}

// Gate is one offered "! " command.
type Gate struct {
	Kind string  `json:"kind"`
	Verb string  `json:"verb"`
	Ref  *string `json:"ref"`
	Repo *string `json:"repo"`
	Cmd  string  `json:"cmd"`
}

type item struct {
	Session string      `json:"session"`
	Agent   *live.Agent `json:"agent"`
}

type request struct {
	Op      string          `json:"op"`
	Session string          `json:"session"`
	Record  json.RawMessage `json:"record"`
	Now     float64         `json:"now"`
	Agent   *live.Agent     `json:"agent"` // {"status":"busy"|"idle"|"waiting"} or null: the stand-in for claude agents --json
	Items   []item          `json:"items"`
}

type hello struct {
	OK       bool   `json:"ok"`
	Engine   string `json:"engine"`
	Protocol int    `json:"protocol"`
}

type failure struct {
	Error string `json:"error"`
}

// Serve reads requests from in and writes answers to out until bye or the end of in. Only hello, view and views are
// answered, in the order asked, each flushed at once; a line that is not JSON, or an unknown op, gets an error object,
// as the reference server (tools/replay/serve.mjs) does.
func Serve(in io.Reader, out io.Writer, r *live.Replay) error {
	br := bufio.NewReaderSize(in, 1<<20)
	bw := bufio.NewWriterSize(out, 64<<10)
	answer := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		if _, err := bw.Write(b); err != nil {
			return err
		}
		return bw.Flush()
	}
	for {
		line, rerr := br.ReadBytes('\n')
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return rerr
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var q request
			var err error
			if json.Unmarshal(line, &q) != nil {
				err = answer(failure{"bad json"})
			} else {
				switch q.Op {
				case "hello":
					err = answer(hello{OK: true, Engine: "go", Protocol: Protocol})
				case "reset":
					r.Reset()
				case "feed":
					r.Feed(q.Session, q.Record)
				case "view":
					err = answer(viewOf(r, q.Session, q.Agent, at(q.Now)))
				case "views":
					now := at(q.Now)
					vs := make([]*View, len(q.Items))
					for i, it := range q.Items {
						vs[i] = viewOf(r, it.Session, it.Agent, now)
					}
					err = answer(struct {
						Views []*View `json:"views"`
					}{vs})
				case "bye":
					return bw.Flush()
				default:
					err = answer(failure{"unknown op " + q.Op})
				}
			}
			if err != nil {
				return err
			}
		}
		if rerr != nil { // end of input
			return bw.Flush()
		}
	}
}

func at(ms float64) time.Time { return time.UnixMilli(int64(ms)) }

// viewOf reads one session through the live snapshot code; nil for a session never fed.
func viewOf(r *live.Replay, id string, agent *live.Agent, now time.Time) *View {
	s, ok := r.View(id, agent, now)
	if !ok {
		return nil
	}
	lane, known := lanes[s.Lane]
	if !known {
		lane = s.Lane // a lane this package does not know yet: passed on, so the harness shows it rather than hide it
	}
	v := &View{Lane: lane, State: s.State, Gates: []Gate{}}
	if !s.Since.IsZero() {
		ms := s.Since.UnixMilli()
		v.Since = &ms
	}
	if s.Ask != nil {
		v.Ask = &Ask{Verb: s.Ask.Verb, Obj: orNull(s.Ask.Obj)}
	}
	for _, g := range s.Gates {
		o := g.Offer
		v.Gates = append(v.Gates, Gate{Kind: o.Kind, Verb: o.Verb, Ref: orNull(o.Ref), Repo: orNull(o.Repo), Cmd: o.Cmd})
	}
	return v
}

func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
