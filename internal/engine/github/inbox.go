package github

import "time"

// InboxPR is a pull request from an account search. Search reads fewer fields
// than Fetch and must never establish head age or merge eligibility.
type InboxPR struct {
	rawPR
	Repository struct{ NameWithOwner string }
}

// InboxChecks applies the same check rules as a tracked PR, including reruns
// and Atlantis. A missing head or truncated context list has unknown CI ("").
func (p *InboxPR) InboxChecks() string {
	if len(p.Commits.Nodes) != 1 || ts(p.Commits.Nodes[0].Commit.CommittedDate).IsZero() {
		return ""
	}
	if r := p.Commits.Nodes[0].Commit.StatusCheckRollup; r != nil {
		if r.Contexts.TotalCount == nil || *r.Contexts.TotalCount != len(r.Contexts.Nodes) {
			return ""
		}
		for _, c := range r.Contexts.Nodes {
			if c.Name != "" {
				if c.Status == "" || c.Status == "COMPLETED" && c.Conclusion == "" {
					return ""
				}
			} else if c.Context == "" || c.State == "" {
				return ""
			}
		}
	}
	return Summarize("", &p.rawPR, time.Time{}).Checks
}
