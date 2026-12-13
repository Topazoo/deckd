# Security

deckd runs on your Mac, reads what your Claude Code sessions are doing, and can run a few things for you when
you hold a key: a `gh pr merge`, an Atlantis apply, an approval of a deployment that waits for you, a command typed
into the chat that left it, leaving a call. A tap opens things, works your own call's controls, and can start an AWS
SSO sign-in or a new Claude Code session from a copied link.
This page says what it reads, what it can change, what it trusts, and how each of those is checked.

## Reporting a problem

Please report security problems privately through GitHub: open the repository's **Security** tab and choose
**Report a vulnerability**. Do not open a public issue for them. Include what you saw, the steps to see it again,
and the version (`deckd doctor` prints it on its first line).

Only the latest release is supported.

## What the deck reads

| What | Where | Why |
|---|---|---|
| Which Claude Code sessions are running | `~/.claude/sessions/<pid>.json`, the process table | the session keys |
| What each session is doing | its transcript in `~/.claude/projects` (read only, from the end) | states, questions, offered commands, links |
| Your pull requests | `gh` (your own sign-in; the deck never sees the token) | PR status and gates |
| GitHub Actions runs a chat links to | `gh api` (your own sign-in): the run, its environments waiting for review, and its review history; for an environment that waits on a review GitHub will not take from you, your permission on the repository and whether the environment lets admins past its rules | whether a run waits for your approval, or for you to start it on GitHub as an admin, and whether yours went in |
| Your browser tabs: title and address | AppleScript, only in the browsers your settings name (`browser`, `browsers`); incognito windows of Chrome and the browsers built on it are left out | the tabs page, and a link opening in the tab that already shows it |
| A call in Zoom: its Meeting menu | AppleScript through System Events, which needs Accessibility | the call keys |
| A Meet or Teams call in Safari: the call's button labels | Accessibility, only in the call's tab on show in its window, found among the tabs read above | the call keys |
| A Meet or Teams call in Chrome and other Chromium browsers | the deckd calls extension, paired on the deck ([the network](#the-network)) | the call keys |
| Slack's unread badge, the Dock badges of the apps you named, and which app is in front | `lsappinfo` | the Slack key, app keys, and whether a chat's tab is in front |
| The Mac's input volume | AppleScript's Standard Additions | the MIC key |
| Which apps take audio input | macOS's audio system (macOS 14.2 and later) | whether Granola is recording |
| When your AWS sign-in runs out | `expiresAt` in `~/.aws/sso/cache`; the token itself is never kept or logged | the sign-in key |
| Your Claude usage | the figures Claude Code gives its status line (deckd's `statusline` command keeps only the limits and a spend limit, in `~/.deckd/statusline.json`), and one field of `~/.claude.json`, `hasExtraUsageEnabled`, read again only when that file changes | the CLAUDE USED key |
| Idle time and screen lock | `ioreg` | the away face, and nothing runs while the screen is locked; while it is locked or no deckd key shows, the deck reads less: no browser, mic or call scripts, and Terminal's front tab at most once a minute |
| Pictures in SVG, BMP, TIFF or HEIC | drawn once into a PNG by macOS's `/usr/bin/sips`, which deckd runs as it runs curl, and kept in `~/.deckd/gallery`; an SVG that names another file or an address (an href, a src, a style's url() or @import), declares a document type, or holds a script or foreignObject is refused before sips sees it, so sips fetches nothing and reads no other file | keys whose pictures come in those formats |
| The time zone | where `/etc/localtime` points, after the Mac wakes | to restart deckd when you travelled, so times show in the new zone |
| The clipboard | only when you tap a launcher's key (on NEW CHAT, or one your settings put on home or a page as `launcher:<name>`), at most 2 KB, kept in memory | to see whether it holds a link the launcher takes |
| Your calendar's meetings | its iCalendar feed, whose address is in the Keychain item "deckd calendar" | the MEETINGS page and the JOIN key |
| Your gallery's and links' pictures | the https addresses and files your settings' `gallery` and links' `image` list; an https one is fetched by `curl` (https only, redirects too, at most 8 MB and 30 s) the first time it shows, and kept in `~/.deckd/gallery` | the gallery page, link keys |
| Your own icons | the SVG files in `~/.config/deckd/icons`: files only, at most 64 KB each, named with no `/`, `\` or `.`; deckd's own icons win a name both have | the keys that name them |
| Your settings | `~/.config/deckd/config.json` | everything that belongs to you |

## What the deck can change, and what guards it

Every action has one of three reaches, enforced in `internal/actions`:

- **Look** stays inside the deck: views, flashes, refreshes.
- **Go** brings something forward or puts text on your clipboard: a Terminal tab, a web page, a file, an app. It
  also works your own call's controls (mute, camera, hand, Zoom's share picker, the Mac's mic) and starts an AWS SSO
  sign-in in your browser, where the approval stays yours, or a Claude Code session in a new Terminal window. Its
  receipt is written when it can be; a Go still runs when it cannot (a full disk), unlike a Do.
- **Do** changes something outside: a merge, an apply, an approval, a script's own command, a command typed into a
  chat, leaving a call, a Granola recording, keeping the Mac awake, pairing a browser, auto-approve.

A tap can only Look or Go. A **Do** runs only from a completed hold, and these checks all apply:

1. The key must have shown the same thing for 1.5 seconds before the press, and if it changes under your finger the
   hold is cancelled. You cannot be tricked into confirming something that just appeared. Words an action leaves on a
   key (APPROVED IN THE CHAT) cover its place for a moment; a key that moves in under them, as a list closes up,
   takes no press until the words have gone and it has shown for those 1.5 seconds.
2. A hold fires once. While it runs, the key shows a turning ring and what it is doing (MERGING, APPLYING, RUNNING)
   until the result is read back.
3. Nothing runs while the screen is locked (as macOS reports it through `ioreg`), and the first press after you
   have been away only wakes the deck.
4. A receipt is written to `~/.deckd/receipts.jsonl` before the action runs. If it cannot be written, the
   action does not run.

On top of that, most kinds of Do are off until your settings turn them on; leaving a call, keeping the Mac awake,
starting a Granola recording and pairing a browser are on from the start, each still behind its hold:

| Do | Off until | Extra checks |
|---|---|---|
| merge | `"gates": ["merge"]` | the gate check below; the head commit must still be the one the key showed (`--match-head-commit`); `--admin` and `--auto` are never run from a key |
| apply | `"gates": ["apply"]` | the gate check below; project, folder and workspace names are checked before they go into the comment |
| approve a deployment | `"gates": ["deploy"]` | read again when the hold completes: the run is still at the commit the key showed, the environment still waits for review, and GitHub says you may approve it (`current_user_can_approve`); a key drawn from a read of GitHub more than 3 minutes old does not approve; the deck must know your GitHub login. It goes in as the API call the deck built (`gh api` to the run's `pending_deployments`, with that one environment's id), typed into the chat that linked the run only under the run-in-chat checks, never a line from the chat; APPROVED only once the run's review history shows your approval. A run you may only start on GitHub's page as an admin (you started it, and the environment prevents self-review) is never approved from the deck: its key opens the run |
| leave a call | on from the start | only the call's own leave button (Leave call, Leave), never one that ends the call for everyone |
| keep the Mac awake | on from the start | `caffeinate` for the hours the key says; a tap on KEEP AWAKE stops it |
| start a Granola recording | on from the start | Granola's own `granola://` link |
| pair a browser | on from the start | the six digits on the extension's page must match the deck's key ([the network](#the-network)) |
| auto-approve | `autoApprove` in your settings (the colleagues and organisations), then a hold on the deck | approves only a colleague's open, ready pull request in a named organisation that nobody has approved, at a commit you have not approved, whose review bot's latest verdict says approve and came after that commit; pinned to the checked commit and read back; it turns itself off after the hours set, and after 10 approvals in one turn-on |
| script hold | a `hold` command in your settings | the command comes from your settings only, never from what the script prints |
| run in chat | `"gates": ["run"]` | read again before typing: the chat still offers that exact command; Claude Code reports it idle, or reports shell with no turn open and none of the chat's `!` commands still running (only background tasks), and it is 2.1.333 or later; one line of at most 1,500 bytes with no control characters, line separators or broken UTF-8; no `~/.claude/keybindings.json`; the chat's process is in the foreground of its tab and not stopped. A merge or an apply a chat asked for, or a chain of them joined with `&&`, goes in only after the gate check below passes for every step, and as the commands the deck built and checked (each pinned to its head with `--match-head-commit`, every word quoted for the shell), never the chat's own line |

The gate check runs again on a fresh read of the PR when the hold completes, and refuses with the first thing to
fix: merged or closed, not your PR (or an author you list in `trustedAuthors`), a newer push than the key showed, a
draft, a conflict, checks failing, missing or still running, no approving review, the review bot's verdict when you
name one, behind its base, blocked, or PR data older than 30 seconds.

Three taps start something outside the deck, each with its own check: an AWS sign-in needs an SSO session in your
settings or `~/.aws/config`, and only opens your browser, where the approval stays yours; a launcher's key with a
pattern starts a Claude Code session from the link on your clipboard, which must match the launcher's pattern and hold
only letters, digits and `./_?=&%:+~#-`; and a launcher's key with no pattern starts one with the prompt your settings
give it as it is, refused if that prompt asks for a link.

Commands run without a shell, by absolute path, with checked arguments. The one exception is starting a chat, which types a
line into a new Terminal window: its folder and prompt are single-quoted, and the tests prove the line reaches
`claude` unchanged in sh, zsh and bash, and through AppleScript, with folder names and prompts full of quotes,
`$(...)`, backticks and semicolons.

A hold that runs a command in its chat types into that chat's own Terminal tab, found by its tty: ctrl+s, which
puts aside anything typed at the prompt; backspace, which leaves a shell mode left on; then `! ` and the command as one
bracketed paste, and Return. Claude Code runs it as if you had pasted it, in the chat's shell, and the chat sees the
result. The command can hold no control characters, so it cannot end the paste early or press other keys, and it
reaches `osascript` as an argument, never inside the script's text. The check that the chat's process is in the
foreground of its tab matters: a Claude Code put in the background with ctrl+z leaves its shell at the prompt, and the
shell would run the line itself.

Apart from your presses, the deck asks one thing of the Stream Deck app on its own: when a 5 x 3 Stream Deck shows
none of its keys 30 seconds after it connects, deckd asks the app, once each time deckd starts, to show deckd's own
profile. The app asks you before it installs that profile the first time, and a profile you pick after that stays.

## What the deck does not trust

Transcripts hold text from anywhere: web pages Claude read, tool output, other people's PR titles. The deck treats
all of it as untrusted.

- **Text on keys.** Control characters, zero-width characters, text-direction overrides and tag characters are
  removed before drawing, so text cannot hide or reorder what a key says. Long text is cut before it is measured.
- **File paths.** A tap shows a file and never runs one. Documents and pictures open in their usual app; code and
  data open as text; anything else (apps, `.command` and `.terminal` files, scripts, folders) is only shown in
  Finder. A symlink is judged by the file it points to.
- **Links.** Only `http` and `https` links open, in your browser.
- **Offered commands.** A `gh pr merge` or `atlantis apply` that Claude offers becomes a gate only after every flag
  and argument is checked. The command that runs is rebuilt from those checked parts, never copied from the text.
  The deck never runs any other command a chat leaves you itself: COMMANDS lists it, and a tap copies it with `! ` in
  front and brings its chat forward, where you read it and press Return yourself. With `run` in `gates`, a hold types
  it into that chat instead, and the chat runs it (above).
- **Session ids.** An id that could name a path outside `~/.claude/projects` is refused.
- **Script output** is JSON with a fixed set of fields, cut off at 64 KB while it is read, with a 10 second limit.
- **Extensions** ([docs/protocol.md](docs/protocol.md)) are programs you name in your settings, so they run as you, as
  script keys do. What one sends is checked all the same: a line over 1 MiB, or one deckd cannot read, is dropped,
  and after 100 such lines deckd stops it. Its keys can name only its own actions and deckd's open (https links only),
  copy and page; any other action, such as a merge, is taken off the key. Its actions run only after deckd's checks:
  one that changes something only from a completed hold, with the receipt first, whatever the extension says. deckd
  never sends it a command to run. It starts in its own process group, and when deckd has to stop it, it stops the
  group, so what it started stops too. What it prints on standard error is logged, 20 lines a minute, with control
  characters replaced.
- **A crash in reading or drawing** costs that one piece and the deck carries on: a transcript line that breaks the
  reader is skipped, a key that fails to draw goes blank, and a layout that fails keeps the last frame. The log
  records where it happened, never the text that caused it.

## Your settings file

The settings name commands the deck runs, so the deck ignores the file, and runs with everything off, when the file
or its folder can be written by another user or belongs to someone else. `deckd doctor` says so and how to fix it.

## The network

The deck itself opens three kinds of connection, all on 127.0.0.1: its link to the Stream Deck app, the calls
browser extension's link (port 47391), and the preview page when you run `deckd preview`. It sends nothing anywhere else: no telemetry, no update checks. GitHub and AWS are
reached only by the `gh` and `aws` programs you already use. The calendar feed is read by `curl`, https only, every
five minutes. Its address works like a password, so it stays in the Keychain: deckd hands it to `curl` on its
standard input, never on a command line (which other programs can read), and never writes it to the settings, the
log or the receipts. Your gallery's https pictures are fetched by `curl` too, once each, only from the addresses your
settings list. A test (`app/boundary_test.go`) fails if any
other package can reach the network, even through what it imports.

The calls bridge (package `bridge`) listens on 127.0.0.1 only and takes a WebSocket only from the deckd calls
extension: its Origin must be `chrome-extension://` and one of the extension's two ids, `mfmmeepamehpdbhebaonjpgcnfgmabmf`
for the copy deckd writes to its folder (an id fixed by the public key in that copy's manifest) or
`fkkacheaknlijmbenbdadndfkdhdgodn` for the Chrome Web Store's copy. A browser sets the Origin itself, so no web page can connect. A program that is not a
browser can send any Origin, so each browser also pairs, once, with a hold on the deck. The extension's pairing page
and deckd trade P-256 public keys; both work out six digits from the shared secret and the four values traded, the
page shows them and a deck key shows them in amber, and only a hold on that key, when the two match, makes deckd keep
the 32-byte key both derived (in `~/.deckd/pairings.json`, mode 0600, one per browser; `deckd unpair` lists and
forgets them). A program that asked at the same moment would show other digits; one browser waits at a time, for two
minutes at most, and a pairing nobody held makes the next wait 10 seconds. On each connection deckd proves it holds
that browser's key first (an HMAC-SHA256 of both sides' fresh nonces), and only then does the extension prove the
same, report the call or take a press; the key never crosses the connection after pairing, and the extension keeps it
in its own storage, which web pages cannot read. Copies of the extension from before pairing on the deck read a key
file, `~/.deckd/browser-extension/pairing.json`, which deckd still takes while it is there and `deckd install` no
longer writes. With neither, the bridge does not listen at all, and a dry-run `deckd preview` never takes the port. Each message is at most 4 KB,
each connection at most 20 messages a second and at most four connections at once; a report is taken only when every
field is one of the fixed values (a Meet or Teams address, on or off, up or down). Through it the deck can only press
mic, camera, hand or leave in the call tab; leave needs a hold, and in Meet it chooses "just leave", never "end the
call for everyone". The extension asks for one browser permission, storage (for its key), and runs only on Meet and
Teams pages.

The preview page (`deckd preview`) listens on 127.0.0.1 only, refuses any request addressed to another host name,
and needs a token made fresh for each run. A press must come from the page itself, so another web page cannot press
keys. Presses there are dry runs unless you start it with `-live`.

## Files the deck writes

All in `~/.deckd` (folder mode 0700, files 0600): `spots.json` (which key each session has), `receipts.jsonl`
(every Go and Do action, before and after; started again at 16 MB, keeping three older files), `deckd.log` (started
again at 4 MB, keeping one older file), `pairings.json` (each paired browser's key), `browser-extension` (the calls
extension's files, written by `deckd install`; an older install's key file stays there until you delete it),
`gallery` (https pictures keys show, fetched once; one not used for 30 days is deleted as deckd starts) and
`extensions/<name>` (an extension's animation frames and large pictures, written by the Python and TypeScript
libraries; one not used for 7 days is deleted as the extension starts).

## What this does not protect against

- **Another program running as you.** It can already do anything you can, including running `gh` itself and reading
  `~/.deckd/pairings.json` or a browser's extension storage. With a key, one that takes port 47391 before deckd starts
  could hear the call's address and mute state from that browser's extension and press its buttons. Programs running
  as another user on the Mac, and apps in Apple's sandbox, cannot read the keys, so the extension tells them nothing.
- **A `gh` or `aws` that is not what it claims to be.** The deck runs the ones it finds in `/opt/homebrew/bin`,
  `/usr/local/bin` or your `PATH`.
- **What you run yourself.** A merge you hold is still your merge, and a page you open is still a web page.
- **What an extension's own code does.** deckd decides when its actions run, not what they do once they run: an
  extension, like a script key, can do whatever you can. macOS also treats the programs deckd starts as the Stream
  Deck app's, so an extension or a script key has the permissions you gave that app (Accessibility, and Automation
  for each app you allowed). Run only extensions you trust.

## How this is checked

- Unit tests for each guard above, and fuzz tests for the renderer, the settings file, link matching and the Stream
  Deck app's messages.
- On every push and pull request: `go vet`, the tests with the race detector, staticcheck, govulncheck and gosec
  (`.github/workflows/ci.yml`), CodeQL, and OpenSSF Scorecard. Every action in those workflows is pinned to a commit,
  and their token is read-only.
- Each place gosec flags that was reviewed and judged safe carries a `#nosec` note saying why.
- `go.mod` names the Go release builds must use, so a build never picks up a standard library with known
  vulnerabilities.
