// Package prinbox reads the signed-in GitHub account's open PRs and direct
// review requests. Its results are for browsing only, separate from the live
// hub's chat-linked PRs and merge gates.
package prinbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/engine/github"
)

const (
	Key      = "consolegithub"
	authored = "is:pr is:open author:@me sort:updated-desc"
	reviews  = "is:pr is:open draft:false user-review-requested:@me sort:updated-desc"
	interval = 150 * time.Second
)

// SearchURL opens the same account search even when the CLI is offline.
func SearchURL(incoming bool) string {
	q := authored
	if incoming {
		q = reviews
	}
	return "https://github.com/pulls?q=" + url.QueryEscape(q)
}

type PR struct {
	Repo, Title, Checks, Review string
	Number                      int
	Draft                       bool
}

func (p PR) URL() string {
	return "https://github.com/" + p.Repo + "/pull/" + strconv.Itoa(p.Number)
}

type List struct {
	Rows        []PR
	At          time.Time // last successful read, retained on failure
	Unavailable bool
	Partial     bool // search cap, invalid rows or changes during pagination
}

func (l List) Fresh(now time.Time) bool {
	return !l.At.IsZero() && !l.Unavailable && !now.Before(l.At) && now.Sub(l.At) <= 2*interval
}

type Snapshot struct {
	Authored, Reviews List
}

type Source struct {
	mu    sync.RWMutex
	snap  Snapshot
	run   github.Runner
	quiet func() bool
	kick  func()
	// Only the polling goroutine reads and writes these.
	next, limitReset time.Time
}

// Start polls while the deck is visible. The clock check also handles sleep,
// when the Mac's monotonic clock can stop with time left before the next read.
func Start(ctx context.Context, quiet func() bool, kick func()) *Source {
	s := &Source{run: github.Run, quiet: quiet, kick: kick}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			s.poll(ctx, time.Now().Round(0))
			select {
			case <-t.C:
			case <-ctx.Done():
				return
			}
		}
	}()
	return s
}

// Values is an extension input for layout. A nil source means the console is off.
func (s *Source) Values() map[string]any {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	v := s.snap
	s.mu.RUnlock()
	v.Authored.Rows = slices.Clone(v.Authored.Rows)
	v.Reviews.Rows = slices.Clone(v.Reviews.Rows)
	return map[string]any{Key: v}
}

func (s *Source) paused(ctx context.Context) bool {
	return ctx.Err() != nil || s.quiet != nil && s.quiet()
}

func (s *Source) poll(ctx context.Context, now time.Time) {
	if now.Before(s.next) || now.Before(s.limitReset) || s.paused(ctx) {
		return
	}
	s.next = now.Add(15 * time.Second) // don't hammer GitHub on rapid changes of profile
	// Keep a single request in flight. Each queue can succeed independently.
	for _, query := range []string{reviews, authored} {
		if s.paused(ctx) {
			return
		}
		c, cancel := context.WithTimeout(ctx, 60*time.Second)
		list, err := s.read(c, query, now)
		cancel()
		if s.paused(ctx) {
			return
		}
		s.publish(query, list, err, false)
	}
	s.next = now.Add(interval)
}

// Show the first page while loading a large account. Never replace a complete
// snapshot with an in-progress one on subsequent refreshes.
func (s *Source) publish(query string, list List, err error, loading bool) {
	s.mu.Lock()
	dst := &s.snap.Authored
	if query == reviews {
		dst = &s.snap.Reviews
	}
	if loading && !dst.At.IsZero() {
		s.mu.Unlock()
		return
	}
	switch {
	case err == nil:
		list.Partial = loading || list.Partial
		*dst = list
	case dst.At.Equal(list.At) && len(list.Rows) > 0:
		list.Partial = true
		*dst = list
	default:
		dst.Unavailable = true
	}
	s.mu.Unlock()
	if s.kick != nil {
		s.kick()
	}
}

// Read checks with the search itself. No per-PR gh processes, comments,
// repository contents or write operations. GitHub search caps at 1,000 rows.
const searchQuery = `query($q:String!, $cursor:String) {
  rateLimit { remaining resetAt }
  search(query:$q, type:ISSUE, first:50, after:$cursor) {
    issueCount pageInfo { hasNextPage endCursor }
    nodes { ... on PullRequest {
      number url title state isDraft reviewDecision repository { nameWithOwner }
      commits(last:1) { nodes { commit { committedDate statusCheckRollup {
        contexts(first:100) { totalCount nodes {
          ... on CheckRun { name conclusion status startedAt }
          ... on StatusContext { context state }
        } }
      } } } }
    } }
  }
}`

type response struct {
	Errors []json.RawMessage
	Data   struct {
		RateLimit *struct {
			Remaining int
			ResetAt   time.Time
		}
		Search struct {
			IssueCount *int
			PageInfo   struct {
				HasNextPage *bool
				EndCursor   string
			}
			Nodes []github.InboxPR
		}
	}
}

var errIncomplete = errors.New("incomplete GitHub search")

func (s *Source) read(ctx context.Context, query string, now time.Time) (List, error) {
	out := List{At: now}
	total, cursor := -1, ""
	seen := make(map[string]bool)
	for page := 0; page < 20; page++ {
		if s.paused(ctx) || now.Before(s.limitReset) {
			return out, errIncomplete
		}
		args := []string{"api", "--hostname", "github.com", "graphql", "-f", "query=" + searchQuery, "-f", "q=" + query}
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		b, err := s.run(ctx, github.GH, args...)
		if err != nil {
			return out, err
		}
		var resp response
		if err := json.Unmarshal(b, &resp); err != nil {
			return out, err
		}
		if r := resp.Data.RateLimit; r != nil && r.Remaining < 100 && r.ResetAt.After(now) {
			s.limitReset = r.ResetAt // leave the remaining requests for interactive use
		}
		batch := resp.Data.Search
		if len(resp.Errors) > 0 || batch.IssueCount == nil || *batch.IssueCount < 0 || batch.PageInfo.HasNextPage == nil || batch.Nodes == nil {
			return out, errIncomplete
		}
		if page == 0 {
			total = *batch.IssueCount
		}
		out.Partial = out.Partial || total != *batch.IssueCount
		for _, p := range batch.Nodes {
			row := PR{Repo: p.Repository.NameWithOwner, Number: p.Number, Title: p.Title, Draft: p.IsDraft, Review: p.ReviewDecision}
			key := github.Key(row.Repo, row.Number)
			owner, name, _, ok := github.SplitKey(key)
			if !ok || owner == "." || owner == ".." || name == "." || name == ".." || p.URL != row.URL() ||
				p.State != "OPEN" || query == reviews && row.Draft || seen[key] {
				out.Partial = true
				continue
			}
			seen[key] = true
			row.Checks = p.InboxChecks()
			out.Rows = append(out.Rows, row)
		}
		if !*batch.PageInfo.HasNextPage {
			out.Partial = out.Partial || len(out.Rows) != total
			return out, nil
		}
		if page == 0 && len(out.Rows) > 0 && !s.paused(ctx) {
			s.publish(query, out, nil, true)
		}
		if batch.PageInfo.EndCursor == "" || batch.PageInfo.EndCursor == cursor {
			break
		}
		cursor = batch.PageInfo.EndCursor
	}
	out.Partial = true
	return out, nil
}
