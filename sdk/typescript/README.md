# deckd for JavaScript and TypeScript

Build a key that opens a page, draw live gauges from your app, or use ten keys as a canvas.
This guide uses **deckd 0.3.0** and **Node.js 20+**. JavaScript needs no npm dependencies.
TypeScript uses the same runtime with [declarations](deckd.d.mts).

[First page](#your-first-page) · [Layouts](#a-layout) · [Calls](#pages-that-yield-to-a-call) · [Custom drawings](#custom-easel-drawings) · [Testing](#testing-your-extension)

## Set up a project

[Install deckd](../../README.md#install) and use the SDK from the same release. For Homebrew, copy the
files into a project you own so upgrades leave your code alone. From a source checkout, set
`sdk="$PWD/sdk/typescript"` instead of the Homebrew path below.

```sh
deckd --version
node --version
command -v node
sdk="$(brew --prefix topazoo/deckd/deckd)/share/deckd/sdk/typescript"
mkdir -p "$HOME/deckd-lab"
cd "$HOME/deckd-lab"
cp "$sdk/deckd.mjs" "$sdk/deckd.d.mts" "$sdk/testing.mjs" "$sdk/testing.d.mts" .
```

## Your first page

Save this as `tests.mjs`. Tap **Tests** to watch 40 simulated tests run. The dial shows the fraction
complete and the meter displays the count. **Replay** starts another run. No network, microphone or
test runner is needed. For five suites running at once, see the [TypeScript demo](../../examples/tour/tests.mts).

```js
import { page, run, tile } from "./deckd.mjs";

let start = 0;
const restart = () => { start = Date.now(); };
const tests = page("tests", () => {
  const total = 40;
  const done = Math.min(total, Math.floor((Date.now() - start) / 200));
  const progress = done / total;
  return {
    title: "Tests",
    keys: [
      { id: "api", title: "API", style: "dial", progress,
        colors: ["#9E75FF", "#00DCFF", "#41F7A4"], refresh: done < total ? 0.2 : 0 },
      { id: "total", title: "Done", style: "meter", progress, reading: `${done}/${total}` },
      { title: "Replay", icon: "clock-counter-clockwise", onPress: restart },
    ],
  };
}, { onShow: restart, onCall: "yield" });

tile("open", () => ({ title: "Tests", icon: "list-checks", opens: tests }));
run();
```

For a real test run, keep the latest counts in memory and call `refresh()` when new results arrive.
Use `LOADING` while the total is unknown. deckd animates the dial between readings at up to 60 FPS by
default. Keep each key’s `id` stable so it retains its animation as the value changes.

### Put Tests on Home

Merge the `tests` entry into `extensions` in `~/.config/deckd/config.json`. Use the full Node path
from `command -v node` if your installation differs. deckd expands `~/` in the script path.

```json
{
  "extensions": {
    "tests": {"command": ["/opt/homebrew/bin/node", "~/deckd-lab/tests.mjs"]}
  }
}
```

- **Console or a custom layout** — Replace one cell in your existing `grid` or `layouts.home` with
  `"tests:open"`. In the [Console preset](../../docs/console.md#existing-settings), try replacing `"consolefun"`.
- **Classic Home with no explicit layout** — Add `"place": {"tests:open": "plans"}` at the top level.

`tests:open` joins the extension name in your settings and the name passed to `tile()`. Save the
settings and run `deckd doctor` to check registration. deckd starts the script and reloads saved
changes. To check the page without a deck, [run the test](#testing-your-extension).

## A key

```js
import { run, tile } from "./deckd.mjs";

tile("hello", (deck) => ({                   // on home, where the grid names it "hello:hello"
  title: "HELLO",
  subtitle: `${deck.waitingChats.length} CHATS WAIT`,
  icon: "sparkle",
  link: "https://example.com",               // a tap opens it
}));

run();
```

This standalone extension defines one tile. Save it as `hello.mjs` and use the
[same registration steps](#put-tests-on-home) with extension name `hello` and Home tile
`hello:hello`. The picture shows the classic layout with the tile in the center.

![Home with the example's HELLO key in the middle, saying how many chats wait on you](../../docs/media/sdk-key.png)

On classic Home, `tile("hello", draw, { more: true })` also lists the tile on **More**.
After `run()`, `console.log` writes to `~/.deckd/deckd.log`. Standard output carries the protocol.

## A page

```js
import { page, run, tile } from "./deckd.mjs";

let count = 0;

const counter = page("counter", (deck) => ({   // BACK and the title come first, then these keys, in order
  title: "COUNTER",
  subtitle: `${deck.waitingChats.length} CHATS WAIT`,
  keys: [
    { title: "ADD ONE", icon: "plus-circle",
      onPress: () => { count++; return "ADDED"; } },          // a tap; the word shows on the key for a moment
    { title: "RESET", icon: "clock-counter-clockwise",
      onHold: () => { count = 0; } },                         // a one-second hold: the key says HOLD 1 SECOND
  ],
}));

tile("count", () => ({ title: String(count), subtitle: "COUNTED", style: "number", opens: counter }));

run();
```

A tap on the COUNTED key opens the page: BACK, COUNTER with its line, ADD ONE and RESET, and the rest empty.

![The example's COUNTER page: BACK, its title with how many chats wait, ADD ONE, and RESET on a hold](../../docs/media/sdk-page.png)

More keys than fit get NEXT. A page goes home a minute after the last press; `stay: true` in what the page's
function returns keeps it on show until a press leaves it, for a dashboard or a timer. A page for one of many things takes arguments: a key with
`opens: week.with({ city: "north" })` opens the week page, and the page's function gets them as its second
argument: `page<{ city: string }>("week", (deck, args) => ({ title: (args.city ?? "north").toUpperCase(), keys:
[...] }))`. The type in angle brackets is what `.with` takes; `args` holds what the key gave, so a key that opens the
page as it is (`opens: week`) gives none, and TypeScript makes you say what then.

## A layout

A page's `layout` puts its keys where you want them, three rows of five as the deck shows them, and `home` lays out
home the same way. deckd's own keys are names, not strings; a page's own keys are the key objects it draws.

```js
import { AllChats, AWS, Back, Browsers, Camera, Chats, Commands, home, Mic, More, NewChat, page, PRs, run, Slack, tile,
  Title, Usage } from "./deckd.mjs";

let count = 0;

const addOne = { title: "ADD ONE", icon: "plus-circle", onPress: () => { count++; return "ADDED"; } };
const reset = { title: "RESET", icon: "clock-counter-clockwise", onHold: () => { count = 0; } };

const counter = page("counter", () => ({ title: "COUNTER", keys: [addOne, reset] }), {
  layout: [                                  // as the deck shows it: three rows of five
    [Back, Title, addOne, null, null],
    [null, null,  null,   null, null],
    [null, null,  null,   null, reset],      // RESET in the bottom right
  ],
});

const counted = tile("count", () => ({ title: String(count), subtitle: "COUNTED", style: "number", opens: counter }));

home([                                       // home, in code
  [Chats, Chats,    Chats,   AllChats, NewChat],
  [AWS,   Commands, counted, PRs,      Usage],
  [Slack, Browsers, Mic,     Camera,   More],
]);

run();
```

![The COUNTER page laid out: BACK, the title and ADD ONE across the top, RESET on a hold in the bottom right](../../docs/media/sdk-layout.png)

On a page: the key objects it draws, `Back`, `Title`, `Blank` for a key left empty, and `null` for a spot its other
keys fill in order. On home: `Chats`, `AllChats`, `NewChat`, `AWS`, `Commands`, `Plans`, `PRs`, `Usage`, `Slack`,
`Browsers`, `Mic`, `Camera`, `More`, `Docs`, `Sites`, `Artifacts`, `Granola`, your tiles (what `tile` returns),
`named("focus:timer")` for any other key in the grid, and `null` for a key left empty. A layout that cannot be throws
as your file loads. Underneath it is JSON, the same as the `layouts` in deckd's settings, and those win: a screen laid
out there is laid out so, whatever the code says.

## Pages that yield to a call

In SDK 0.3.0, set `onCall: "yield"` on a page registration. The host then switches away when a call starts and
cancels any presses left on that page. This works before your first draw, during a slow refresh and when
`stay: true` would normally keep the page open.

```js
import { page, run, tile } from "./deckd.mjs";

let entered;
const overview = page("overview", () => ({
  title: "Overview", subtitle: entered, stay: true,
  keys: [{ title: "Queue", subtitle: "Illustration" }],
}), {
  onCall: "yield",
  onShow: ({ args }) => { entered = args.service ?? "API"; },
  onSuspend: () => { entered = undefined; },
  onResume: ({ args }) => { entered = args.service ?? "API"; },
  onHide: () => { entered = undefined; },
});
tile("queue", () => ({ title: "Queue", opens: overview.with({ service: "Worker" }) }));
run();
```

Each event includes `page`, the original `id`, decoded `args`, `reason` and the latest `deck` state. Use `onSuspend` to pause work.
Suspension stops refreshes and drops the page's press handlers. Returning explicitly to the same page and arguments
fires `onResume` with reason `call`. Hanging up alone leaves focus where the user put it. Opening a different
page in this extension retires the suspended page with `onHide`. Keep callbacks short. Async work can finish after
the page closes, so cancel any outstanding fetches when leaving and use `refresh()` when fresh data arrives.

An older host still supports ordinary pages and show/hide callbacks. An extension requesting unsupported
`pagePolicies` or `pageLifecycle` features fails initialization with an update message. The host checks the policy.
A script relying on `deck.call.inCall` alone can draw before the first state update.

## Custom Easel drawings

An Easel board can have its own shapes, labels, curves and tap targets. Save this standalone
script as `queue.mjs` beside `deckd.mjs`. Without arguments it renders a PNG with an illustrative
queue depth. Pass a current count to publish the board, then pass a new count to patch only the
reading. No extension registration or `run()` is needed for a standalone script.

```js
import { easel, sketch } from "./deckd.mjs";

const id = "worker-queue";
const live = process.argv[2] !== undefined;
const count = live ? Number(process.argv[2]) : 28;
if (!Number.isSafeInteger(count) || count < 0) throw new Error("Expected a queue depth");
const value = `${count} jobs`;
const board = {
  id, title: "Work queue", purpose: "How much work is waiting for a worker?",
  ...sketch()
    .polygon([2, 36, 30, 25, 50, 32, 70, 26, 98, 36], "#15344a")
    .glyph(10, 8, "api", "cyan").text(10, 16, "Input")
    .arrow(16, 8, 42, 8, "cyan", 2)
    .glyph(50, 8, "queue", "amber").text(50, 16, "Queue")
    .value(50, 28, "depth", "white")
    .curve(57, 8, 65, 8, 70, 28, 82, 28, "mint", 2)
    .glyph(90, 28, "server", "mint").text(90, 36, "Worker")
    .hotspot(2, 1, { id: "depth", label: "Waiting", value,
      detail: "Jobs still waiting for a worker. Excludes running jobs." })
    .build(),
};

if (!live) {
  process.stdout.write(await easel.render(board));
} else {
  const state = await easel.status(id);
  if (!state.ready || state.disposition === "dismissed") {
    console.log(state.reason ?? state.disposition);
  } else {
    const result = state.revision
      ? await easel.patch(id, { path: ["depth"], revision: state.revision, value })
      : await easel.draw(board);
    console.log(result.disposition, result.revision);
  }
}
```

On Homebrew, set `DECKD_BIN` to the absolute path of the installed CLI. The first two commands work
without a deck. To publish, enable `"easel": true` or `"console": true` in your settings, open the
deckd profile in Stream Deck and run the remaining commands.

```sh
export DECKD_BIN="$(command -v deckd)"
node queue.mjs > queue.png
deckd easel status
node queue.mjs 28
node queue.mjs 11
```

The counts above are examples. Feed the script a safe aggregate from your queue for real readings.
Tap the count for details. A patch keeps the original drawing, so use `draw` again if the artwork changes.
[Connect Claude Code or Codex](../../docs/easel.md#local-client-configuration) separately to use the same drawing model in chat.

Ink coordinates are integers across a 100 × 40 canvas. Each 20 × 20 cell maps to one physical key. Put a
hotspot on column 0–4 and row 0–1. Use a node's `child` to open a custom sketch or standard scene. Taps
only navigate. `value(x, y, nodeId)` keeps a reading attached to your own artwork when the node changes.

The builder accepts `line`, `arrow`, `path`, `curve`, `arc`, `rect`, `box`, `polygon`, `circle`, `dot`,
`text`, `badge`, `glyph`, `station`, `value` and raw `mark` calls. Pass a named color or `#RRGGBB`. Strokes
accept a final width of 1–6 physical pixels. Curves take the start, two control points and the end.
Arcs take the center, radius, start and clockwise sweep in degrees from three o'clock. You can also
pass a raw typed `Board` with `ink`, `nodes`, `edges`, `trace`, nested panels, samples and CloudWatch metric
descriptors. The [Easel guide](../../docs/easel.md) describes the available scenes and limits.

| Method | Result |
| --- | --- |
| `easel.status(id?)` | Read readiness, visibility and the optional board's revision and selection. |
| `easel.draw(board)` | Publish or replace a board. Omitting `purpose` requests library-only display. |
| `easel.patch(id, patch)` | Update one node path or the trace of a panel. Use the last revision to detect conflicts. |
| `easel.follow(id, after, seconds?)` | Wait once for navigation after a cursor. Default 8 seconds, maximum 15. |
| `easel.clear(id)` | Remove one board you own. |
| `easel.render(board)` | Get PNG bytes without publishing or running a query. |

Check `visible` before claiming a drawing is on screen. During a meeting `disposition` can be
`library_only`. Continue updating the same board. A rejected request throws `EaselError` with the
host's structured `response` when available. Re-read status after a revision conflict.

The host supplies `DECKD_BIN` and a namespace for each extension. Standalone scripts share the
Local namespace. Give each board a distinct ID and set `DECKD_BIN` or pass an absolute path to
`new Easel("/absolute/path/to/deckd")`. Keep credentials, personal data and raw logs off the deck.

## Gauges

A key can be a gauge drawn from any number your code keeps: a meter, a dial, a ring round a button, or vertical bars.
Give it `progress` from 0 to 1 (a share: 42% is 0.42, and a number well over 1 is refused as most likely a percent),
or `LOADING` while it cannot tell how far along it is, and deckd draws the rest.

```js
import { Back, LOADING, page, run, SPECTRUM, tile, Title } from "./deckd.mjs";

const build = { done: 42, total: 100 };

const meter = { id: "build", style: "meter", title: "BUILD" }; // the title, the percent set large, a bar, the bottom line
const disk = { style: "dial", title: "DISK", progress: 0.86, warnAt: 0.8, alertAt: 0.95 }; // amber from 80%, red from 95%
const upload = { title: "UPLOAD", icon: "cloud", progress: LOADING }; // on a button, a ring round its edge
const equalizer = { id: "equalizer", style: "levels", segments: true, colors: SPECTRUM, // blocks, green to red
  levels: [0.35, 0.6, 0.8, 0.55, 0.9, 0.7, 0.45, 0.3, 0.5, 0.65, 0.4, 0.25] };

const gauges = page("gauges", () => ({
  title: "GAUGES",
  keys: [{ ...meter, progress: build.done / build.total, subtitle: `${build.done} OF ${build.total}` }, disk, upload,
    equalizer],
}), {
  layout: [                                  // named over nine keys, the equalizer stands across them
    [Back,   Title, equalizer, equalizer, equalizer],
    [meter,  disk,  equalizer, equalizer, equalizer],
    [upload, null,  equalizer, equalizer, equalizer],
  ],
});

tile("open", () => ({ title: "GAUGES", icon: "list-checks", opens: gauges }));

run();
```

![The example's GAUGES page: BUILD at 42%, DISK amber past its warning level, UPLOAD loading, and an equalizer across nine keys](../../docs/media/sdk-gauges.png)

deckd eases a gauge from one value to the next, so one that changes in steps still moves smoothly: call `refresh()`
when the numbers change, or give the key `refresh: 1`. A meter's `reading` takes the percent's place ("1.2 GB"), and
`bars: [{ label: "TESTS", progress: 0.7 }, { label: "LINT", progress: 1, status: "done" }]` gives it two rows instead.
A `levels` key's `levels` are its bars from left to right; with `peaks: true` deckd keeps a cap at each bar's recent
highest and lets it fall. Name a `levels` key over a rectangle of a layout, on a page or on home, and its bars stand
across those keys. `colors` gives a gauge colours of its own, from empty to full, which deckd blends; `warnAt` and
`alertAt` win over them.

## What a key has

| | |
| --- | --- |
| `title`, `subtitle` | its words (two lines at most; deckd picks the size and never cuts a word) and its bottom line |
| `icon` | one of deckd's icons by name, such as `plus-circle` (the files in `internal/render/icons`) |
| `image` | a picture where the icon would go: a path (one that is not full, or `~/`, is next to your script), a `file:` URL, an https address, SVG markup, or PNG, JPEG or GIF bytes. An animated GIF plays at its own speed |
| `animation` | `{ frames: [...], fps: 12 }`: pictures shown in turn, which deckd plays, so they are smooth however busy Node is |
| `answer` | what a press that worked shows where the icon was, in place of deckd's check, with `onPress`'s word under it: a picture, or `{ frames: [...], fps }` deckd plays from its first frame |
| `style` | `"button"` (the default), `"number"` (title set large), `"note"` (information, no box), `"picture"` (an image or animation across the whole key), `"meter"`, `"dial"` or `"levels"` (gauges: see [Gauges](#gauges)); `"logo"` (the picture or icon large, about 96 px, the title as one line under it) |
| `status` | the key's colour, which means a state: `"idle"` (the default), `"your-turn"`, `"decide"`, `"busy"`, `"stuck"`, `"done"`, `"alert"`, `"warning"` |
| `dim`, `spin` | drawn at half brightness; its icon turning, for something running |
| `progress` | a gauge, from 0 to 1, or `LOADING`: a `"meter"` or `"dial"` fills to it, a `"button"` draws it round its edge |
| `reading`, `bars` | a meter's words in place of the percent (`"1.2 GB"`); its rows in place of its reading and bar, two at most: `[{ label: "TESTS", progress: 0.7 }]` |
| `warnAt`, `alertAt` | the gauge turns amber, then red, at or above these (0 to 1) |
| `colors` | the gauge's own colours, `"#rrggbb"`, empty to full (bottom to top on levels), blended; `SPECTRUM` runs green to red |
| `levels`, `segments`, `peaks` | a `"levels"` key's bars from 0 to 1, left to right; drawn as blocks, as an LED meter's; with a cap at each bar's recent highest |
| `opens` | a tap opens one of your pages: what `page(...)` returns |
| `link`, `copy` | a tap opens an https address, or puts text on the clipboard |
| `chat` | a tap brings a chat's Terminal tab forward: a chat from `deck.chats`, or its `id` |
| `onPress` | a tap runs it; it may return a word for the key, or a promise of one, shown unless the press changed the key itself (then the change is the answer) |
| `onHold` | a one-second hold runs it: for anything that changes something. deckd refuses it on a tap, whatever your code says |
| `onDoubleTap` | two taps in a row run it, in place of `onPress` twice; it may return a word. deckd waits a moment after a tap on a key with one, so its `onPress` runs that much later |
| `holdFor` | how long the hold takes, in seconds: 1 when not given, 5 at most |
| `refresh` | draw the key again every so many seconds, for a key that shows time passing |
| `id` | what the key is about, unique on its page: a tile's is its name, and a page key's is made from its title when not given (`MERGE #12` is `merge-12`). Give `id` to a key whose words change but whose subject does not, or the other way round: deckd ignores taps on a place for a moment when its key's id changes |

A tap does one thing: `opens`, `link`, `copy`, `chat` or `onPress`. A name that is not in the table makes the key show TILE
FAILED, and deckd's log names the ones that are. `png(width, height, pixels)` makes PNG bytes from RGBA pixels,
enough to draw a picture in plain JavaScript.

Draw pictures at deckd's sizes: `KEY` (144) square for a whole key, `ICON` (58) for a button's picture, or
`ICON_WITH_LINE` (46) when it has a bottom line, and `block(wide, tall)` for one across several keys and the gaps
between them, `{ width: 468, height: 468 }` for 3 x 3. A Stream Deck MK.2 shows a key at half those sizes, so keep
lines at least 2 px wide.

## What a key reads

`deck`, which every draw gets, holds what deckd sees: the same values deckd's own keys are drawn from.

```js
import { run, tile } from "./deckd.mjs";

tile("meeting", (deck) => ({
  title: deck.call.mic === "off" ? "MUTED" : deck.call.inCall ? "IN A CALL" : "NO CALL",
  subtitle: deck.granola.recording ? "RECORDING" : "",
  icon: "users",
}));

run();
```

In a Meet call with the mic off and Granola recording, with the key in the middle of home:

![Home in a Meet call with the mic off and Granola recording: the example's key says MUTED and RECORDING](../../docs/media/sdk-reads.png)

| `deck.` | |
| --- | --- |
| `chats`, `waitingChats` | the Claude Code chats, and those that wait on you: `id`, `name`, `state`, `status`, `waiting`, `since`, `folder`, `repo` |
| `pullRequests` | `repo`, `number`, `title`, `link`, `open`, `checks`, `review`, `ready` |
| `commands` | the commands chats offered you, newest chat first: `id`, `chat` (its id), `kind`, `verb`, `text`, `ready` (a hold on deckd's key would run it now) and `why` (what stops it) |
| `usage` | Claude's use in percent: `fiveHour` and `week` (`null` when not known), `fiveHourResets`, `weekResets` |
| `aws` | `signedIn`, `until`, `unsure` |
| `call` | `app`, `inCall`, `link`, `mic`, `camera`, `hand`, `sharing`, `canLeave`, `since`, `problem` |
| `granola` | `installed`, `canTell`, `recording`, `since` |
| `slack` | `running`, `badge` |
| `badges` | the Dock badges of the apps the deck has keys for, by the app's name: `running`, `label`, `count` |
| `tabs` | `browser`, `id`, `title`, `link`, `front`, `pinned` |
| `meetings` | the next day's meetings: `title`, `start`, `end`, `link` |
| `mac` | `micKnown`, `micMuted`, `awakeUntil` |
| `page` | the page on show |

Times are `Date`s, or `null`. [The protocol](../../docs/protocol.md#state) says what each value means.

## When keys are drawn

Every key is drawn again when deckd's state changes, after any press, every `refresh` seconds for a key that has it,
and when you call `refresh()`; only keys that changed go to deckd. `onStart(fn)` runs `fn` once `settings` holds
your settings, before the first keys, and waits for it when it is async. `every(60_000, fn)` runs `fn` every 60 seconds
from then on, then draws the keys again: the place to fetch data from elsewhere. A draw cannot be async, as it is read
on every draw: one that is fails when the tile or page is made. `ICONS` lists deckd's icons, and a key's `icon` is
typed to them; a name not there is drawn when it is one of yours in `~/.config/deckd/icons`, and logged once with the
nearest of deckd's. In `deckd preview` a press runs none of your code (the key says DRY RUN), unless it was started
with `-live` or `-live-extensions`. A key
whose code throws shows TILE FAILED (a page, PAGE FAILED), and the error goes to deckd's log.

## TypeScript

You can save the [first page](#your-first-page) as `tests.mts` instead of `tests.mjs`. Keep the
`./deckd.mjs` import. TypeScript resolves it to `deckd.d.mts`. With TypeScript installed, compile
from the project folder and keep the extension command pointed at the emitted `tests.mjs`.

```sh
tsc --strict --target es2022 --module nodenext tests.mts
```

For a typed gauge, return a `Key` and use `LOADING` until a suite reports a total.

```ts
import { LOADING, type Key } from "./deckd.mjs";

type Suite = { name: string; done: number; total: number };
const gauge = (s: Suite): Key => ({
  id: s.name, title: s.name, style: "dial",
  progress: s.total > 0 ? s.done / s.total : LOADING,
});
```

## Testing your extension

Save `tests.test.mjs` next to the first page. Run `node --test tests.test.mjs` from your project.
[The harness](testing.mjs) starts the extension in memory, draws its keys and dispatches actions
without connecting to a Stream Deck.

```js
import assert from "node:assert/strict";
import { test } from "node:test";
import { load } from "./testing.mjs";

test("Tests opens a dashboard that can yield to a call", async () => {
  const ext = await load("./tests.mjs");
  try {
    assert.equal(ext.tile("open").title, "Tests");
    const p = ext.page("tests");
    assert.equal(p.key("API").style, "dial");
    assert.equal(p.key("Done").style, "meter");
    await ext.press(p.key("Replay"));
    ext.lifecycle("suspend", "tests", {}, "call");
    ext.lifecycle("resume", "tests", {}, "call");
    assert.equal(ext.page("tests").failed, false);
  } finally {
    ext.close();
  }
});
```

Pass a synthetic [state snapshot](../../docs/protocol.md#state) as the second argument of `ext.tile`
or `ext.page`. Use `ext.press(key, { hold: true })` to simulate a hold and `ext.tick()` to fire
`every()` callbacks. [Testing types](testing.d.mts) describe the full API. The harness keeps the
extension's Easel client offline. To test RPC separately, pass a fake CLI path to `new Easel(path)`.

## Examples

- [`examples/counter.mjs`](examples/counter.mjs): a count, a page, a tap and a hold.
- [`examples/cache.mjs`](examples/cache.mjs) draws a two-route cache map with a custom gauge, a drill-down
  and a reading that can change in place. Run `node examples/cache.mjs > cache.png` to preview offline.
  Add `--draw` to publish the synthetic sample, then `--update` to change the miss timing.

From the repository root, run `node --test sdk/typescript/*.test.mjs` for the SDK test suite.
If you have TypeScript installed, run `tsc --strict --noEmit --target es2022 --module nodenext api.test.mts`
from this folder to check the public declarations without additional packages.
