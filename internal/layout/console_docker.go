package layout

import (
	"strings"

	"github.com/topazoo/deckd/internal/dockerview"
	"github.com/topazoo/deckd/internal/face"
)

func init() {
	RegisterTile(dockerview.Key, one(dockerOverview))
	RegisterPage(dockerview.Key, dockerPage)
}

func dockerSnapshot(in Input) (dockerview.Snapshot, string) {
	v, _ := in.Ext[dockerview.Key].(dockerview.Snapshot)
	switch {
	case v.Status != "":
		return dockerview.Snapshot{}, v.Status
	case v.At.IsZero():
		return dockerview.Snapshot{}, "Checking"
	case !v.Current(in.Now):
		return dockerview.Snapshot{}, "Stale"
	}
	return v, ""
}

func dockerCounts(v dockerview.Snapshot) (running, faults, checked int) {
	for _, c := range v.Rows {
		if c.State == "running" {
			running++
		}
		if c.Fault() {
			faults++
		}
		if c.Health != "" {
			checked++
		}
	}
	return
}

func dockerOverview(in Input) Key {
	v, status := dockerSnapshot(in)
	running, faults, _ := dockerCounts(v)
	lane := face.Quiet
	switch {
	case status != "":
		if status != "Checking" {
			lane = face.Warn
		}
	case faults > 0:
		status = itoa(faults) + plural(faults, " fault", " faults")
		lane = face.Stall
	default:
		status = itoa(running) + " running"
		if running > 0 {
			lane = face.Work
		}
	}
	return hubKey(dockerview.Key, "stack", "Docker", status, lane)
}

// Worktrees often differ only at the end. Drop a shared prefix at a word
// boundary, keep the base container's own name, and disambiguate equal tails.
func dockerLabels(rows []dockerview.Container) map[string]string {
	prefixes := map[string]int{}
	for _, c := range rows {
		for i, ch := range c.Name {
			if ch == '-' || ch == '_' {
				prefixes[c.Name[:i]]++
			}
		}
	}
	labels := map[string]string{}
	count := map[string]int{}
	for _, c := range rows {
		name := c.Name
		if prefixes[name] == 0 {
			for i, ch := range c.Name {
				if (ch == '-' || ch == '_') && prefixes[c.Name[:i]] > 1 && i+1 < len(c.Name) {
					name = c.Name[i+1:]
				}
			}
		}
		name = strings.NewReplacer("-", " ", "_", " ").Replace(name)
		for len(name) > 17 {
			_, tail, ok := strings.Cut(name, " ")
			if !ok || tail == "" {
				name = "…" + name[len(name)-15:]
				break
			}
			name = tail
		}
		name = strings.Join(strings.Fields(name), " ")
		labels[c.ID] = name
		count[strings.ToLower(name)]++
	}
	for id, name := range labels {
		if count[strings.ToLower(name)] > 1 {
			labels[id] = id[:min(4, len(id))] + " " + name
		}
	}
	return labels
}

func dockerState(c dockerview.Container) (string, face.Lane) {
	lane := face.Quiet
	state := c.State
	if c.State == "running" {
		lane = face.Work
	}
	if c.Health != "" {
		state = c.Health
	}
	if c.Health == "healthy" {
		lane = face.OK
	}
	if c.Health == "starting" || c.State == "paused" {
		lane = face.Warn
	}
	if c.ExitCode != "" {
		state = "exit " + c.ExitCode
	}
	if c.Fault() {
		lane = face.Stall
	}
	return strings.ToUpper(state[:min(1, len(state))]) + state[min(1, len(state)):], lane
}

func dockerTools() []Key {
	return []Key{
		{Ident: "docker:desktop", Face: face.Key{Kind: face.Tile, Icon: "docker", Name: "Desktop", State: "Open Docker", Mark: face.MarkOut, Lane: face.Quiet}, Tap: &Action{Kind: "docker-desktop", Label: "open Docker Desktop"}},
		{Ident: "docker:refresh", Face: face.Key{Kind: face.Tile, Icon: "clock-counter-clockwise", Name: "Refresh", State: "Containers", Lane: face.Quiet}, Tap: &Action{Kind: "docker-refresh", Label: "refresh Docker"}},
	}
}

func dockerPage(in Input) (string, string, []Key) {
	v, status := dockerSnapshot(in)
	items := dockerTools()
	if status != "" {
		items = append(items, flatKey("warning", "Local engine", status, face.Warn, "docker:status"))
		return "Docker", status, items
	}
	labels := dockerLabels(v.Rows)
	if id := in.View.ID; id != "" {
		for _, c := range v.Rows {
			if c.ID == id {
				return dockerDetail(c, labels[c.ID])
			}
		}
		return "Docker", "Gone", append(items, flatKey("warning", "Container", "No longer listed", face.Warn, "docker:gone"))
	}
	running, faults, checked := dockerCounts(v)
	faultLane := face.Quiet
	if faults > 0 {
		faultLane = face.Stall
	}
	items = append(items, flatKey("stack", "Running", itoa(running)+" of "+itoa(len(v.Rows)), face.Work, "docker:running"))
	for _, c := range v.Rows {
		state, lane := dockerState(c)
		k := hubKey(dockerview.Key, "stack", labels[c.ID], state, lane)
		k.Ident = "docker:container:" + c.ID
		k.Tap.ID = c.ID
		if len(c.Ports) > 0 {
			k.Face.Badge = c.Ports[0].Host
			if len(c.Ports) > 1 {
				k.Face.Badge += "+"
			}
			k.Face.Head = "Port " + k.Face.Badge
		}
		items = append(items, k)
	}
	items = append(items,
		flatKey("warning", "Faults", itoa(faults), faultLane, "docker:faults"),
		flatKey("list-checks", "Health data", itoa(checked)+" of "+itoa(len(v.Rows)), face.Quiet, "docker:checks"),
		flatKey("clock-counter-clockwise", "Last read", v.At.Local().Format("15:04:05"), face.Quiet, "docker:time"))
	return "Docker", itoa(len(v.Rows)) + plural(len(v.Rows), " container", " containers"), items
}

func dockerDetail(c dockerview.Container, label string) (string, string, []Key) {
	state, lane := dockerState(c)
	copyKey := func(kind, title, sub, text string) Key {
		return Key{Ident: "docker:" + c.ID + ":" + kind, Face: face.Key{Kind: face.Tile, Icon: "copy", Name: title, State: sub, Lane: face.Quiet},
			Tap: &Action{Kind: "copy", Text: text, Label: "Docker " + title}}
	}
	health := firstNonEmpty(c.Health, "No report")
	items := []Key{
		flatKey("stack", "Engine", c.State, lane, "docker:state"),
		flatKey("list-checks", "Health", health, lane, "docker:health"),
		copyKey("name", "Copy name", label, c.Name),
	}
	for i, p := range c.Ports {
		sub := p.Target + "/" + p.Protocol
		id := p.Host + ":" + sub
		items = append(items, copyKey("port:"+id, "Copy port", p.Host, p.Host),
			flatKey("arrow-up-right", "To container", sub, face.Quiet, "docker:port:"+id))
		if p.Loopback != "" && c.State == "running" {
			items = append(items, copyKey("local:"+id, "Copy local", p.Loopback, p.Loopback))
		}
		if i == 0 {
			items = append(items, flatKey("hash", "Published", itoa(len(c.Ports))+plural(len(c.Ports), " port", " ports"), face.Quiet, "docker:published"))
		}
	}
	if len(c.Ports) == 0 {
		items = append(items, flatKey("hash", "No ports", "Published", face.Quiet, "docker:noports"))
	}
	items = append(items, copyKey("id", "Copy ID", c.ID[:min(len(c.ID), 12)], c.ID))
	if command := c.LogsCommand(); command != "" {
		items = append(items, copyKey("logs", "Logs command", "Copy only", command))
	}
	items = append(items, dockerTools()...)
	return label, state, items
}
