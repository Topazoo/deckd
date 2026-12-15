# How deckd works

The Stream Deck app starts the Go plugin (`bin/deckd` in the plugin folder) and talks to it over a WebSocket on
127.0.0.1. The plugin owns the device loop. Go extensions run in that process. Hosted extensions run as separate
programs over [JSON-RPC on standard input and output](docs/protocol.md). Script keys launch short-lived commands.
The optional calls browser extension and Easel clients have separate local connections.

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
 Console feeds and macro state ----------------> startConsole ----> Input.Ext
 Easel clients -> local socket ----------------> device.Runtime --> Input.Ext

                     all of it, with the page you are on, the chat keys' places and your settings
                                                   |
                                                   v
                                    layout.Layout(Input) -> 15 layout.Key
                                    (each: a face.Key to draw, a tap, a hold)
                                                   |
                                                   v
                                    render: each face.Key as a PNG
                                                   |
                                                   v
                     device.Runtime sends the keys whose picture changed to the Stream Deck app
```

- **Events first.** Claude Code's session files and transcripts, the SSO cache and process exits are watched
  using fsnotify and kqueue. The hub updates the snapshot as transcripts change. Other readers poll GitHub
  through `gh`, desktop apps every few seconds and the calendar every five minutes.
- **App reads run independently.** The call reader can update the controls while a browser script waits
  for macOS permission or AWS role checks are still running.
- **Layout and animation run at different rates.** Layout combines snapshots, time, page state and remembered
  positions. The runtime can advance a moving key between layouts. It skips animation frames under backpressure.
  The renderer works at 144 × 144 and can send 72 × 72 images when all attached devices fit the MK.2 profile.

## Console, Easel and calls

`"console": true` enables [Console](docs/console.md) and includes [Easel](docs/easel.md).
`"easel": true` enables drawing on an existing layout independently. The plugin starts additional
Console readers in `app/console.go`. Their snapshots feed the layout without running a Docker, GitHub or
SQLite query on every frame. The optional Spectrum page has its own microphone monitor in the plugin.

Claude Code and Codex use an MCP server over standard input and output. SDK clients can invoke
`deckd easel rpc`. Both paths send bounded requests to the plugin's Unix socket. The runtime validates
boards, applies revisions and decides when a drawing can appear. A tap can open a detail panel.
CloudWatch polling requires a separate hold on the device. Offline `deckd easel render` draws a PNG
without publishing a board or starting a subscription.

The page registry carries call policy separately from page contents. A detected meeting can interrupt
Easel or an extension that requested `onCall: "yield"` before its first draw. The runtime cancels pending
gestures and prioritizes the meeting controls. Updated drawings remain in the library. Explicitly returning
to a suspended extension instance resumes it. See [meeting interruptions](docs/protocol.md#meeting-interruptions).

## From a press to an action

```
 keyDown / keyUp from the Stream Deck app
        |
        v
 device.Runtime: the press grammar
   - the first press after the Mac was locked or idle for 10 minutes only wakes the deck
   - a changed target normally blocks taps for 400 ms and holds for 1.5 s
   - selected Console navigation, macro hints and Back-to-Home have shorter paths
   - a key with a double-tap handler waits up to 250 ms for the second tap
   - a key with a hold: released before 300 ms is a tap; held to the end (1 s) runs the hold; let go in between
     and nothing happens (the key says LET GO = CANCEL while it fills)
        |
        v
 device.Runtime.act handles local navigation, Easel and Spectrum directly
        |
        v
 registered actions -> actions.Env.Perform(action, fromHold)
   - Look stays on the deck, Go can open, copy or control an app, Do requires a completed hold
   - Go and Do attempt to log a receipt before and after. Only Do requires a successful start receipt.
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
| `app` | Plugin and CLI entry point, including `doctor`, `frame`, `preview`, `bundle`, `install`, `easel`, `unpair`, `replay`, `statusline` and `snap` |
| `cmd/deckd` | `main`, which calls `app.Main`: a module of your own builds a deckd with its extensions the same way |
| `deck` | the public package for Go extensions, declared the way the deck shows them: a `Key` (what one key shows and what a press does: `Opens`, `Link`, `Copy`, `OnPress`, `OnHold`), a `Page`, and `Tile`, `NewPage`, `Source` and `Browser` to put them on the deck. The Python library uses the same names (v0) |
| `deck/easel` | Public Go drawing client, including [a freeform canvas example](deck/easel/example_test.go) |
| `internal/easel`, `internal/easelmetrics` | Drawing model, MCP tools, in-memory board store and opt-in CloudWatch subscriptions |
| `internal/prinbox`, `internal/dockerview`, `internal/logissues` | Console's GitHub searches, local Docker Desktop inventory and summaries of deckd's own logs |
| `internal/codexrecent`, `internal/codexusage` | Recent Codex editor threads and local usage measurements |
| `internal/spectrum` | Microphone samples and frequency analysis while Spectrum is active |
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
| `internal/apps` | Browser tabs, calls, Slack badge and sidebar, AWS roles, audio controls and Granola input activity |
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
| `internal/actions` | Registered actions, their effects and receipts |
| `internal/config` | your settings, checked when they load |
| `internal/preview` | the deck without the device: `deckd preview` and `deckd frame` |
| `internal/bundle` | the plugin folder and profile the Stream Deck app installs |
| `internal/intake/safe`, `internal/intake/tail` | contain panics to one unit of work; follow an append-only file |
| `internal/replay` | scores the engine against recorded transcripts |
| `internal/wake` | notices the Mac slept (Go's clock stops in sleep), so deckd reads GitHub, AWS and the apps again |
| `internal/version` | names a build: its release, commit and the first 16 hex characters of its SHA-256 |

## What deckd keeps on disk

- `~/.config/deckd/config.json`: your settings (`DECKD_CONFIG` points elsewhere).
- `~/.deckd` holds local preferences and chat positions, receipts, logs, the last-frame image, pairing keys,
  cached pictures, usage, automation and audio state. See [files the deck writes](SECURITY.md#files-the-deck-writes).
- The runtime keeps up to six Easel boards in memory. A board expires 30 minutes after its last material
  change, even if pinned. Private Easel views send blank key images to the `deck.png` mirror.
- The macOS Keychain item "deckd calendar": your calendar feed's address.

## The network

The app connection, calls bridge and browser preview use 127.0.0.1. Easel uses `~/.deckd/easel.sock`.
The plugin invokes external programs such as `gh`, `aws` and `curl` for remote data. The Docker CLI
uses the local Docker Desktop socket. [The import test](app/boundary_test.go) restricts dependencies
on selected Go networking packages in this module. It cannot constrain programs launched by the plugin.
See [network access and trust](SECURITY.md#the-network).
