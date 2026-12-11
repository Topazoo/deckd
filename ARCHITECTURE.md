# How deckd works

deckd is one Go program. The Stream Deck app starts it as the plugin (`bin/deckd` in the plugin folder) and talks to
it over a WebSocket on 127.0.0.1. Everything below happens inside that one process.

## From your Mac to a key

```
 what changes on your Mac                          what deckd keeps
 ------------------------                          ----------------
 Claude Code sessions and transcripts ----+
 process exits, the front app             |
 your sign-in expiry (AWS SSO cache)      +--> live.Hub ------> live.Snapshot
 GitHub, through gh                       |
 idle time and screen lock (ioreg) -------+
 Slack's badge, browser tabs, a call,
 the Mac's input level, AWS roles -------------> apps.Poller --> apps.State
 your colleague's pull requests ---------------> auto.Watcher -> auto.State
 your calendar's feed -------------------------> calendar.Watcher -> calendar.State
 script keys, registered sources --------------> scripts, sources -> Input.Ext

                     all of it, with the page you are on, the chat keys' places and your settings
                                                   |
                                                   v
                                    layout.Layout(Input) -> 15 layout.Key
                                    (each: a face.Key to draw, a tap, a hold)
                                                   |
                                                   v
                                    render: each face.Key as a 144 x 144 PNG
                                                   |
                                                   v
                     device.Runtime sends the keys whose picture changed to the Stream Deck app
```

- **Events first.** Claude Code's session files and transcripts, the SSO cache and process exits are watched
  (fsnotify and kqueue). A question, a permission prompt or an offered command shows as soon as its transcript line
  is written; a finished turn waits 20 seconds first, so a chat that carries on by itself never lights.
  What has no events is read on a cadence: GitHub through `gh`, the desktop apps every few seconds, the calendar
  every five minutes.
- **Each app read runs on its own.** A slow read (a browser waiting on macOS's permission question, eleven AWS CLI
  starts) never holds up another, so a call's keys stay current.
- **Layout is a pure function** of its input, apart from the chat keys' remembered places. The same input draws the
  same keys, which is what the layout tests and `deckd frame` rely on.

## From a press to an action

```
 keyDown / keyUp from the Stream Deck app
        |
        v
 device.Runtime: the press grammar
   - the first press after the Mac was locked or idle for 10 minutes only wakes the deck
   - a key that changed what it is in the last 400 ms ignores the tap (1.5 s for a hold)
   - a key with a hold: released before 300 ms is a tap; held to the end (1 s) runs the hold; let go in between
     and nothing happens (the key says LET GO = CANCEL while it fills)
        |
        v
 actions.Env.Perform(action, fromHold)
   - Look acts inside the deck; Go opens, brings forward or copies; Do changes something and needs fromHold
   - Go and Do: a receipt in ~/.deckd/receipts.jsonl first (no receipt, no action), the handler, a receipt after
        |
        v
 the result's word flashes on the key (OPENED, COPIED, MERGED, FAILED ...); the next redraw shows the new state
```

Merges, Atlantis applies and deployment approvals (`internal/engine/gates`) add their own checks at the hold: the PR,
plan or run is read again, the head commit is pinned in the command (for an approval, the run must still be at the
commit the key showed), and the result is read back from GitHub before the key says MERGED, APPLIED or APPROVED.

## Packages

| Package | What it does |
| --- | --- |
| `app` | the program: the plugin, and the `doctor`, `frame`, `preview`, `bundle`, `install`, `replay`, `statusline` and `snap` commands; `app.Main` runs it |
| `cmd/deckd` | `main`, which calls `app.Main`: a module of your own builds a deckd with its extensions the same way |
| `deck` | the public package for Go extensions, declared the way the deck shows them: a `Key` (what one key shows and what a press does: `Opens`, `Link`, `Copy`, `OnPress`, `OnHold`), a `Page`, and `Tile`, `NewPage`, `Source` and `Browser` to put them on the deck. The Python library uses the same names (v0) |
| `internal/wire` | the extension protocol's keys, faces and state as JSON: what the host decodes from an extension, how they reach `face`, `layout` and `actions`, and what `deck` builds its keys on |
| `examples/unread` | an extension in a module of its own, on `deck` and `app` only: the one EXTENDING.md walks through, built and tested in CI |
| `internal/host` | extensions in any language: runs each program the settings name, speaks the extension protocol (docs/protocol.md) with it, and adds its tiles, pages and actions through `internal/wire` |
| `sdk/python` | the Python library: `deckd.py` (keys and pages as classes: attributes for what a key shows, methods for what a press does; pictures from files, bytes or Pillow), its tests, and examples that `internal/host`'s tests run as deckd runs them |
| `sdk/typescript` | the JavaScript and TypeScript library: `deckd.mjs` with its types in `deckd.d.mts` (a key is an object: what it shows, and `opens`, `link`, `copy`, `onPress` or `onHold`; a page is a function returning its keys), on Node 20 or later with nothing to install, its tests, and a counter that `internal/host`'s tests run as deckd runs it |
| `examples/protocol` | the protocol spoken by hand, in Python with no library: a model for a library in another language |
| `internal/engine/live` | the hub: watches Claude Code's sessions and the other event sources, keeps the snapshot |
| `internal/engine/model` | one session's state, built line by line from its transcript |
| `internal/engine/ask` | what a session needs from you, as a verb and a short object |
| `internal/engine/github` | the pull requests the sessions mention, through `gh`, 15 to a GraphQL query: a PR a chat just named at once, offered gates' PRs every 15 s, the rest each minute (merged ones are read once); out of view, gates' PRs wait for the minute. The GitHub Actions runs chats link to, on the same plan (a run waiting for your approval counts as a gate; a finished run is read once) |
| `internal/engine/gates` | merging a PR, posting an Atlantis apply and approving a deployment a run waits on, with their checks and read-back |
| `internal/apps` | the desktop apps: browser tabs, Zoom, Meet and Teams calls, Slack's badge, AWS roles, the Mac's mic, and whether Granola records (CoreAudio's list of the apps taking audio input, the one file that calls C) |
| `internal/bridge` | deckd's end of the calls browser extension for Meet and Teams on the web |
| `internal/pairing` | the keys deckd and the calls browser extension share, one per browser, made by pairing with a hold on the deck and kept in `~/.deckd/pairings.json`, and the proofs each side makes with them |
| `internal/auto` | auto-approve: a colleague's pull requests, approved while you have it on |
| `internal/calendar` | meetings from your calendar's iCalendar feed |
| `internal/scripts` | script keys: programs that print JSON |
| `internal/sources` | data sources an extension registers |
| `internal/extensions` | where an extension inside this repository goes; `app` links it in (EXTENDING.md) |
| `internal/layout` | what each key shows and what a press does, home and every page |
| `internal/face` | what one key shows, as data: the contract between layout and render |
| `internal/render` | draws a face as a picture, from the system's own fonts |
| `internal/pictures` | the pictures keys show: a tile's in its icon place, a picture key's across the key, a gallery's across a square of keys. It fetches https pictures with curl, decodes GIF frames, keeps what the deck drew lately within a budget, and tells the motion clock when a picture's frame changes, so a still picture is drawn once |
| `internal/device` | the press grammar and the link to the Stream Deck app |
| `internal/actions` | everything a press can do outside the deck, with effects and receipts |
| `internal/config` | your settings, checked when they load |
| `internal/preview` | the deck without the device: `deckd preview` and `deckd frame` |
| `internal/bundle` | the plugin folder and profile the Stream Deck app installs |
| `internal/intake/safe`, `internal/intake/tail` | contain panics to one unit of work; follow an append-only file |
| `internal/replay` | scores the engine against recorded transcripts |
| `internal/wake` | notices the Mac slept (Go's clock stops in sleep), so deckd reads GitHub, AWS and the apps again |
| `internal/version` | names a build: its release, commit and the first 16 hex characters of its SHA-256 |

## What deckd keeps on disk

- `~/.config/deckd/config.json`: your settings (`DECKD_CONFIG` points elsewhere).
- `~/.deckd` (folder 0700, files 0600): `spots.json` (which key each chat has), `receipts.jsonl` (every Go and Do
  action, before and after), `deckd.log`, `deck.png` (what the device shows, as one picture), `awake.json`,
  `automations.json`, `mic.json`, `statusline.json` (usage figures from Claude Code's status line).
- The macOS Keychain item "deckd calendar": your calendar feed's address.

## The network

Only `app` (the program), `internal/device`, `internal/preview` and `internal/bridge` may import Go's network packages;
`app/boundary_test.go` fails if any other package does, even through what it imports. All three of deckd's own
connections are on 127.0.0.1 (the Stream Deck app, the calls extension, the preview page). Everything else goes
through programs you already use (`gh`, `aws`, `curl`). SECURITY.md has the full account.
