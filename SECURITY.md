# Security

deckd runs as your macOS user. Its plugin can read local development activity, show it on a physical
device, control apps and run commands. The [Console](docs/console.md) adds local readers and includes
[Easel](docs/easel.md). You can also enable Easel independently. Read [extension trust](#extension-trust)
before adding code, even if you only intend to try it in a preview.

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
| Your pull requests | `gh` using your GitHub sign-in | PR status and gates. Console also searches for authored PRs and direct review requests. |
| GitHub Actions runs a chat links to | `gh api` (your own sign-in): the run, its environments waiting for review, and its review history; for an environment that waits on a review GitHub will not take from you, your permission on the repository and whether the environment lets admins past its rules | whether a run waits for your approval, or for you to start it on GitHub as an admin, and whether yours went in |
| Your browser tabs: title and address | AppleScript, only in the browsers your settings name (`browser`, `browsers`); incognito windows of Chrome and the browsers built on it are left out | the tabs page, and a link opening in the tab that already shows it |
| A call in Zoom: its Meeting menu | AppleScript through System Events, which needs Accessibility | the call keys |
| A Meet or Teams call in Safari: the call's button labels | Accessibility, only in the call's tab on show in its window, found among the tabs read above | the call keys |
| A Meet or Teams call in Chrome and other Chromium browsers | the deckd calls extension, paired on the deck ([the network](#the-network)) | the call keys |
| Slack's unread badge, the Dock badges of the apps you named, and which app is in front | `lsappinfo` | the Slack key, app keys, and whether a chat's tab is in front |
| The Mac's audio controls | AppleScript for the classic input control, Core Audio for Console device and mute or level information | Mac mic and audio controls. Call-app mute and Mac input mute are separate. |
| Which apps take audio input | macOS's audio system (macOS 14.2 and later) | whether Granola is recording |
| When your AWS sign-in runs out | `expiresAt` in `~/.aws/sso/cache`; the token itself is never kept or logged | the sign-in key |
| Your Claude usage | the figures Claude Code gives its status line (deckd's `statusline` command keeps only the limits and a spend limit, in `~/.deckd/statusline.json`), and one field of `~/.claude.json`, `hasExtraUsageEnabled`, read again only when that file changes | the CLAUDE USED key |
| Idle time and screen lock | `ioreg` | Wake behavior, press handling and reduced polling. Background processes can continue while locked. |
| Pictures in SVG, BMP, TIFF or HEIC | drawn once into a PNG by macOS's `/usr/bin/sips`, which deckd runs as it runs curl, and kept in `~/.deckd/gallery`; an SVG that names another file or an address (an href, a src, a style's url() or @import), declares a document type, or holds a script or foreignObject is rejected by the input checks before conversion | keys whose pictures come in those formats |
| The time zone | where `/etc/localtime` points, after the Mac wakes | to restart deckd when you travelled, so times show in the new zone |
| The clipboard | only when you tap a launcher's key (on NEW CHAT, or one your settings put on home or a page as `launcher:<name>`), at most 2 KB, kept in memory | to see whether it holds a link the launcher takes |
| Your calendar's meetings | its iCalendar feed, whose address is in the Keychain item "deckd calendar" | the MEETINGS page and the JOIN key |
| Your gallery's and links' pictures | the https addresses and files your settings' `gallery` and links' `image` list; an https one is fetched by `curl` (https only, redirects too, at most 8 MB and 30 s) the first time it shows, and kept in `~/.deckd/gallery` | the gallery page, link keys |
| Your own icons | the SVG files in `~/.config/deckd/icons`: files only, at most 64 KB each, named with no `/`, `\` or `.`; deckd's own icons win a name both have | the keys that name them |
| Your settings | `~/.config/deckd/config.json` or the path selected by `DECKD_CONFIG` | Layout, integrations and executable commands |

### Console data and controls

- **Codex.** Console defaults to reading recent threads and usage from `CODEX_HOME` or `~/.codex`.
  The read-only `state_5.sqlite` query selects up to six eligible editor threads with their IDs, timestamps,
  names and project directory basenames. The separate usage reader scans recent session rollout files for
  timestamps and numeric limits. Those files can contain conversations. Set `"codexRecent": false` and
  `"codexUsage": false` to disable these readers independently. The waiting count comes from Claude Code.
- **Docker Desktop.** The Docker CLI lists containers through the local Docker Desktop socket. The reader
  uses IDs, names, state, status and ports. The Debug macro copies a logs command for you to inspect and
  run separately. It does not collect container logs.
- **Slack.** With a configured team and a `consoleslack` key, the app can read matching workspace sidebar
  row labels and IDs through Accessibility. The sidebar reader targets the outline, excluding the message
  list and editor. The page can also use Slack links from sessions and tabs.
- **Diagnostics.** Console summarizes failures from deckd's own `receipts.jsonl` and `deckd.log`.
- **Meetings.** Decision and Action create elapsed-time markers in memory. A completed review expires after
  an hour, when replaced by a new session or on restart. Copied recaps and prompts go to the system clipboard.
  Granola handles recording when requested. Its audio input activity alone cannot confirm a transcript.
- **Spectrum.** Holding Start on the physical Spectrum page can request microphone permission and open the
  default input. The monitor analyzes audio in memory and displays levels. It does not write an audio file.
  Leaving the page, detecting a call or locking the screen stops monitoring. The local mirror can show levels.

### Easel data and controls

The optional prompt hook extracts the event and session ID from the host's input. It uses a shortened hash of
the provider and session ID for board continuity. Its status request omits prompt text. The separate MCP client
can submit text, geometry, measurements and navigation targets. Chat clients may retain tool arguments,
previews and results, including selected node paths. Only send content suitable for display. Validation
rejects some sensitive strings but cannot identify all secrets or personal data.

The plugin checks the drawing schema and limits each socket message to 32 KiB. Board taps navigate. A
drawing cannot register shell commands or authorize an action. In Auto mode eligible drawings can appear on
Home. Manual keeps incoming boards in the library. Off stops incoming drawings and local metric subscriptions.
A detected call takes priority. The in-memory library holds up to six boards, which expire 30 minutes after
their last material change, including pinned boards. Dismissing a drawing leaves it in the library.

An extension or chat can propose a CloudWatch query. Review the profile, region, metric, statistic and
dimensions on the deck. A separate one-second **Start read** hold enables that query for up to 15 minutes.
The profile must be among the SSO profiles on the AWS page. The plugin runs the AWS CLI's
`cloudwatch get-metric-statistics` once per minute for a 20-minute window, with up to three active
subscriptions. The CLI receives the query as command arguments. A changed query needs fresh approval.
The Easel MCP interface does not return the locally polled series to the chat. A client with its own AWS
access operates independently of these controls.

## What the deck can change, and what guards it

For actions dispatched through `internal/actions`, the handler declares one of three effects.
The device runtime handles navigation, Spectrum and Easel directly, outside this receipt path.

- **Look** handles views, status and refreshes within the deck.
- **Go** can focus an app, open a link, copy text, operate meeting controls, adjust audio, start an AWS
  sign-in or launch a Claude Code session. A failed start receipt does not block a Go action.
- **Do** covers operations such as merging a PR, applying a plan, running a script, leaving a call,
  starting a Granola recording, browser pairing and enabling auto-approval.

For registered actions, only **Look** and **Go** can run on a tap. **Do** requires a completed hold.
The following checks apply to device presses dispatched as Do.

1. The target identity must remain stable for 1.5 seconds before the press. A change to the target
   cancels a pending hold. Changes to the displayed text alone may preserve the same identity.
2. A hold fires once. A running action can show a progress indicator until its result arrives.
3. The runtime blocks device actions while it detects a locked screen. The first press after the
   away screen wakes the deck. Previously started work and armed automations can continue.
4. A receipt is written to `~/.deckd/receipts.jsonl` before the action runs. If it cannot be written, the
   action does not run.

The settings and checks below apply in addition to the hold.

| Do | Off until | Extra checks |
|---|---|---|
| merge | `"gates": ["merge"]` | the gate check below; the head commit must still be the one the key showed (`--match-head-commit`); `--admin` and `--auto` are never run from a key |
| apply | `"gates": ["apply"]` | the gate check below; project, folder and workspace names are checked before they go into the comment |
| approve a deployment | `"gates": ["deploy"]` | read again when the hold completes: the run is still at the commit the key showed, the environment still waits for review, and GitHub says you may approve it (`current_user_can_approve`); a key drawn from a read of GitHub more than 3 minutes old does not approve; the deck must know your GitHub login. It goes in as the API call the deck built (`gh api` to the run's `pending_deployments`, with that one environment's id), typed into the chat that linked the run only under the run-in-chat checks, never a line from the chat; APPROVED only once the run's review history shows your approval. A run you may only start on GitHub's page as an admin (you started it, and the environment prevents self-review) is never approved from the deck: its key opens the run |
| leave a call | on from the start | only the call's own leave button (Leave call, Leave), never one that ends the call for everyone |
| keep the Mac awake | on from the start | Hold to start `caffeinate` for the hours shown. Hold again to stop it. |
| start a Granola recording | on from the start | Granola's own `granola://` link |
| pair a browser | on from the start | the six digits on the extension's page must match the deck's key ([the network](#the-network)) |
| auto-approve | `autoApprove` in your settings (the colleagues and organisations), then a hold on the deck | approves only a colleague's open, ready pull request in a named organisation that nobody has approved, at a commit you have not approved, whose review bot's latest verdict says approve and came after that commit; pinned to the checked commit and read back; it turns itself off after the hours set, and after 10 approvals in one turn-on |
| Console macro | Console enabled and a target selected | rechecks the target before dispatch. A macro may copy text, open an app or start a timer. It does not submit the copied prompt or run a copied command. |
| script hold | a `hold` command in your settings | the command comes from your settings only, never from what the script prints |
| run in chat | `"gates": ["run"]` | read again before typing: the chat still offers that exact command; Claude Code reports it idle, or reports shell with no turn open and none of the chat's `!` commands still running (only background tasks), and it is 2.1.333 or later; one line of at most 1,500 bytes with no control characters, line separators or broken UTF-8; no `~/.claude/keybindings.json`; the chat's process is in the foreground of its tab and not stopped. A merge or an apply a chat asked for, or a chain of them joined with `&&`, goes in only after the gate check below passes for every step, and as the commands the deck built and checked (each pinned to its head with `--match-head-commit`, every word quoted for the shell), never the chat's own line |

The gate check runs again on a fresh read of the PR when the hold completes, and refuses with the first thing to
fix: merged or closed, not your PR (or an author you list in `trustedAuthors`), a newer push than the key showed, a
draft, a conflict, checks failing, missing or still running, no approving review, the review bot's verdict when you
name one, behind its base, blocked, or PR data older than 30 seconds.

Some tap actions can start external work. For example, an AWS sign-in needs an SSO session in your
settings or `~/.aws/config`, and only opens your browser, where the approval stays yours; a launcher's key with a
pattern starts a Claude Code session from the link on your clipboard, which must match the launcher's pattern and hold
only letters, digits and `./_?=&%:+~#-`; and a launcher's key with no pattern starts one with the prompt your settings
give it as it is, refused if that prompt asks for a link.

Built-in program invocations generally pass an argument list directly. Starting a Claude Code session
types a line into a new Terminal window. The folder and prompt are single-quoted for the shell.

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
  filtered before drawing. Long text can be truncated. Verify the target before acting.
- **File paths.** The built-in file action opens recognized documents and pictures in their usual app and
  selected code and data formats as text. Other types are revealed in Finder. The target of a symlink
  determines how it opens. Opening a document still exposes it to the receiving app.
- **Links.** Web links extracted from transcripts use HTTP or HTTPS. Built-in app integrations may use app-specific links.
- **Offered commands.** A `gh pr merge` or `atlantis apply` that Claude offers becomes a gate only after every flag
  and argument is checked. The command that runs is rebuilt from those checked parts, never copied from the text.
  The deck never runs any other command a chat leaves you itself: COMMANDS lists it, and a tap copies it with `! ` in
  front and brings its chat forward, where you read it and press Return yourself. With `run` in `gates`, a hold types
  it into that chat instead, and the chat runs it (above).
- **Session ids.** An id that could name a path outside `~/.claude/projects` is refused.
- **Script output** is JSON with a fixed set of fields, cut off at 64 KB while it is read, with a 10 second limit.
- **Error handling.** The runtime catches panics around individual readers, rendering and layout. A failed
  layout can keep the last frame on screen. Diagnostics can include text, including words that overflow a key.

## Extension trust

Treat a configured program as code you are willing to run under your account. Go packages run in the
plugin. Hosted extensions and script keys are separate processes. An extension inherits the plugin's
environment and can access local files, launch programs and make network requests. Check the commands,
their dependencies and the permissions granted to the Stream Deck app. Starting an extension, polling
a script or rendering a key can run code before you press anything.

The [extension protocol](docs/protocol.md) restricts what an extension can ask **deckd** to dispatch.
The host validates declared actions and their effects. It requires a completed hold and a start receipt
for `do`. It cannot enforce what third-party code does inside its own process or callback, including an
action declared as `go`. A dry-run preview still starts data sources and extensions.

Hosted extensions can subscribe to state, including chat details, commands, tab titles and URLs, meeting
details and the call address. Check subscriptions before installing. The host limits incoming JSON-RPC
lines to 1 MiB, stops an extension after 100 unusable lines and can log up to 20 lines of its standard
error per minute. Keep secrets out of both key text and diagnostics.

## Your settings file

The loader checks ownership and group or other write bits on the resolved settings file and its parent
directory. An unsafe file falls back to the default configuration. Defaults still read local data.
Use `deckd doctor` to check the configuration.

## The network

The Stream Deck app connection, the calls bridge and the browser preview use IPv4 loopback
(`127.0.0.1`). Easel uses a separate local Unix socket. The [import test](app/boundary_test.go)
restricts dependencies on selected Go networking packages within this module. It does not constrain a
child process, a custom build, a browser or an app you open.

### External services

The plugin invokes `gh` for GitHub and `aws` for AWS, including approved CloudWatch reads. Those
programs use your local accounts. The Docker reader targets Docker Desktop's local socket. The
calendar reader passes its HTTPS feed address from the macOS Keychain to `curl` on standard input.
Treat the feed URL as a password. Picture loading can also fetch HTTPS images with `curl`, including
images supplied by extensions. Opening a link or running a configured program can contact other services.

### Easel clients

The plugin listens at `~/.deckd/easel.sock` when Console or Easel is enabled. It checks that the
containing directory has no group or other access and sets the socket mode to 0600. Clients share
the macOS user account. Provider and extension names separate board IDs for convenience. Another
process running as you can use the socket and supply a name. Treat board content as untrusted.
The plugin checks the request before accepting a board. The chat application's own service and data
retention policies apply independently.

### Meet and Teams browser extension

The calls bridge accepts WebSockets at `127.0.0.1:47391/meet`. It checks the browser Origin against
the two Chromium extension IDs in [the bridge source](internal/bridge/bridge.go). A native program
can supply an Origin itself, so the bridge also checks a shared secret.

During pairing, the browser and plugin exchange P-256 public keys and nonces. They derive a six-digit
code and a 32-byte key. **Compare both codes before holding the pairing key.** The browser stores its
key in extension-local storage and the Mac stores its copy in `~/.deckd/pairings.json`. Run
`deckd unpair` to list or remove pairings. The plugin can still accept the legacy
`~/.deckd/browser-extension/pairing.json` key if present. It no longer creates that key.

Each connection uses fresh nonces and HMAC-SHA256 proofs. The browser verifies the plugin's proof
before it reports call data. The bridge limits messages to 4 KiB and connections to 20 messages per
second each, with at most four connections. Current browser controls target a session and page.
The worker checks the previous state for mic, camera, hand and sharing controls. It can also focus
a tab or leave a call. The browser handles the sharing selection. See [the extension privacy
policy](docs/privacy.md) for the fields transmitted, including the page origin and path.

### Browser preview

`deckd preview` checks the request host, uses a fresh token and checks the origin of presses.
Keep the preview URL private. The default preview reads real local data and starts configured
programs even though dispatched actions run in dry-run mode. `-live-extensions` enables extension
callbacks, including Go handlers. `-live` enables live actions and the calls bridge. The preview
does not own the device's Easel socket, microphone monitor or background approval worker.

## Files the deck writes

The default settings file is `~/.config/deckd/config.json`. On a fresh installation
`deckd install -console -yes` can create that file. Existing settings are preserved. Installation
also writes the plugin and profile under the Stream Deck app's Plugins folder.

The signed Mac package installs the plugin and browser extension for the current user. It runs no
installer scripts and does not grant access to meetings or chat clients. On the first plugin launch,
the packaged launcher can seed the same Console preset. It leaves existing settings in place and writes
`~/.config/deckd/.console-initialized` to remember the choice. Existing overrides and unsafe directories
skip first-run setup. The package installs no global command. See [installation](README.md#mac-installer).

Treat the following local state under `~/.deckd` as private.

| File or directory | What may be present |
| --- | --- |
| `spots.json` | Session IDs, positions, seen and deferred states, landscape, Home layout and Easel mode |
| `receipts.jsonl` | Action labels, session IDs, command arguments, target paths or URLs, checks and first lines of output. Rotation at 16 MiB keeps three older files. |
| `deckd.log` | Diagnostics, including extension stderr and text that did not fit on a key. Rotation at 4 MiB keeps one older file. |
| `deck.png` | Last-frame mirror, potentially including private chat, meeting or project details. The runtime omits images from Easel pages marked private. |
| `statusline.json`, `awake.json`, `automations.json` | Usage data, keep-awake state and auto-approval state, including approvals in the current run |
| `mic.json`, `mic-*.json` | Saved input gains for restoring volume |
| `handover.json` | Device IDs for preserving profile choices during a plugin restart. Read and removed on handover. |
| `pairings.json`, `browser-extension/` | Browser names, pairing dates, IDs and shared keys in the pairing store, plus installed browser extension files and any legacy key |
| `gallery/`, `extensions/<name>/` | Cached pictures and extension assets. Gallery cleanup targets pictures unused for 30 days. The scripting libraries can cache frames and large pictures. |

An expired board or a cleared library does not remove copies made outside the plugin. The physical keys,
Stream Deck editor, chat client, screenshots, exported frames and clipboard may show private information.
Review logs, receipts, `deckd snap` output and images before sharing them.

## What this does not protect against

- **Another program running as you.** It may read pairing files or extension storage and interact with
  the local services. A program with the pairing key could impersonate the plugin to the browser.
- **Untrusted executables and extensions.** Check programs on your path and code you install. An
  extension may benefit from the Stream Deck app's Accessibility or Automation permissions.
- **Actions you authorize.** Review the target, account and proposed action before holding a key.
  Check copied commands before running them and review content before sending it to another application.

## How this is checked

[CI](.github/workflows/ci.yml) runs on pushes to main and on pull requests. It includes tests with the
race detector, vet, static analysis and vulnerability checks. [CodeQL](.github/workflows/codeql.yml)
and [OpenSSF Scorecard](.github/workflows/scorecard.yml) have separate triggers and job permissions.
The CI workflow requests read access to repository contents. Analysis jobs request additional permissions
to publish results. See [go.mod](go.mod) for the project's Go toolchain declaration.
