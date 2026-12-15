# deckd

[Try the interactive demo](https://topazoo.github.io/deckd/) · [Install on macOS](#install) · [Connect Claude Code or Codex](docs/easel.md#local-client-configuration) · [Build a key](sdk/README.md)

deckd turns a 15-key Elgato Stream Deck MK.2 into a live dashboard on a Mac. Tap a waiting Claude Code
session to see what it needs. If the session left you a pull request, review its checks and hold to
merge when the [merge gate](docs/commands.md) is enabled.

![Console Home with five waiting chats, usage for two providers and live app counts](docs/media/console-home.png)

The [Console layout](docs/console.md) shown here uses sample data. Actual readings depend on your
connected tools and permissions. Waiting counts Claude Code sessions. The Codex key shows recent
threads. Weekly usage displays the two providers separately.

- **Draw on the keys.** Claude Code, Codex and your own programs can update [diagrams](docs/easel.md)
  as you work. Tap a step to explore a prepared detail. A detected call takes priority.
- **Control a meeting.** Zoom and supported browser calls in Meet and Teams use the same camera and
  mic positions. The Mac input has a separate control during a call. Check [setup and permissions](docs/console.md#one-meeting-page).
- **Open the right work.** Use [macros](docs/console.md#macros) to open failing checks with a prompt
  ready to paste or to copy the logs command for a specific Docker container. Nothing submits the prompt for you.
- **Make a layout.** Use [Python](sdk/python/README.md), [JavaScript or TypeScript](sdk/typescript/README.md),
  [Go](EXTENDING.md) or [JSON-RPC](docs/protocol.md). A changing value can drive a dial, a progress ring or
  bars across multiple buttons. deckd renders motion at up to 60 frames per second by default.

## What you see

The remaining walkthrough shows **classic Home** with [sample data](#see-it-without-a-device).
Use the [Console guide](docs/console.md) for the layout with Waiting, Macros and Tools.

![Classic Home with three chat keys, pull requests, AWS and app controls](docs/media/home.png)

### Home

The top row is your chats, the ones that need you first. Each names the chat and says what it waits for, and for how
long: RELEASE 4.2 linked a deployment that waits for your approval (PROD is the environment it deploys to), DOCS
REFRESH finished and waits for your next prompt, LEDGER EXPORT left you a merge. Then ALL CHATS (every open chat; one is working) and NEW CHAT, which starts a
chat in a folder you pick.

The middle row counts what waits: AWS (signed in, and a page of your roles), COMMANDS TO RUN (what chats left you to
run), PLANS TO APPLY (Terraform plans that [Atlantis](https://www.runatlantis.io) made on your pull requests, with
Atlantis on), PRS TO MERGE (one of your two open pull requests is ready) and CLAUDE USED (how much of Claude's
five-hour and weekly usage limits you have used; EXTRA USAGE ON once one is used up while extra usage is on, and the
dollars left when a Claude apps gateway sets you a spend limit). A count of zero is dim; its › says whether it still
opens a page.

The bottom row is your desk: SLACK (three messages for you), CHROME (four tabs), the Mac's microphone, the camera, and
MORE for everything else.

| You see | It means |
| --- | --- |
| amber fill | it needs you: a question, a command, a merge, your turn |
| red fill | it stopped, and a press fixes it: a chat stopped by an API error or a usage limit |
| red words, no fill | worth knowing, nothing to press (3 FAILING) |
| amber words, no fill | close to a limit, nothing to press yet |
| blue words | working |
| green words | done, or passing |
| grey | nothing for you now |
| black, no box | a label, not a button |
| › in the corner | a tap opens a page of keys on the deck |
| ↗ in the corner | a tap opens something on the Mac: the chat's Terminal tab, a web page |

### Chats

![ALL CHATS: a chat in each state, from a question waiting on you to one that sits idle](docs/media/chats.png)

ALL CHATS lists every open chat in the same colours: AUTH REFACTOR asks you a question, DATA MIGRATION stopped on an
API error, SEARCH INDEX is working, BILLING API is idle. A tap brings the chat's Terminal tab forward; a chat that left
you one merge opens its pull request instead (the › on LEDGER EXPORT). The corner key opens the chats you closed in
the last 14 days, where a press reopens one in a new Terminal window; this day has none.

### Commands

![COMMANDS: an approval a release waits for, and a merge a chat asked for](docs/media/commands.png)

COMMANDS lists what chats left you: here an approval the release waits for, and a merge. A tap copies a command and
brings its chat forward, to paste it there (the ↗); on an approval it opens the run on GitHub instead. A hold runs it in
its chat once the deck has checked it ([below](#commands-a-chat-leaves-you)).

### A pull request

![A pull request's page: its checks, its review, and the key that merges it on a hold](docs/media/pr.png)

A pull request's page: its title, GitHub and the chat it came from, its checks, its review and its branch, and the key
that merges it on a hold. CHECKS opens them on GitHub; REVIEW and BRANCH only say how they stand (BRANCH says BEHIND
MAIN once the base branch has moved on). While anything is not ready, the merge key says what (NEEDS A REVIEW, for
one) and merges nothing.

### A call

![A Zoom call's page: mic, camera, sharing the screen, the hand, leaving on a hold, and the call's window](docs/media/call.png)

In a call in Zoom, or in Google Meet or Microsoft Teams in the browser, MIC and CAMERA are the call's own, and the
call's page has sharing the screen (in Zoom), the hand, leaving (a hold) and the call's window. In Chrome, Dia and
other Chromium browsers the calls extension reads the call; in Safari, which runs extensions only from an app built
with Xcode, the deck reads the call's own buttons through Accessibility instead, while its tab is the one on show in
its window. For that, name Safari in `browser` or `browsers`: the deck finds the call's tab among the tabs it reads.

With [Granola](https://www.granola.ai) on the Mac, the call's key also says RECORDING or NOT RECORDING, and the call's
page has RECORD IN GRANOLA: a one-second hold starts a Granola note that records. The same key is on MORE, and
`granola` in the grid puts it on home, for a recording outside a call. While Granola records, the key says how long,
and a tap brings Granola forward.

### A new deck

![Home with no tools turned on: chats, commands, pull requests, Claude usage, the mic and the camera](docs/media/starter.png)

With no settings at all, home shows your chats, COMMANDS TO RUN, PRS TO MERGE, CLAUDE USED, MIC, CAMERA and MORE.
Tools not every developer uses (Atlantis, AWS, Slack, a browser's tabs, docs and team sites) stay off until your
settings turn them on.

## Tap and hold

- A **tap** shows something, opens something or brings a window forward. It also works your own call (mute,
  camera, hand, Zoom's share picker, the Mac's mic) and starts an AWS sign-in in your browser or a new chat.
- Anything that changes something outside your Mac (merge, apply, approve, leave a call) needs a **hold**; letting go
  early cancels. Every action is written to a log you can open from the deck.
- A key whose content just changed ignores presses for a moment, so a press meant for the old content never acts on
  the new one.
- The deck never sends messages or posts anything on its own, with one exception you turn on with a hold:
  auto-approve approves a colleague's pull requests in your name for the hours you set ([SECURITY.md](SECURITY.md)).

Merging a pull request: PRS TO MERGE, the pull request, then a hold on its merge key. The bar fills while you hold, the
merge goes into the chat that asked for it, and the page goes back to the list once GitHub says it merged.

![Merging a pull request: PRS TO MERGE, the pull request, a hold on its merge key, MERGED IN THE CHAT, back to the list](docs/media/merge.gif)

Approving a deployment a chat linked to: COMMANDS, then a hold on its APPROVE key. The approved run leaves COMMANDS;
its words stay in place for a moment, and the next command moves up when they go.

![Approving a release a chat linked to: COMMANDS, a hold on the approval, APPROVED IN THE CHAT](docs/media/approve.gif)

A hold the deck refuses: this merge waits for a review, so the key turns red, says why, and nothing runs. A quick tap
still copies the command.

![A hold the deck refuses: the merge waits for a review, so the key says why and nothing runs](docs/media/refused.gif)

The merge, apply, run and deploy holds require their matching [gates](docs/settings.md). Other holds, such as leaving a call, have their own rules.

## Requirements

- macOS 13 or later, the Stream Deck app 7.1 or later, and a Stream Deck MK.2.
- Go 1.27.5 or later to build.
- For pull requests and plans: the GitHub CLI (`gh`), signed in.
- For AWS: the AWS CLI with single sign-on profiles in `~/.aws/config`.

## Install

### Mac installer

[Download the signed, notarized installer](https://github.com/Topazoo/deckd/releases/download/v0.3.0/deckd-0.3.0-universal.pkg)
for Apple silicon and Intel. Quit the Stream Deck app, open the package, then reopen the app and accept
the deckd profile. The package installs for your Mac user only. On first launch, the plugin creates a
Console layout if no settings exist. [Existing settings](docs/console.md#existing-settings) stay intact.

The package includes a CLI inside the plugin. For commands in this guide, open Terminal and run the
following once per shell session. Homebrew users can skip this step.

```sh
export PATH="$HOME/Library/Application Support/com.elgato.StreamDeck/Plugins/com.topazoo.deckd.sdPlugin/bin:$PATH"
deckd --version
```

Use one installation method per Mac account. Both update the same plugin. For the tour scripts,
[download the examples](https://github.com/Topazoo/deckd/releases/download/v0.3.0/deckd-examples.zip)
or use the Homebrew copy below.

### Install with Homebrew

Use [Homebrew](https://brew.sh/) for a CLI on your PATH and the matching SDKs, examples and guides.

```sh
brew tap topazoo/deckd
brew trust --formula topazoo/deckd/deckd   # Homebrew loads formulae from other taps only once trusted
brew install topazoo/deckd/deckd
deckd --version
deckd install -console -yes
```

**Quit and reopen the Stream Deck app**, then accept the deckd profile if prompted. Run `deckd doctor`
to check the plugin. You can also try `deckd preview` without the hardware.

`-console` sets up the 15-key dashboard and Easel only when there's no settings file. If you already
have one, [merge the Console layout](docs/console.md#existing-settings) to keep your other settings.
For the classic layout on a new Mac, use `deckd install -yes`.

After `brew upgrade topazoo/deckd/deckd`, run `deckd install -yes` again and restart the Stream Deck app.
Your layout stays in place. [Chat integrations](docs/easel.md#local-client-configuration),
[call permissions](#permissions-macos-will-ask-for) and [merge permissions](docs/settings.md) are separate choices.

### Build from source

```sh
git clone https://github.com/Topazoo/deckd && cd deckd
./scripts/build-console-macos.sh
bin/deckd-console install -console -yes
```

Restart the Stream Deck app. Use `bin/deckd-console` in place of `deckd` for the commands below.
By default, `install` builds the plugin around the executable you ran. To install a prebuilt bundle,
use `deckd install -from dist/com.topazoo.deckd.sdPlugin -yes` after `deckd bundle`.

### First launch

deckd draws only when its keys are visible. If none appear within 30 seconds of connecting the deck,
deckd asks the app for its profile once. It respects later profile changes, including Smart Profiles.
If the keys stay dark, select **deckd** in the Stream Deck app's profile menu. Make it the default
to return to deckd whenever the foreground app has no profile of its own.

`deckd doctor` reports the current and default profiles. `~/.deckd/deckd.log` records when the keys
appear and disappear. For manual import, run `deckd bundle` and double-click `dist/deckd.streamDeckProfile`.

### deckd and your other profiles

| When | What happens |
|---|---|
| Another profile shows | deckd sends nothing and reads less; its keys come back with deckd's profile |
| An app with a Smart Profile is in front | that profile takes the deck until the next app; `deckd doctor` names each one and its app |
| deckd starts itself again (a settings change, a new time zone) | a deck on another profile is left on it; one that showed deckd's keys gets them back |
| Another plugin's key sits on deckd's profile | deckd draws nothing in that place, and `deckd doctor` names the places it lost (BACK is at place 1 on every page) |
| You want another profile from the deck | hold PREVIOUS PROFILE on MORE: the deck shows the profile from before deckd's. When the app has none on record (deckd's is the deck's own profile), the key says so and brings the Stream Deck app forward, where you pick one: a plugin may switch only to the profiles it ships. To come back, put the app's own Switch Profile action, set to deckd, on a key of that profile |

deckd's profile is one page with deckd on all 15 keys, so it has no room for a folder or another plugin's key without
losing a place.

### Permissions macOS will ask for

deckd runs inside the Stream Deck app, so macOS asks on the app's behalf:

| For | Permission | Why |
| --- | --- | --- |
| Terminal and browser tabs | Automation (Stream Deck controls Terminal and each browser it shows tabs from; macOS asks once for each) | to list tabs and bring one forward |
| Zoom | Accessibility, and Automation for System Events (macOS asks once) | Zoom has no scripting; its Meeting menu is read and pressed through System Events instead |
| Google Meet, Teams in Chrome, Dia and other Chromium browsers | none from macOS; you load the browser extension | see below |
| Google Meet, Teams in Safari | Accessibility, the same as for Zoom; and Safari named in `browser` or `browsers`, with Automation for Safari | the call's tab is found among the tabs deckd reads, then its own buttons are read and pressed while it is on show |
| Slack | none | the unread badge comes from the Dock; channels open through `slack://` links |
| Granola | none | macOS's audio system says which apps take audio input (macOS 14.2 and later); a recording starts with Granola's own `granola://` link |

For Meet and Teams in Chromium browsers, load `~/.deckd/browser-extension` unpacked in each browser
you use. Both install options write the files. After an upgrade, reload the extension.
To pair, match the six digits in the browser with the key under **Meeting → Setup** in Console
or the bottom-right key on classic Home. Hold the matching key to confirm. `deckd doctor` reports
whether the extension has connected. See the [browser setup guide](integrations/browser-extension/README.md).

## Easel and optional Console

Turn on `"easel": true` in your settings to use the [drawing service](docs/easel.md) with your
existing grid. An optional `easel` tile opens the local library. The [Console dashboard](docs/console.md)
is a separate opt-in that includes Easel, meeting controls and live integrations.

![Custom orbital relay with three live measurements and tap targets](docs/media/easel-relay.png)

One display-only language supports freehand paths, polygons, curves, arcs, text, live values and
tappable child views. [Claude Code and Codex](integrations/deck-easel/SKILL.md) share it with
[Python](sdk/python/README.md), [JavaScript and TypeScript](sdk/typescript/README.md) and
[Go](deck/easel/easel.go). A drawing can update in the background during a meeting. Extension pages
can [yield to a call](EXTENDING.md) before their first frame, even if a script is busy.

## Make it yours

For a Homebrew build of 0.3.0 or later, find the [SDKs](sdk/), demo widgets and [extension guide](EXTENDING.md) here.

```sh
share="$(brew --prefix topazoo/deckd/deckd)/share/deckd"
ls "$share/sdk" "$share/examples/tour"
```

Keep the tour and SDK folders together when copying examples. The tour scripts import the libraries using relative paths. Homebrew replaces package files on upgrade.

### Settings

Settings live in `~/.config/deckd/config.json`. Every field is optional, and saving the file starts deckd again with
them. [docs/settings.md](docs/settings.md) explains each one. Here is a partial example for classic Home. Only enable gates you plan to use.

```json
{
  "browser": "Chrome",
  "ssoSession": "work",
  "aws": {"roles": ["dev-admin", "prod-read"]},
  "slack": {"team": "T0EXAMPLE1"},
  "tools": ["atlantis", "aws", "slack"],
  "gates": ["merge", "apply", "run", "deploy"]
}
```

The AWS page shows a key for each role only with `awsPortal` set too: your AWS access portal's address
(`https://<yours>.awsapps.com/start`), which each role's key opens the console through.

### The home grid

Home is a grid of tile names, a row for each row of keys. A tile is a named maker of keys: most make one key, and
`chats` makes as many as it has places. Here is the classic grid with its optional tools enabled. Merge just the grid field into your existing settings.

```json
{
  "grid": [
    ["chats", "chats", "chats", "allchats", "newchat"],
    ["aws", "commands", "plans", "prs", "usage"],
    ["slack", "browser", "mic", "camera", "more"]
  ]
}
```

A tile named more than once (`chats`) fills each of its places, in reading order. With no `grid` in the settings, the
keys of a tool that is off leave the default grid: the keys after them move up, MORE stays last, and the places left
over are blank ([a new deck](#a-new-deck) is the default grid with every tool off). `deckd doctor` lists every tile;
`link:<name>` puts one of your `links` on home, `script:<name>` one of your `scripts`, `app:<name>` a key that brings
that app forward, and `page:<name>` a key that opens one of your `pages`: a page of any of these keys, made in the
settings alone, so home keeps its places for deckd's own.

### A key from any program

Any program that prints one JSON object can be a key: `"scripts": {"deploy": {"command": ["~/bin/deploy-status"],
"every": "1m"}}` in the settings and `"script:deploy"` in the grid. [EXTENDING.md](EXTENDING.md#a-key-without-go-script-keys)
says what the program may print, and how a hold can run a command your settings name.

### A gallery

A page of your own pictures, each across a 3 x 3 square of keys, with PREVIOUS and NEXT to step through them; an
animated GIF plays at its own speed, up to `frameRate`. MORE gets a key for it:

```json
{
  "gallery": {
    "name": "Fun",
    "items": [
      { "name": "Aurora", "image": "https://pictures.example.com/aurora.gif" },
      { "name": "Comet", "image": "~/Pictures/comet.gif" }
    ]
  }
}
```

An https picture is fetched with `curl` the first time it shows and kept in `~/.deckd/gallery`; `"dir"` adds a folder's
GIF, PNG and JPEG files, in name order.

### Pictures and animations

A key can show a picture where its icon would go, or across the whole key: a file, an https address or a picture sent
as data, and an animated GIF plays at its own speed. An animation made in code is a list of frames and a rate. deckd
plays it, so it is as smooth from a script as from Go, and a key goes to the device only when its frame changes.

![Keys with pictures and animations: a sun turning, a build's progress ring filling, a pixel-art sprite and an album cover across a key, each playing at its own pace](docs/media/pictures.gif)

### Keys, pages, sources and actions in Go

A new key, page or action can come from a program in any language that deckd runs and talks to in JSON on its
standard input and output ([docs/protocol.md](docs/protocol.md); in Python, [`sdk/python`](sdk/python/README.md)
makes a key a class, its attributes what it shows and its methods what a press does, with a counter and a focus
timer drawn in code; in JavaScript or TypeScript, [`sdk/typescript`](sdk/typescript/README.md) makes a key an
object), or from Go code
that declares its keys and pages with package `deck`, in a module of your own: its `main` imports your packages and calls
`app.Main`, which builds a deckd with your keys in it. A key can also be any program that prints JSON, and a browser
is two AppleScript scripts. [EXTENDING.md](EXTENDING.md) walks
through `examples/unread`, a tested extension that has every part, and [ARCHITECTURE.md](ARCHITECTURE.md) shows how
a change on your Mac reaches a key and how a press reaches an action.

A fork you install on a Mac that also runs deckd needs its own plugin id: change `PluginUUID` in
`internal/bundle/bundle.go`. Two builds under one id replace each other's plugin without a word, and both keep their
state in `~/.deckd` (`stateDir` in `app/app.go`, `.deckd` in `internal/engine/live`). `deckd doctor` names
the build the Stream Deck app runs, by commit and SHA-256, and `~/.deckd/deckd.log` names it at each start.

## Commands a chat leaves you

When a chat's reply ends with a command for you to run (a line starting with `! `, which Claude Code runs in the
chat's own shell when you type it at its prompt), COMMANDS TO RUN lists it. A tap copies it; with `run` in `gates`, a
hold types it into that chat, once the deck has checked the chat can take it. A
merge, an apply or a deployment approval a chat asks for goes the same way, after the deck's own checks.
[docs/commands.md](docs/commands.md) has every rule.

## Integrations

The classic layout includes Claude Code, Claude usage and GitHub. Console adds recent Codex threads, usage, Docker and a PR inbox. Set up each data source you want in [settings](docs/settings.md).
[docs/integrations.md](docs/integrations.md) says what each reads and how, with the setup for Claude usage, calls and
the calendar.

## See it without a device

- `deckd preview` draws the deck in a browser page on 127.0.0.1: click for a tap, press and hold for a hold. By default, deckd logs presses as dry runs. The preview still starts configured extension processes.
  Use `-live-extensions` to let trusted extensions handle presses, or `-live` for live actions.
- `deckd frame -view commands -out deck.png` draws one page, as your Mac would show it now, as a picture (`-view` takes
  `home`, `chats`, `prs`, `commands`, `more`, `pr:<owner/repo#n>`, a page of your settings as `page:<name>` and the
  other pages).
- `deckd snap -json` prints everything the deck has read (chats, pull requests, sources) as JSON.
- `deckd doctor` checks the setup and says what is missing.
- `go run ./cmd/deckd-media` regenerates the classic and SDK pictures, from the invented scenes in `internal/media`. To show
  something new here, add a scene there. A test fails while a committed picture no longer matches what the code
  draws, on a Mac with the same fonts as the one that drew them (`docs/media/fonts.sha256`).

For the Console images, set `DECKD_SUBPAGE_DIR` to an empty output folder and run
`go test -count=1 -run '^TestConsoleSubpageExport$' ./internal/layout`. The Console images in this guide and the meeting guide use
`home.png` and `meeting-live.png` from the synthetic fixtures.

## Working on deckd

```sh
go test ./...                     # every package; CI runs them with -race
node --test integrations/browser-extension/test/*.test.mjs
go run ./cmd/deckd-media          # after changing what a key looks like
```

[ARCHITECTURE.md](ARCHITECTURE.md) shows how a change on your Mac reaches a key and how a press reaches an action.
CI also runs gofmt, go vet, staticcheck, govulncheck and CodeQL.

## An example setup

deckd's author runs several Claude Code chats at once across many repositories, applies Terraform plans through
Atlantis, signs in to AWS roles through single sign-on, and lives in Slack and Zoom. The pictures above use those
settings. A developer who uses none of those tools gets [a new deck](#a-new-deck), and turns on only what they use.

## Good to know

- A running action's circle turns while it runs. Moving keys are drawn at up to `frameRate` frames a second, 60
  unless your settings say otherwise, and a key goes to the device only when its picture changes: a still picture
  never, a GIF at its own pace. On an MK.2, a gallery's nine keys and a circle at 60 a second looked smooth through
  the Stream Deck app, and so did a 5 x 2 equalizer at 120, the most `frameRate` allows; at 120 the app itself fell
  behind now and then. If the app falls behind, a moving key's frame is dropped, not queued, so presses stay quick; a
  lower rate saves power on battery, and 10 keeps to Elgato's guideline for plugins. With `"frameTest": true`, FRAME
  RATE on MORE turns five keys at 10, 20, 30, 60 and 120 frames a second, to see which looks smooth on your device.
- Chat names in Chinese, Japanese and Korean show as written. A name in a script that runs right to left or joins its
  letters (Arabic, Hebrew, Hindi, Thai and others) shows the chat's folder instead, as the deck cannot draw it.
- When the Mac sleeps or the screen locks, the Stream Deck app disconnects the deck, and connects it again when you are
  back. Stream Deck 7.6.1 then gives the running deckd none of its keys. If none comes back within 5 seconds, deckd
  stops and the app starts it again, which brings them back.

## Security

See [SECURITY.md](SECURITY.md) for what deckd reads, what it can change, what it trusts and how to report a problem.

## Licence

MIT, see [LICENSE](LICENSE). Icons are from [Phosphor Icons](https://phosphoricons.com) (MIT).
