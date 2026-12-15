# The extension protocol

**deckd 0.3.0 speaks protocol 1.** A hosted extension is a local process that exchanges newline-delimited
JSON-RPC 2.0 with deckd. One process can provide Home keys, pages and handlers. It can also send custom
[Easel drawings](#easel-requests) over a separate local channel.

Use the [Python](../sdk/python/README.md) or [JavaScript and TypeScript](../sdk/typescript/README.md)
SDKs for a ready-made client. For another language, see the [Ruby UTC clock](../examples/tour/utc.rb)
or the [Python counter using only the standard library](../examples/protocol/counter.py).
[Go extensions](../EXTENDING.md#your-own-deckd) can register keys directly in a custom build.

## Running one

Start with the [tour guide](../examples/tour/README.md) for the examples installed by Homebrew.
In a source checkout, copy `examples/protocol/counter.py` into `~/deck/`. Merge this entry into
`~/.config/deckd/config.json` and put `counter:count` in one cell of `grid` or `layouts.home`.

```json
{
  "extensions": {
    "counter": {
      "command": ["python3", "~/deck/counter.py"],
      "settings": {"start": 10}
    }
  }
}
```

- Names match `^[a-z0-9][a-z0-9-]{0,31}$`. Extension names `script`, `link`, `app`, `page`,
  `launcher`, `folder` and `deck` are reserved. Tile names in settings have the form `extension:tile`.
- The host launches `command` in your home directory without a shell and expands leading `~/` in each
  argument. Use an absolute interpreter path for a virtual environment.
- The child inherits the host environment. It receives `DECKD_PROTOCOL=1`, `DECKD_EXTENSION_NAME`
  and, when available, `DECKD_BIN` pointing to the host executable. Only run extensions you trust.
- The optional `settings` object goes to the extension in `initialize`. Keep local settings out of published code.

`deckd doctor` starts each configured extension to read its manifest, then stops it.
This sample report is for an extension that declares a page policy and reports its SDK.
The standard-library counter omits those optional fields.

```text
ok   extension        counter: protocol 1, version 1.0.0; tiles count; pages count; actions add (go), reset (do); SDK 0.3.0; page lifecycle; call policies 1
```

The extension's `version` and its library's `sdkVersion` are independent. When the reported SDK differs from
the bundled one, the report lists both. Older libraries can omit the SDK version. Check the copy beside the
extension, especially if you have several copies of `deckd.py` or `deckd.mjs`. Update the matching SDK files
from the same deckd release, preserve your script and settings, then restart the extension. A version
difference alone does not prevent startup.

## Messages

Read requests and notifications from stdin. Write one JSON object per line to stdout and flush each line.
Reserve stdout for protocol traffic. Send diagnostics to stderr. The host logs up to 20 lines per minute,
each limited to 1 KiB, in `~/.deckd/deckd.log`.

| Host limit | Value |
| --- | --- |
| Incoming line from an extension | 1 MiB. The host stops the process after 100 invalid lines. |
| Handshake and action deadlines | 10 seconds for `initialize`, 30 seconds for `action/run` |
| Output retained | First 120 keys per tile or page, up to 32 page instances per extension |
| Subscribed state | Up to four changed snapshots per second while visible |
| Easel | 32 KiB per request on its separate channel |

| Method | Sent by | Kind | What it carries | Answer |
| --- | --- | --- | --- | --- |
| `initialize` | deckd | request | protocol, version, capabilities, name, settings and tiles in the grid | extension manifest |
| `initialized` | deckd | notification | nothing | |
| `tiles/set` | extension | notification | a tile's keys | |
| `page/open` | deckd | notification | one of its pages is on show | |
| `page/set` | extension | notification | a page's title, line and keys | |
| `page/suspend` | deckd | notification | a meeting interrupted this page instance | |
| `page/resume` | deckd | notification | the user returned to the suspended instance | |
| `page/close` | deckd | notification | that page is no longer on show | |
| `state` | deckd | notification | what it subscribed to, when it changes | |
| `action/run` | deckd | request | one of its actions, after deckd's checks | what happened |
| `shutdown` | deckd | request | nothing | `null` |

On this channel deckd accepts notifications and replies to its own requests. A request initiated by the
extension receives error `-32601`.

### initialize

Start a session in this order.

1. deckd sends an `initialize` request. The extension answers with its manifest and the matching request ID.
2. After validating the manifest, deckd sends the `initialized` notification.
3. Send the initial `tiles/set` notifications and listen for `state`, `page/open` and `action/run`.
   A diagnostic run can go directly from manifest inspection to shutdown.

Use `protocol` for compatibility and `capabilities` for optional features. The `deckd` field is a descriptive
build string that can include revision and checksum information.

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocol":1,"deckd":"v0.3.0","capabilities":["pagePolicies","pageLifecycle","easelV1"],"name":"counter","settings":{"start":10},"tiles":[{"tile":"count","places":1}]}}
```

`tiles` gives each tile's name and the number of places it occupies in the grid. `capabilities` lists the
features the host supports. Treat a missing list as empty and ignore unknown entries.

| Host capability | What the extension can use |
| --- | --- |
| `pagePolicies` | A registration-time policy for each named page |
| `pageLifecycle` | Immediate page transitions, including suspension and resumption |
| `easelV1` | The local Easel CLI. Use `status` to check whether a device can accept drawings now. |

Answer with a manifest. This example opts in to meeting priority and lifecycle events.

```json
{"jsonrpc":"2.0","id":1,"result":{"protocol":1,"version":"1.0.0","sdkVersion":"0.3.0","tiles":["count"],"pages":["count"],"pagePolicies":{"count":{"onCall":"yield"}},"pageLifecycle":true,"actions":[{"kind":"add","effect":"go"},{"kind":"reset","effect":"do"}],"subscribe":["chats"]}}
```

| Field | What it is |
| --- | --- |
| `protocol` | the version it speaks: 1. deckd stops an extension that speaks another |
| `version` | its own version, for `deckd doctor` |
| `sdkVersion` | optional version of the library loaded by this extension |
| `tiles`, `pages` | its tiles and pages, each named once: lower-case letters, digits and dashes, at most 32 |
| `pagePolicies` | Optional map keyed by a name from `pages`, without the extension prefix. The only accepted policy is `{"onCall":"yield"}`. Omit a page to keep ordinary navigation. |
| `pageLifecycle` | Set `true` to receive transition notifications for all pages of this extension. Omission retains the legacy close timer. |
| `more` | those of its tiles MORE lists after its own keys, for a key that needs no spot on home: the tile's first key, unless the grid puts the tile on home |
| `actions` | its kinds of action, named the same way, each with its `effect`: `go` for one that opens, brings forward or copies, which a tap may run; `do` for one that changes something, which only a completed hold runs |
| `replaces` | its tiles in the spot of deckd's keys on the home deckd lays out (no grid in the settings): `{"radar": "plans"}`, or `"blank"` for the first empty spot. The settings' `place`, `grid` and `layouts` win |
| `layouts` | screens laid out in its code: `"home"`, as rows of tile names (its own as `<name>:<tile>`), and its pages by their own names, as rows of `back`, `title`, the page's keys by name (the part of a key's `id` after `<page>/`, or the whole `id`), `blank` for a key left empty, and `""` for a spot its other keys fill in reading order; each 3 rows of 5. The settings' `layouts` for a screen win |
| `subscribe` | what it wants of deckd's state, any of: `chats`, `pullRequests`, `commands`, `usage`, `aws`, `call`, `granola`, `slack`, `badges`, `tabs`, `meetings`, `mac` (see [state](#state)) |

The Python and JavaScript SDKs return initialization error `-32602` if a requested call policy or
suspend/resume callback requires a missing capability. A custom client that depends on the same guarantees
should also reject an unsupported host. Legacy show/hide callbacks can use open/close alone.

The action names `open`, `copy`, `page` and `chat` belong to deckd. Use your own names for extension handlers.
A notification sent before the manifest reply counts as an invalid line. The reader waits for registration
before handling notifications that follow the reply. The counter example takes advantage of this ordering.
For new clients, send initial keys when you receive the following notification.

```json
{"jsonrpc":"2.0","method":"initialized","params":{}}
```

### Keys: tiles/set and page/set

deckd keeps the last keys of each tile and page and draws from them, so send them again when something changes.
Until the first `tiles/set`, a tile shows LOADING.

```json
{"jsonrpc":"2.0","method":"tiles/set","params":{"tile":"count","keys":[{"face":{"kind":"count","words":"3","state":"COUNTED","mark":"page"},"tap":{"kind":"page","page":"count"},"id":"count"}]}}
```

A tile shows as many keys as the grid gives it places. A page shows BACK and its title first, then its keys, and adds
NEXT when they do not fit. deckd keeps at most 120 keys for a tile or a page, and at most 32 pages (one for each id)
for an extension, dropping the oldest that is not on show.

Every field of a key and a face may be left out; the tables below say what that means where it matters. An action
needs its `kind`: one without is taken off the key.

A key:

| Field | What it is |
| --- | --- |
| `face` | what it shows (below) |
| `tap` | what a short press does: an action (below) |
| `hold` | what a completed hold does |
| `doubleTap` | what two taps in a row do, in place of `tap` twice: an action of effect go, as a tap's is. deckd waits 250 ms after a tap on a key with one, to see whether a second comes; a key with none fires at once. Its action kind is one the manifest lists (`doubletap` in the libraries) |
| `holdMs` | how long the hold takes, in milliseconds: 1000 when left out or 0, and 5000 at most. Say it in the bottom line (HOLD 1 SECOND) |
| `noHold` | on a key with no hold where a hold is what you would try: `{"word": "CAN'T CLEAR", "why": "OFFLINE"}`. A press held past a tap shows it and does nothing |
| `answer` | what a press that worked shows where the key's icon was for 2 seconds, in place of deckd's check, with the press's `word` under it: `{"image": ...}` or `{"frames": [...], "fps": 12}`, each an address as a face's `image` takes, played from the first frame |
| `id` | what the key is about, unique on its page. When the key in a place gets another id, deckd ignores presses on it for a moment, so a press meant for the old key never acts on the new one |

A face:

| Field | What it is |
| --- | --- |
| `kind` | `tile` (when left out: an icon or a picture, words and a bottom line, a button), `count` (a number set large, with what it counts as the bottom line), `label` (words on black, no box: information, not a button), `picture` (a picture across the whole key, and nothing else), `meter` (a gauge: `words` as its title, the reading set large, a bar, and the bottom line), `dial` (a gauge on an arc, the reading in its middle and `words` under it) or `levels` (vertical bars on black; see [Gauges](#gauges)); `logo` (a picture or an icon set large, about 96 px, with the words as one line under it, on the key's own colour) |
| `words` | at most two lines; deckd picks the size and never cuts a word |
| `state` | the bottom line |
| `icon` | an icon's name: the files in [`internal/render/icons`](../internal/render/icons), without `.svg` |
| `image` | a picture: a file (`~` is your home), an https address (fetched once and kept while keys show it: one unused for 30 days is deleted as deckd starts), or a `data:image/...;base64,...` address with the picture in it, best kept small. PNG, JPEG, GIF or WebP as they are; SVG, BMP, TIFF or HEIC drawn once into a PNG by macOS's own `sips` (an SVG is drawn 792 px on its longer side, and one that links to another file or an address is refused); an animated GIF plays at its own speed, and an animated PNG or WebP shows its first frame. A tile shows it where its icon would go, a `picture` key across the whole key, with no words, state or lane |
| `frames` | pictures shown in turn, `fps` a second, looping: an animation made in code. Each is an address as `image` takes; files suit more than a few, as a message is 1 MiB at most. They take `image`'s place; 960 at most (8 s at 120 a second), all one size |
| `fps` | how many of `frames` a second: 1 to 120, 10 when left out |
| `lane` | the key's colour, which always means a state: `quiet` (the default), `turn`, `decide`, `work`, `stall`, `ok`, `notice`, `warn`; [EXTENDING.md](../EXTENDING.md#2-a-home-key) shows what each looks like and means |
| `mark` | `page` (a chevron: it opens a page of keys) or `out` (an arrow: it opens something on the Mac) |
| `dim` | seen, or not for now: drawn at about half brightness |
| `spin` | the icon turns once a second: something is running |
| `progress` | a gauge: a number from 0 to 1 (outside that, the nearer end; `deckd doctor` names one well over 1, most likely a percent: 42% is 0.42), or `"loading"` while it cannot tell how far along it is. A `meter` or `dial` fills to it; a `tile` draws it round its edge |
| `reading` | a `meter`'s or `dial`'s words set large in place of the percent, such as `"1.2 GB"` |
| `bars` | a `meter`'s rows in place of its reading and bar, two at most: `[{"label": "TESTS", "progress": 0.7, "reading": "35/50", "lane": "ok"}]`; `reading` and `lane` may be left out |
| `warnAt`, `alertAt` | from 0 to 1: the gauge turns amber, then red, at or above them; left out, never. A `levels` bar turns only above them, as a VU meter's does |
| `colors` | the gauge's own colours as `"#rrggbb"`, from empty to full (bottom to top on `levels`), eight at most: one is its colour, more are blended. `warnAt` and `alertAt` win over them |
| `levels` | a `levels` key's bars from left to right, each from 0 to 1, 64 at most |
| `segments` | `levels`: each bar stacked of blocks, lit to its height and dim above it, as an LED meter's |
| `peaks` | `levels`: a cap at each bar's recent highest, which deckd holds a moment and lets fall |

An action:

| `kind` | Fields | Does |
| --- | --- | --- |
| `open` | `link`, an https address | opens it in the browser your settings name |
| `copy` | `text` | puts it on the clipboard |
| `chat` | `id`, a chat's `id` from the state | brings the chat's Terminal tab forward; deckd finds the tab itself, and a chat it does not see, or one with no tab, says so |
| `page` | `page`, and `id` for a page that shows one of many things | opens one of its pages by its name, or one of deckd's: `home`, `more`, `chats`, `prs`, `plans`, `commands`, `newchat`, `docs`, `sites`, `artifacts`, `gallery`, or one of the settings' pages as `page:<name>` |
| one of its own | `id` and `text`, for the action to read | deckd sends it `action/run`, with them |

Each may have a `label`: a few words for deckd's log of what it did. A key whose action is any other kind loses that
action, and the log says so: an extension cannot run deckd's own actions, such as a merge.

### Gauges

A gauge is drawn from numbers alone: send `progress` again when it changes, and deckd eases the gauge from one value
to the next at the settings' frame rate, so one that changes ten times a second still moves smoothly. A meter's rows
and a `levels` key's bars ease the same way, and with `peaks` deckd keeps each bar's recent highest itself. Easing and
peaks are kept by the key's `id`: a key with none shows each value as it comes.

A `levels` key can stand across a block of keys: name it over a rectangle of a page's layout, or give the tile it is
the only key of a rectangle of places in the grid, and its bars are laid out across the block, each key holding its
share of them whole. A `picture` key does the same with its picture or animation: one picture across the block and
the gaps between its keys, fitted and in the middle on black; draw it at the block's size (468 x 306 for 3 x 2) to
fill it. Any other key named twice keeps its first place.

```json
{"jsonrpc":"2.0","method":"page/set","params":{"page":"sound","title":"SOUND","keys":[{"face":{"kind":"levels","levels":[0.3,0.8,0.6,0.9,0.4,0.2],"colors":["#22b83a","#f2c21c","#e8321e"],"segments":true,"peaks":true},"id":"eq"}]}}
```

With `"sound": [["back", "title", "eq", "eq", "eq"], ["", "", "eq", "eq", "eq"], ["", "", "eq", "eq", "eq"]]` in the
manifest's `layouts`, that page's `eq` fills the nine keys on the right.

### Pictures and animations

Send the frame list once and update it when the underlying artwork changes. The host schedules playback
and interpolates gauge values. `frameRate` caps rendering at 60 FPS by default and accepts 10–120.
A frame list has its own `fps` (1–120, default 10). Hardware and Stream Deck app load affect delivery.
The host can skip frames when busy. A gauge can receive fresh measurements much less often.

Each picture file is limited to 8 MiB and 1,024 pixels per side. A decoded animation may contain at most
20 million pixels across all frames. A `frames` list can hold up to 960 equally sized pictures.

```json
{"jsonrpc":"2.0","method":"tiles/set","params":{"tile":"build","keys":[{"face":{"frames":["/Users/you/deck/ring-01.png","/Users/you/deck/ring-02.png","/Users/you/deck/ring-03.png"],"fps":12,"words":"BUILD","state":"RUNNING","lane":"work"},"id":"build"}]}}
```

A picture deckd cannot read (no such file, not a picture, too big) shows a red cross where a tile's picture would be,
or CAN'T SHOW IT and why on a picture key, and the log says why. Once 30 seconds have passed, it is tried again the
next time the key is drawn.

Sizes, in deckd's pixels: a whole key is 144 x 144; a button's picture place is 58 x 58, or 46 x 46 with a bottom
line; keys stand 18 apart, so a picture across `wide` x `tall` keys is `wide*144 + (wide-1)*18` by
`tall*144 + (tall-1)*18` (468 x 468 for 3 x 3). A Stream Deck MK.2 shows a key at 72 x 72, half those sizes, so a line
thinner than 2 px is lost. A file is a full path or starts with `~/`; the Python and TypeScript libraries also take a
path next to your script and send it in full. The libraries export these sizes (`KEY`, `ICON`, `ICON_WITH_LINE`, `GAP`,
`block`).

### page/open and page/close

When a page comes into view, deckd sends `page/open`. Reply with `page/set` for that page and ID. A page
without cached keys shows LOADING. Normally a minute of inactivity returns to Home. Use `"stay": true`
in `page/set` to keep a dashboard or timer open outside calls. A call overrides that idle preference.
Only the registration policy `onCall: "yield"` requests immediate interruption.

```json
{"jsonrpc":"2.0","method":"page/open","params":{"page":"count"}}
{"jsonrpc":"2.0","method":"page/set","params":{"page":"count","title":"COUNTER","state":"1 CHATS WAIT","keys":[{"face":{"icon":"plus-circle","words":"ADD ONE"},"tap":{"kind":"add"},"id":"add"},{"face":{"icon":"clock-counter-clockwise","words":"RESET","state":"HOLD 1 SECOND"},"hold":{"kind":"reset"},"id":"reset"}]}}
```

Without `pageLifecycle`, deckd uses its legacy timer to send `page/close` about a second after the page
was last drawn. With `pageLifecycle: true`, leaving a page ordinarily sends `page/close` on the transition.
The identity of an instance is the pair `page` and `id`. A missing ID means the empty string.

### Meeting interruptions

The host applies `onCall: "yield"` when a call takes priority, even if the extension has not yet sent its
first keys. It cancels old gestures, switches to the call controls and makes Back return to Home. While the
call is active, a navigation request for that yielding page cannot take over. The extension can request
this behavior without subscribing to meeting data.

For clients that opted in to lifecycle events, an interruption sends `page/suspend` in place of
`page/close`. Stop refreshing the affected page, release its handlers and retain any state needed later.
The following lines show the two possible transitions for the same instance, separated by the user's return.

```json
{"jsonrpc":"2.0","method":"page/suspend","params":{"page":"count","id":"north","reason":"call"}}
{"jsonrpc":"2.0","method":"page/resume","params":{"page":"count","id":"north","reason":"call"}}
```

Hanging up never reopens the page. If the user returns to that instance, `page/resume` replaces
`page/open`. Send a fresh `page/set` with the same ID, even if the contents are unchanged. If the user
first opens a different page or ID of the same extension, the suspended instance receives `page/close`
before the new `page/open`. A restarted extension starts with a fresh manifest.

The deck draws BACK, the title (with `state` as its line), then the keys in reading order, with NEXT when they do
not fit. A page with a layout, in the manifest's `layouts` or the settings', is drawn by it instead: BACK, the title
and the keys it names where it says, and the page's other keys in its `""` spots in reading order.

### Easel requests

Set `"easel": true` in the user's local deckd settings to enable drawings on an existing layout. The
optional `"easel"` tile opens the library from the grid. The [Console preset](console.md) also
enables Easel. Page policies work independently of either setting.

For an extension in another language, run the executable in `DECKD_BIN` with arguments `easel`, `rpc`.
Pass one JSON object on the child process's standard input, capture its standard output and inherit
`DECKD_EXTENSION_NAME`. Keep this traffic separate from your extension's JSON-RPC stream. The host
assigns the board namespace. A standalone script without an extension name shares the Local namespace,
so use an ID specific to your script. For a standalone program running under Homebrew, set
`export DECKD_BIN="$(command -v deckd)"` before starting it. Omit `source`, secrets and private data.
Send a safe aggregate or a [timestamped sample](easel.md#measured-values). Live CloudWatch reads need
separate approval on the device.

```json
{"op":"draw","board":{"id":"demo","title":"Example","purpose":"Which check is active?","kind":"plan","nodes":[{"id":"collect","label":"Collect","state":"done"},{"id":"test","label":"Test","state":"active"}]}}
```

| Operation | Other request fields |
| --- | --- |
| `status` | Optional board `id` |
| `draw` | `board` containing the ID, title and drawing data |
| `patch` | Board `id` and `patch` containing the node path, changes and optional revision guard |
| `follow` | Board `id`, cursor `after` and optional `seconds` from 1 to 15, default 8 |
| `clear` | Board `id` |

To update a node, use the latest revision and the stable node ID path. For example, after the
`demo` board above returns revision 1, send this object to `deckd easel rpc`.

```json
{"op":"patch","id":"demo","patch":{"revision":1,"path":["test"],"state":"done"}}
```

On a revision conflict, read `status` for the board and reconcile the change. A tap only navigates.
Read the JSON result even on a nonzero exit. Inspect `ok`, `error` and `reason` for failures. For a
published board, check `visible` and `disposition`. A board `waiting_for_home` may appear automatically.
A `library_only` board stays available for manual viewing. Other dispositions include `visible`,
`dismissed` and `unavailable`. During a call, accepted revisions stay in the library.

Use `deckd easel render` with the board itself on stdin for an offline PNG. See the [Easel guide](easel.md)
for custom vector marks, live values, nested panels, limits and navigation.

### state

If it subscribed to anything, deckd sends what it subscribed to when that changes, at most every 250 ms, while one of
its keys or pages is on show:

```json
{"jsonrpc":"2.0","method":"state","params":{"page":"home","chats":[{"name":"cloud survey","state":"ANSWER?","lane":"decide","since":"2026-03-04T10:30:00Z","folder":"/Users/you/repos/sky","repo":"sky"}]}}
```

`page` and `id` are the page on show. Each part is what deckd's own keys are drawn from, so what an extension reads
says what they say. A list it did not subscribe to, or an empty one, is left out; any other part is there whenever it
subscribed to it. Times are RFC 3339, and one that is not known is left out.

| A chat (`chats`) | |
| --- | --- |
| `id` | the chat's own id, which stays as long as the chat |
| `name` | as deckd names it on its key |
| `state` | what it waits for or does: ANSWER?, YOUR TURN, WORKING... |
| `lane` | what its key's colour says |
| `since` | since when, as an RFC 3339 time |
| `folder` | where it runs |
| `repo` | its repository's name, when it runs in one |

| A pull request (`pullRequests`) | |
| --- | --- |
| `repo` | owner/name |
| `number`, `title`, `link` | |
| `open` | not merged or closed |
| `checks` | `pass`, `fail`, `pending` or `none` |
| `review` | `APPROVED`, `CHANGES_REQUESTED`, `REVIEW_REQUIRED`, or left out |
| `ready` | nothing stands in the way of merging it |

| A command a chat offered you (`commands`), newest chat first | |
| --- | --- |
| `id` | the same while the chat offers it |
| `chat` | the chat's `id` |
| `kind` | what the chat offered: `merge` (`gh pr merge`), `apply` (an Atlantis apply), `approve` (`gh pr review --approve`), `deploy` (`gh workflow run`), `release` (`gh release create`), `sso` (`aws sso login`), `script`, `command` (anything else), `deployment` (a GitHub run waiting for your approval) or `batch` (several merges or applies in one line) |
| `verb` | what deckd's key says it does: MERGE, APPLY, RUN... |
| `text` | the command, without the `! ` |
| `ready` | deckd's checks pass: a hold on its key on COMMANDS would run it now |
| `why` | when not ready, what stops it, as that key says: NEEDS A REVIEW...; left out when that kind of hold is off |

| `usage` | how much of Claude's limits is used, in percent |
| --- | --- |
| `fiveHour`, `week` | the five-hour and weekly limits; `null` when not read yet, or once its reset time has passed until new figures come |
| `fiveHourResets`, `weekResets` | when each resets |

| `aws` | the AWS sign-in |
| --- | --- |
| `signedIn` | the sign-in has not ended |
| `until` | when it ends |
| `unsure` | it ended, and AWS could not be asked whether it still works (offline, say) |

| `call` | the Zoom, Meet or Teams call you are in |
| --- | --- |
| `app` | `zoom`, `meet` or `teams`; `""` when there is no call |
| `inCall` | The host is protecting call controls. Multiple calls and some provider errors also set this flag. A normal Meet or Teams lobby alone leaves it false. |
| `link` | Meet and Teams: the call page's address |
| `mic`, `camera` | `on` or `off`; `""` when deckd cannot tell |
| `hand` | `up` or `down`; `""` when the call shows no hand |
| `sharing` | Zoom: `on` or `off`; `""` when deckd cannot tell |
| `canLeave` | the call shows a way to leave |
| `since` | when deckd first saw it |
| `problem` | what keeps deckd from reading it: `ASKING` (macOS is asking whether it may), `ACCESSIBILITY` or `ALLOW` (a permission is off), `NO MENU` (Zoom shows no meeting menu) or `FAILED` |

| `granola` | the Granola meeting notes app |
| --- | --- |
| `installed` | it is on this Mac |
| `canTell` | this Mac can say whether it records (macOS 14.2 and later) |
| `recording` | Granola is using audio input. This signal does not verify that a recording was saved. |
| `since` | when that began |

| `slack` | the Slack app |
| --- | --- |
| `running` | it is open |
| `badge` | its Dock badge: a count, `•`, or `""` for none |

| `badges` | the Dock badges of the apps the deck has keys for (the settings' `apps`, which `app:<name>` keys join), by the app's name |
| --- | --- |
| `running` | it is open |
| `label` | its badge: a count, `•`, or `""` for none |

| A tab (`tabs`) | |
| --- | --- |
| `browser` | as deckd's settings name it: Dia, Google Chrome... |
| `id` | the same while the tab is open |
| `title`, `link` | |
| `front` | the tab you are looking at |
| `pinned` | |

| A meeting (`meetings`), the next day's from deckd's calendar feed | |
| --- | --- |
| `title`, `start`, `end` | declined and all-day meetings are left out |
| `link` | its Meet, Zoom or Teams link |

| `mac` | the Mac itself |
| --- | --- |
| `micKnown` | the microphone's level has been read |
| `micMuted` | True only when the known default input level is zero. This field does not report a separate hardware mute switch or the meeting mute. |
| `awakeUntil` | kept awake (KEEP AWAKE) until then |

### action/run

An action with effect `do` requires a completed hold and a start receipt in `~/.deckd/receipts.jsonl`.
An action with effect `go` can run on a tap even if the receipt cannot be written. Declare external changes as
`do`. The host enforces the declared effect at dispatch. The extension itself runs with your user's permissions.

```json
{"jsonrpc":"2.0","id":7,"method":"action/run","params":{"kind":"reset","id":"north","text":"all","label":"reset the count","dryRun":false}}
{"jsonrpc":"2.0","id":7,"result":{"ok":true,"word":"RESET"}}
```

- `kind`, `id`, `text` and `label` are the ones on the key's action; those the action did not have are left out.
- `dryRun` is true in `deckd preview` (unless it was started with `-live` or `-live-extensions`): say what you would
  do, and do nothing.
- `word` shows on the key for 3 seconds: a word or two in capitals, at most 24 characters. `lines`, up to 4 of up
  to 40 characters, show on the key for a moment instead. A success's word waits a moment first, and shows only while
  the key still says what it said when pressed: a press that changed the key (a count going up) has that change for
  its answer, and no word covers it. With no word, a key that did not change says DONE for a second. A success
  answers in the key when it can: on a key with an icon or a picture, and on a chat, a check draws itself where the
  icon was and the word goes on its bottom line, the key's own words left as they are (green on a grey key, the
  key's own ink on a coloured one). A longer word, and other keys, show it over the whole key.
- Answer within 30 seconds, or the key says NO ANSWER.

### shutdown

On an orderly stop, reply to `shutdown` with `null` and exit when stdin closes. The host waits up to
two seconds for the reply, closes stdin, then allows up to two more seconds for the process to exit
before stopping its process group. Handle EOF even if you never receive `shutdown`.

## When something goes wrong

| What happens | What deckd does |
| --- | --- |
| It cannot start, exits, does not answer `initialize` in 10 seconds, or speaks another protocol | Its tiles show its name and STOPPED in red, and the log says why. deckd starts it again a second later, then after 2, 4 and so on up to a minute; after five stops in five minutes it stays stopped until deckd starts again, or until a file its `command` names changes |
| A watched script or executable in `command` changes | deckd stops it and starts it again at once, as soon as the file has been quiet for half a second. That restart is not a stop: it counts toward nothing |
| A line that is not JSON-RPC 2.0 or is over 1 MiB, a message with a field deckd cannot read (a face `kind` it does not have, `holdMs` over 5000), a notification deckd does not take, or keys for a tile or page it did not name | Dropped, and logged the first time. After 100 of them deckd stops it |
| A key that would not draw whole: an unknown icon, words too long | Logged once, and drawn as it is |
| An action's effect changed since deckd started (for example, `go` before and `do` now) | That action is refused, RESTART DECKD, until deckd starts again |

## Trying one

- `deckd doctor` checks the settings and the grid and reads each extension's manifest.
- `deckd preview` shows the deck in a browser page, with every action a dry run unless it was started with `-live`.
  `-live-extensions` runs your extensions' own actions for real and keeps deckd's own (merges, applies) dry runs.
- Save a watched script named in `command` to reload it. Imported modules alone do not trigger a reload.
  System and package manager paths such as `/opt/homebrew` are excluded. Edit a working copy.
- `deckd frame -view counter:count -out counter.png` draws a page of an extension to a picture; add `:<id>` for a
  page that shows one of many things.
