# deckd

deckd runs an Elgato Stream Deck MK.2 as a live panel for development work on a Mac. It shows what needs you now
and makes the usual next step one press:

- **Coding-agent chats** (Claude Code today): which chat is asking you something, waiting on a permission, stopped
  on a usage limit or error, finished, or still working; a press brings its Terminal tab forward, and a hold runs a
  command the chat left you in that chat.
- **Pull requests, Terraform plans and deployments**: checks, reviews, review-bot verdicts, Atlantis plans, and GitHub
  Actions runs waiting for your approval; merge, apply or approve with a hold when they are ready.
- **AWS**: sign-in state and a key per role, each opening the console in that role.
- **Desktop apps**: browser tabs from one browser or several, a page each (Dia, Chrome, Brave, Edge, Vivaldi, Chromium
  and Safari), Slack's unread badge and your channels, and calls in Zoom, and in Google Meet and Microsoft Teams in the
  browser: mute and camera on home, and a page for the call with the hand, leaving, and sharing the screen in Zoom.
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
- Chat names in Chinese, Japanese and Korean show as written. A name in a script that runs right to left or joins its
  letters (Arabic, Hebrew, Hindi, Thai and others) shows the chat's folder instead, as the deck cannot draw it.
- When the Mac sleeps or the screen locks, the Stream Deck app disconnects the deck, and connects it again when you are
  back. Stream Deck 7.6.1 then gives the running deckd none of its keys. If none comes back within 5 seconds, deckd
  stops and the app starts it again, which brings them back.

## Requirements

- macOS 13 or later, the Stream Deck app 7.1 or later, and a Stream Deck MK.2.
- Go 1.27.5 or later to build.
- For pull requests and plans: the GitHub CLI (`gh`), signed in.
- For AWS: the AWS CLI with single sign-on profiles in `~/.aws/config`.

## Install

```sh
go build -trimpath -o bin/deckd ./cmd/deckd
bin/deckd bundle            # builds the Stream Deck plugin and its profile
bin/deckd install -yes      # copies the plugin into the Stream Deck app's plugin folder
```

Then quit and reopen the Stream Deck app. The plugin carries its own profile: the first time deckd starts with none
of its keys on the device, it asks the app to show that profile, and the app asks you once to install it.
`bin/deckd doctor` checks the setup and prints what is missing; `bin/deckd preview` draws the deck in a browser
window without the hardware.

The deck draws only while the device shows a profile holding its keys: on any other profile the Stream Deck app never
tells deckd its keys are there. When a 5 x 3 Stream Deck shows none of them 30 seconds after it connects, deckd asks
the app for its profile, once each time deckd starts; a profile you pick yourself after that stays. If the keys stay
dark, pick deckd in the profile menu at the top of the Stream Deck window, and make it the default profile: the app
goes back to its default profile whenever the app in front has no profile of its own, so another default takes the
deck from deckd each time you change apps. `bin/deckd doctor` says which profile the app has set for the device and
which profile is the default, and `~/.deckd/deckd.log` says when deckd's keys appear and go.
`dist/deckd.streamDeckProfile` is the same profile, to import by hand with a double-click.

## Settings

Settings live in `~/.config/deckd/config.json`. Every field is optional. When you save the file, deckd stops and the
Stream Deck app starts it again with the new settings; a save that does not read changes nothing, and MORE
on home says SETTINGS ERROR until the file reads again (`bin/deckd doctor` says what is wrong). An example (all values
invented):

```json
{
  "browser": "Dia",
  "browsers": ["Dia", "Google Chrome"],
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
  "tools": ["atlantis"],
  "gates": ["merge", "apply", "run", "deploy"]
}
```

`bin/deckd doctor` reports any setting it could not use and why.

`browser` is the app links open in. `browsers` lists the browsers whose tabs the deck shows. With two or more, the
home key is BROWSERS, and its page has a key for each one that is open, in the order `browsers` names them; that key
opens the browser's own tabs, the one you were on last first. A tap brings the tab forward in its own browser. Without
`browsers`, the deck shows the tabs of `browser`. Name a browser as its app does (`Google Chrome`) or in a word
(`Chrome`, `Edge`, `Brave`).

Keys for tools not every developer uses stay off until the settings turn them on: Atlantis, AWS, Slack, a browser's
tabs, and docs and team-site links. A tool is on when `tools` names it (`"tools": ["atlantis", "aws"]`) or when its
own settings are there (`atlantisUser` for Atlantis; `ssoSession`, `aws` or `awsPortal` for AWS; `slack`; `browser` or
`browsers`; `docs`; `sites`). A tool that is off has no keys, on home or on MORE, and the deck does not check AWS,
Slack or the browser for it. Atlantis's statuses on a pull request are still read, so the deck still refuses to merge
one whose plan was not applied. With none on, home shows your chats, COMMANDS TO RUN, PRS TO MERGE, CLAUDE USED, MIC,
CAMERA and MORE. Docs and team-site links, when on, are on the BROWSERS page and on MORE. An `atlantis apply` a chat
leaves runs from the deck only with `atlantis` in `tools` and `apply` in `gates`; otherwise COMMANDS TO RUN lists it to
copy. `bin/deckd doctor` lists which tools are on.

`gates` turns on the holds that change something: `merge` and `apply` for pull requests and plans, `run` for commands
a chat leaves you, and `deploy` for approving a deployment a chat links to (below). Without them, those keys show
status and copy commands, and run nothing.

## Commands a chat leaves you

When a chat's reply ends with a command for you to run (a line starting with `! `), COMMANDS TO RUN lists it. A tap
copies it with `! ` in front and brings its chat forward, to paste there and run with Return. With `run` in `gates`, a
hold types it into that chat for you: the chat runs it in its own shell, sees what it printed and carries on. On
home, a chat that waits on one such command runs it on a hold of its key; a chat that left several opens its own list
on a tap, where each runs on a hold.

Before it types, deckd reads the chat again, and types nothing unless all of these hold:

- the chat still asks for that exact command;
- Claude Code says the chat is idle at its prompt, and the chat runs Claude Code 2.1.333 or later;
- the command is one line of at most 1,500 characters, with no control characters;
- Claude Code's own keys are in use (there is no `~/.claude/keybindings.json`);
- the chat's Claude Code is the program in front on its Terminal tab.

Anything you had typed at that chat's prompt is put aside first (Claude Code's ctrl+s) and comes back after the
command runs. A command over several lines (a heredoc) is copied, not run.

A merge or an apply a chat asked for goes into that chat too, so the chat sees it done, but only after the deck's own
checks: the hold reads the PR again and checks it as the deck's own merge or apply would (CI, the review, the commit
you saw, Atlantis's plan), then types the command it checked, pinned to that commit
(`gh pr merge 11 --repo acme/widgets --squash --match-head-commit <sha>`), in place of the chat's own line. The key
says MERGED once GitHub does. This holds on COMMANDS and on the PR and plan pages, whose holds read TO MERGE IN CHAT
and TO APPLY IN CHAT. While the chat is busy, the key says CHAT IS BUSY and waits. A merge no chat asked for, and one
whose chat the deck cannot type into (no Terminal tab, an older Claude Code), is run by the deck itself, as it is with
`run` off.

A chain of them in one line (`gh pr merge 11 ... && gh pr merge 12 ...`) holds on COMMANDS the same way, on a key that
names every PR it merges (MERGE WIDGETS #11 AND #12): the deck checks every step, then types the steps it checked,
each pinned to its commit, joined with `&&`, and says MERGED once GitHub says each is. A step that cannot go names its
PR when you hold the key (CAN'T MERGE, #12 NEEDS A REVIEW), and nothing is typed. The deck does not run a chain
itself: with `run` off a hold copies it, as a tap does, and a chat it cannot type into says why (NO TAB, UPDATE
CLAUDE). A chat's key on the home screen opens that chat's commands for a chain, as it opens a PR's page for one
merge.

A key whose command cannot run or merge right now says why when you hold it, and does nothing else: CAN'T RUN, CHAT
IS BUSY; CAN'T MERGE, NOT YOUR PR. A quick tap still copies it.

### A deployment waiting for your approval

A GitHub Actions run can stop and wait for someone to approve a deployment to an environment, such as `production`
with required reviewers. When a chat's reply links a run (`https://github.com/acme/widgets/actions/runs/123`), the
deck asks GitHub whether that run waits for you. Only an environment GitHub says you may approve gets a key, or one
you may start as an admin (below). Most runs a chat links to are CI runs that wait on nobody: those get no key and do
not light the chat.

The key is on COMMANDS and names the repository and the environment: APPROVE WIDGETS PRODUCTION. A tap opens the run
on GitHub, to see what it would deploy. With `deploy` in `gates`, a hold approves it. The hold reads the run again
first, and approves nothing unless the run is still at the commit the key showed, the environment still waits, and
GitHub still says you may approve it; otherwise the key says why (RUN CHANGED, NOT WAITING, NOT YOUR REVIEW). A key
drawn from a read of GitHub more than 3 minutes old does not approve (CAN'T APPROVE, GITHUB 4M OLD).

With `run` in `gates` too, the hold types the approval into the chat that linked the run, so the chat sees it done,
and while that chat is busy the key says CHAT IS BUSY and waits. Without `run`, or when the deck cannot type into the
chat (no Terminal tab, an older Claude Code), the deck approves it itself. Either way the approval is one call to
GitHub's API, with the environment's id from GitHub's answer:

```
gh api --method POST repos/acme/widgets/actions/runs/123/pending_deployments \
  -F 'environment_ids[]=456' -f 'state=approved' -f 'comment=Approved from the Stream Deck (deckd)'
```

The key says APPROVED once the run's review history shows your approval, and NOT APPROVED when the environment
stopped waiting for another reason (someone rejected the run, or it was cancelled). On home, a chat that waits only on
that approval reads APPROVE?, and with `deploy` on a hold of its key approves it the same way.

GitHub takes no approval from the person who started the run when the environment has "Prevent self-review" on, and
its API has no call for the way an admin goes past that rule: the "Start all waiting jobs" button on the run's page.
So when you started the run yourself, are an admin of the repository, and the environment lets admins past its rules
(GitHub's "Allow administrators to bypass configured protection rules", on unless turned off), the key still shows,
reading APPROVE ON GITHUB: a tap opens the run, where that button takes it, and a hold says ON GITHUB ONLY and
approves nothing. On home the chat's key reads APPROVE PYPI? as for any approval, and its hold says to open the run
from COMMANDS.

While a linked run waits for you, the deck reads it every 15 seconds when the deck is in view; other linked runs once
a minute; a finished run not again. Whether you are an admin of a repository, and whether an environment lets admins
past its rules, it reads at most every 30 minutes. A run leaves the deck when the chat no longer offers it: when you
next prompt that chat, or 24 hours after the reply.

## Permissions macOS will ask for

deckd runs inside the Stream Deck app, so macOS asks on the app's behalf:

| For | Permission | Why |
| --- | --- | --- |
| Terminal and browser tabs | Automation (Stream Deck controls Terminal and each browser it shows tabs from; macOS asks once for each) | to list tabs and bring one forward |
| Zoom | Accessibility | Zoom has no scripting; its Meeting menu is read and pressed instead |
| Google Meet, Teams on the web | none from macOS; you load the browser extension | see below |
| Slack | none | the unread badge comes from the Dock; channels open through `slack://` links |

Meet and Teams run inside a browser tab, where AppleScript cannot see their buttons. The small extension in
`integrations/browser-extension` reads and presses them and talks to deckd on 127.0.0.1 only, after the two prove they
share a key. `deckd install -yes` writes it with its key to `~/.deckd/browser-extension`; load that folder unpacked from
`dia://extensions` or `chrome://extensions` (see its README). Until it reports, a Meet meeting open in the browser
gets one key, GO TO MEET (NO DECK EXTENSION), which brings its tab forward so you can mute there, and
`bin/deckd doctor` says whether the extension has reached the deck since it started.

## Integrations

Claude Code, Claude usage and GitHub are always on. Atlantis, AWS, browsers, Slack, docs and sites are tools you turn
on in the settings (above). Zoom, Meet and Teams show only while you are in a call, and the calendar only once its
feed is in the Keychain.

| Integration | What it reads | How |
| --- | --- | --- |
| Claude Code | sessions, turns, questions, permission prompts | its session list and transcripts under `~/.claude` |
| Claude usage | how much of the five-hour and weekly limits you have used | Claude Code's status line command, `deckd statusline` (below) |
| GitHub | your pull requests, checks, reviews | the `gh` CLI |
| Atlantis | plans and applies on pull requests | Atlantis's statuses, and comments only by Atlantis itself: a GitHub App named like Atlantis, or the login in `atlantisUser` when it runs with a user token |
| AWS | sign-in expiry, which roles answer now | the SSO cache's expiry time and `aws sts get-caller-identity` per role |
| Browsers | open tabs; a link opens in the tab that already shows it | AppleScript (Dia, Chrome, Brave, Edge, Vivaldi, Chromium, Safari) |
| Slack | unread badge | `lsappinfo` |
| Zoom | mic, camera, hand, leave, sharing the screen | the Meeting menu, through System Events |
| Google Meet, Microsoft Teams (web) | mic, camera, hand, leave | the deckd calls browser extension, over a WebSocket on 127.0.0.1 |
| Calendar | the next day's meetings and their Meet, Zoom or Teams links | the calendar's iCalendar feed, its address kept in the Keychain |

### Claude usage

The CLAUDE USED key shows how much of Claude's five-hour and weekly limits you have used, and when each resets.
Claude Code gives those figures only to its status line command, so the deck reads them by being that command. In
`~/.claude/settings.json`, with the path to your deckd binary:

```json
"statusLine": { "type": "command", "command": "/path/to/deckd statusline" }
```

`deckd statusline` keeps the two percentages and their reset times in `~/.deckd/statusline.json` and prints nothing,
so the status line itself stays empty. Claude Code has one status line, so this replaces any you already have.

### Calls

Home has MIC and CAMERA. In a call the deck can read, they are the call's own mute and camera, so the call app shows
the change too. Outside a call, MIC is the Mac's microphone (MAC MIC ON, MAC MIC MUTED), which mutes you in any app,
including calls the deck cannot read, such as a Slack huddle; CAMERA says NO CALL and does nothing. If the Mac's
microphone is muted while the call's mic is on, the call hears nothing, so MIC says MAC MIC MUTED and a tap unmutes the
Mac.

In a call, the last key of the call row (the bottom row) names the call and how long it has run (ZOOM CALL, IN CALL
12M) and opens its page: the mic, the camera, SHARE SCREEN, the hand, LEAVE CALL (a hold) and GO TO ZOOM, with MORE in
its usual corner. In Zoom, SHARE SCREEN opens Zoom's own picker of what to show, and while you share, the same key
stops sharing. The deck cannot share in Meet or Teams, so their page has no SHARE SCREEN key; GO TO MEET brings the
call forward to share there. A `grid` without `mic` gives a call the whole call row instead: mic, camera, hand, leave
and the call.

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
on the home page says JOIN; once you are in the call, the same key opens the call's page.

## Extending deckd

A new key, page, data source or action is one file in `internal/extensions` that registers itself; a key can also
be any program that prints JSON, and a browser is two AppleScript scripts. [EXTENDING.md](EXTENDING.md) walks
through one tested example that has every part, and [ARCHITECTURE.md](ARCHITECTURE.md) shows how a change on your
Mac reaches a key and how a press reaches an action.

A fork you install on a Mac that also runs deckd needs its own plugin id: change `PluginUUID` in
`internal/bundle/bundle.go`. Two builds under one id replace each other's plugin without a word, and both keep their
state in `~/.deckd` (`stateDir` in `cmd/deckd/main.go`, `.deckd` in `internal/engine/live`). `deckd doctor` names
the build the Stream Deck app runs, by commit and SHA-256, and `~/.deckd/deckd.log` names it at each start.

## Security

See [SECURITY.md](SECURITY.md) for what deckd reads, what it can change, what it trusts and how to report a problem.

## Licence

MIT, see [LICENSE](LICENSE). Icons are from [Phosphor Icons](https://phosphoricons.com) (MIT).
