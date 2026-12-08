# deckd

deckd runs an Elgato Stream Deck MK.2 as a live panel for development work on a Mac. It shows what needs you now
and makes the usual next step one press:

- **Coding-agent chats** (Claude Code today): which chat is asking you something, waiting on a permission, stopped
  on a usage limit or error, finished, or still working; a press brings its Terminal tab forward.
- **Pull requests and Terraform plans**: checks, reviews, review-bot verdicts, Atlantis plans; merge or apply with a
  hold when they are ready.
- **AWS**: sign-in state and a key per role, each opening the console in that role.
- **Desktop apps**: browser tabs (Dia, Chrome, Brave, Edge, Vivaldi, Chromium and Safari), Slack's unread badge
  and your channels, and calls: mute, camera, hand and leave for Zoom, and for Google Meet and Microsoft Teams in the
  browser.
- **Your own keys**: a script or a small Go file can add a key or a page.

deckd is not tied to Claude: Claude Code is its first and deepest integration, and each integration adds its own
keys and pages. It is early software, used daily by its author, macOS only, and built for the 15-key MK.2.

## How it behaves

- A **tap** only shows something, opens something, or brings a window forward.
- Anything that changes something outside your Mac (merge, apply, approve, leave a call) needs a **hold**; letting go
  early cancels. Every action is written to a log you can open from the deck.
- A key whose content just changed ignores presses for a moment, so a press meant for the old content never acts on
  the new one.
- The deck never sends messages or posts anything on its own.

## Requirements

- macOS 13 or later, the Stream Deck app 7.1 or later, and a Stream Deck MK.2.
- Go 1.27.4 or later to build.
- For pull requests and plans: the GitHub CLI (`gh`), signed in.
- For AWS: the AWS CLI with single sign-on profiles in `~/.aws/config`.

## Install

```sh
go build -trimpath -o bin/deckd ./cmd/deckd
bin/deckd bundle            # builds the Stream Deck plugin and its profile
bin/deckd install -yes      # copies the plugin into the Stream Deck app's plugin folder
```

Then quit and reopen the Stream Deck app and double-click `deckd.streamDeckProfile` to import the profile.
`bin/deckd doctor` checks the setup and prints what is missing; `bin/deckd preview` draws the deck in a browser
window without the hardware.

## Settings

Settings live in `~/.config/deckd/config.json`. Every field is optional. An example (all values invented):

```json
{
  "browser": "Dia",
  "ssoSession": "work",
  "awsPortal": "https://example.awsapps.com/start",
  "aws": {
    "roles": ["dev-admin", "prod-read"],
    "accounts": { "111111111111": "Dev", "222222222222": "Prod" },
    "links": [{ "name": "PROD ACCESS REQUEST", "url": "https://forms.example.com/prod-access" }]
  },
  "slack": {
    "team": "T0ABC1234",
    "channels": [{ "name": "team-core", "id": "C0ABC1234" }]
  },
  "calendarEmail": "you@example.com",
  "gates": ["merge", "apply"]
}
```

`bin/deckd doctor` reports any setting it could not use and why.

## Permissions macOS will ask for

deckd runs inside the Stream Deck app, so macOS asks on the app's behalf:

| For | Permission | Why |
| --- | --- | --- |
| Terminal and browser tabs | Automation (Stream Deck controls Terminal and your browser) | to list tabs and bring one forward |
| Zoom | Accessibility | Zoom has no scripting; its Meeting menu is read and pressed instead |
| Google Meet, Teams on the web | none from macOS; you load the browser extension | see below |
| Slack | none | the unread badge comes from the Dock; channels open through `slack://` links |

Meet and Teams run inside a browser tab, where AppleScript cannot see their buttons. The small extension in
`integrations/browser-extension` reads and presses them and talks to deckd on 127.0.0.1 only; load it unpacked from
`dia://extensions` or `chrome://extensions` (see its README).

## Integrations

| Integration | What it reads | How |
| --- | --- | --- |
| Claude Code | sessions, turns, questions, permission prompts, usage | its transcripts under `~/.claude`; the optional plugin in `integrations/claude-code` reports exact states |
| GitHub | your pull requests, checks, reviews | the `gh` CLI |
| Atlantis | plans and applies on pull requests | Atlantis's pull-request comments and statuses |
| AWS | sign-in expiry, which roles answer now | the SSO cache's expiry time and `aws sts get-caller-identity` per role |
| Browsers | open tabs; a link opens in the tab that already shows it | AppleScript (Dia, Chrome, Brave, Edge, Vivaldi, Chromium, Safari) |
| Slack | unread badge | `lsappinfo` |
| Zoom | mic, camera, hand, leave | the Meeting menu, through System Events |
| Google Meet, Microsoft Teams (web) | mic, camera, hand, leave | the deckd calls browser extension, over a WebSocket on 127.0.0.1 |
| Calendar | the next day's meetings and their Meet, Zoom or Teams links | the calendar's iCalendar feed, its address kept in the Keychain |

### Calendar

The deck reads your meetings from your calendar's private iCalendar address, so the calendar does not have to be in
the Mac's Calendar app. In Google Calendar, open Settings, pick your calendar, and copy "Secret address in iCal
format" (in Outlook: Settings, Calendar, Shared calendars, Publish a calendar, the ICS link). Then, in Terminal:

```sh
security add-generic-password -U -s "deckd calendar" -a ics -w
```

and paste the address when it asks. Set `calendarEmail` to your own address so meetings you declined stay off the
deck. `bin/deckd doctor` reads the feed once and says how many meetings it found. MORE then has a MEETINGS key, and
from five minutes before a meeting with a video link until ten minutes after it starts, the last key of the call row
on the home page says JOIN; once you are in the call, the same key takes you back to it.

## Extending deckd

- **A key from a script**: add `"scripts": {"name": {...}}` to the settings and put `script:<name>` in the grid. See
  `internal/scripts`.
- **A key or page in Go**: `layout.RegisterTile(name, tile)` adds a home key; `layout.RegisterPage(name, page)` adds
  a page (a title, a line under it, and its keys).
- **A browser**: `apps.RegisterBrowser(name, apps.Browser{List: ..., Focus: ...})` with two AppleScript scripts, one
  that lists tabs and one that brings a tab forward. See `internal/apps/browser.go` for Dia, Chrome and Safari.
- **An action**: `actions.Register(kind, actions.Handler{Effect: ..., Run: ...})`. The effect says what the action
  may do: `Look` (reads), `Go` (opens or brings forward), `Do` (changes something; the deck only runs it after a
  hold).

## Security

See [SECURITY.md](SECURITY.md) for what deckd reads, what it can change, what it trusts and how to report a problem.

## Licence

MIT, see [LICENSE](LICENSE). Icons are from [Phosphor Icons](https://phosphoricons.com) (MIT).
