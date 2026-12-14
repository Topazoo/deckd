// Keys for deckd, the Stream Deck program, written in JavaScript or TypeScript, declared the way the deck shows them.
//
// A key is an object: what it shows (title, subtitle, icon, image, animation...) and what a press does (opens, link
// or copy for a tap that goes somewhere, onPress for a tap that runs your code, onHold for a one-second hold). A page
// is a function returning its title and keys. deckd runs your file and talks to it in JSON on its standard input and
// output; this module does that, so you write the keys:
//
//   import { tile, page, run } from "./deckd.mjs";
//
//   const counter = page("counter", (deck) => ({
//     title: "COUNTER",
//     subtitle: `${deck.waitingChats.length} CHATS WAIT`,
//     keys: [                                   // after BACK and the title, in order
//       { title: "ADD ONE", icon: "plus-circle", onPress: () => { count++; return "ADDED"; } },
//       { title: "RESET", icon: "clock-counter-clockwise", onHold: () => { count = 0; } },
//     ],
//   }));
//
//   tile("count", () => ({ title: String(count), subtitle: "COUNTED", style: "number", opens: counter }));
//
//   run();
//
// Node 20 or later, and nothing else. deckd.d.mts has the types for TypeScript. The Python library (sdk/python) and
// package deck in Go use the same names.

import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readdirSync, realpathSync, renameSync, statSync, unlinkSync, utimesSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve as resolvePath } from "node:path";
import { fileURLToPath } from "node:url";
import { createInterface } from "node:readline";
import { deflateSync } from "node:zlib";

const PROTOCOL = 1;
export const SDK_VERSION = "0.3.0";
export const STYLES = { button: "", number: "count", note: "label", picture: "picture", meter: "meter", dial: "dial", levels: "levels", logo: "logo" };
export const STATUSES = { idle: "", "your-turn": "turn", decide: "decide", busy: "work", stuck: "stall", done: "ok", alert: "notice", warning: "warn" };
const KEY_FIELDS = ["title", "subtitle", "icon", "image", "animation", "answer", "style", "status", "dim", "spin", "opens", "link",
  "copy", "chat", "onPress", "onHold", "onDoubleTap", "holdFor", "refresh", "id", "progress", "reading", "bars", "warnAt", "alertAt",
  "colors", "levels", "segments", "peaks"];
const BAR_FIELDS = ["label", "progress", "reading", "status"];
const COLOR = /^#[0-9a-fA-F]{6}$/;

/** A gauge's progress while it cannot tell how far along it is: a stretch slides along the bar or arc, or travels
 * round a button's edge. */
export const LOADING = "loading";
/** An equalizer's colours from the bottom up, green to red, for a gauge's colors. */
export const SPECTRUM = ["#22b83a", "#9ccc1e", "#f2c21c", "#f07a1a", "#e8321e"];

/** Sizes to draw pictures at, in deckd's pixels: a key is KEY square (a Stream Deck MK.2 shows it at half that), the
 * picture place on a button ICON square, or ICON_WITH_LINE with a bottom line, and keys stand GAP apart. */
export const KEY = 144, ICON = 58, ICON_WITH_LINE = 46, GAP = 18;
/** The size of a picture across wide x tall keys and the gaps between them, in pixels. */
export function block(wide, tall) {
  return { width: wide * KEY + (wide - 1) * GAP, height: tall * KEY + (tall - 1) * GAP };
}

/** deckd's own icons by name (internal/render/icons; a test keeps the two the same). A key's icon may also be one of
 * your own in ~/.config/deckd/icons, so a name not here is sent, and logged once with the nearest. */
export const ICONS = Object.freeze([
  "app-window", "arrow-left", "arrow-square-out", "arrow-up-right", "book-open-text", "browsers", "caret-double-left",
  "caret-double-right", "caret-right", "chat-circle", "chat-circle-dots", "chat-circle-text", "chats-circle",
  "check-circle", "circle-notch", "clock-counter-clockwise", "cloud", "coffee", "copy", "dots-three-outline",
  "file-text", "folder-simple", "gear", "git-branch", "git-merge", "git-pull-request", "github-logo", "globe",
  "hand-grabbing", "hand-palm", "hash", "hourglass-medium", "key", "lifebuoy", "link", "list-checks", "lock-key",
  "microphone", "microphone-slash", "monitor-arrow-up", "notebook", "phone-x", "plus-circle", "question", "receipt",
  "robot", "shield-check", "slack-logo", "sparkle", "stack", "terminal", "terminal-window", "ticket", "users",
  "video-camera", "video-camera-slash", "warning", "x-circle"
]);

const OVER = 1.05; // the most a share may be over 1 and still be taken as 1

/** v as a share from 0 to 1. A little over 1 (rounding, a count past its total) is 1, and below 0 is 0; more than OVER
 * is refused with a hint, since it is most likely a percent (42 for 0.42). A level (a bar of a levels key) is a signal
 * that may run over: any number outside is taken as the nearer end. Not a number (NaN) is 0. */
function share(v, what, level = false) {
  if (typeof v !== "number") throw new Error(`${what} ${JSON.stringify(v)}: a number from 0 to 1`);
  if (!level && v > OVER) throw new Error(`${what} ${v}: a share from 0 to 1, so ${v}% is ${v / 100}`);
  return Number.isNaN(v) ? 0 : Math.min(Math.max(v, 0), 1);
}

/** A key's gauge as its face carries it: progress (a 0 that is a gauge's value is kept), reading, bars, the levels it
 * turns at, its colours and a levels key's bars. */
function gauge(k, keyId) {
  const out = {};
  if (k.progress === LOADING) out.progress = LOADING;
  else if (k.progress !== undefined && k.progress !== null) out.progress = share(k.progress, `${keyId}: progress`);
  if (k.reading !== undefined && k.reading !== null) out.reading = str(k.reading);
  if (k.bars) {
    if (k.bars.length > 2) throw new Error(`${keyId}: bars: ${k.bars.length}, a meter has two at most`);
    out.bars = k.bars.map((b, i) => {
      check(b || {}, BAR_FIELDS, `${keyId}: bar ${i + 1}`);
      if (b.status !== undefined && !(b.status in STATUSES)) throw new Error(`${keyId}: bar ${i + 1}: status ${JSON.stringify(b.status)} is one of ${Object.keys(STATUSES).join(", ")}`);
      return { label: str(b.label), progress: share(b.progress, `${keyId}: bar ${i + 1}: progress`),
        ...drop({ reading: str(b.reading), lane: b.status ? STATUSES[b.status] : "" }) };
    });
  }
  for (const [name, field] of [["warnAt", "warnAt"], ["alertAt", "alertAt"]]) {
    if (k[name] !== undefined && k[name] !== null) out[field] = share(k[name], `${keyId}: ${name}`);
  }
  if (k.colors !== undefined && k.colors !== null) {
    const colors = typeof k.colors === "string" ? [k.colors] : [...k.colors];
    const bad = colors.find((c) => typeof c !== "string" || !COLOR.test(c));
    if (bad !== undefined) throw new Error(`${keyId}: colors: ${JSON.stringify(bad)} is not a colour as #rrggbb`);
    if (colors.length > 8) throw new Error(`${keyId}: colors: ${colors.length}, eight at most`);
    out.colors = colors;
  }
  if (k.levels) {
    if (k.levels.length > 64) throw new Error(`${keyId}: levels: ${k.levels.length} bars, 64 at most`);
    out.levels = [...k.levels].map((v) => share(v, `${keyId}: levels`, true));
  }
  return { ...out, ...drop({ segments: !!k.segments, peaks: !!k.peaks }) };
}
const PAGE_FIELDS = ["title", "subtitle", "keys", "stay"];
const PAGE_EVENTS = ["onShow", "onHide", "onSuspend", "onResume"];
const NAME = /^[a-z0-9][a-z0-9-]{0,31}$/;
const INLINE = 48 << 10; // a picture this small goes in the message; a bigger one goes in a file
const PICTURE_FILE = /^[0-9a-f]{24}\.(png|gif|jpeg|svg)(\.\d+\.part)?$/; // what _picture writes, and nothing else
const HERE = dirname(resolvePath(process.argv[1] ?? ".")); // the extension's own folder
const PICTURE_KEEP = 24 * 3600 * 1000; // how long a picture file stays unused, in milliseconds: one in use is touched when sent

/** Writes a line to deckd's log (standard error, which deckd keeps). */
export function log(...parts) {
  process.stderr.write(parts.map(String).join(" ") + "\n");
}

const CRC_TABLE = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});

/** The CRC-32 a PNG chunk ends with (zlib's crc32 is only in Node 20.15 and later). */
function crc32(bytes) {
  let c = 0xffffffff;
  for (const b of bytes) c = CRC_TABLE[(c ^ b) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

/** PNG bytes of a picture width x height from its pixels, R, G, B, A row by row: enough to draw in plain JavaScript. */
export function png(width, height, pixels) {
  const px = Uint8Array.from(pixels);
  if (px.length !== width * height * 4) {
    throw new Error(`${px.length} bytes of pixels for ${width} x ${height}: want ${width * height * 4}`);
  }
  const rows = Buffer.alloc(height * (width * 4 + 1));
  for (let y = 0; y < height; y++) {
    rows[y * (width * 4 + 1)] = 0;
    Buffer.from(px.buffer, px.byteOffset + y * width * 4, width * 4).copy(rows, y * (width * 4 + 1) + 1);
  }
  const chunk = (kind, data) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(kind, "ascii"), data]);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(crc32(body));
    return Buffer.concat([len, body, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr.set([8, 6, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk("IHDR", ihdr),
    chunk("IDAT", deflateSync(rows, { level: 9 })), chunk("IEND", Buffer.alloc(0))]);
}

/** The tiles and pages of one extension, and its conversation with deckd. The module's functions use one made for you. */
export class Extension {
  constructor() {
    this.tiles = new Map(); // name -> draw
    this._more = []; // the tiles MORE lists
    this._replaces = {}; // tile -> the home key whose spot it takes
    this.pages = new Map(); // name -> draw
    this._pageOptions = new Map();
    this._suspended = new Set();
    this._startingPages = new Map();
    this._capabilities = undefined;
    this.easel = new Easel(undefined, this);
    this.settings = {}; // this extension's settings, from deckd's settings file
    this.name = ""; // its name in deckd's settings: the prefix of its tiles in the grid
    this._starts = [];
    this._every = []; // [ms, fn] from every()
    this._timers = []; // each every()'s next run, cleared when deckd stops the extension
    this._closed = false; // deckd stopped it: nothing more starts
    this._out = process.stdout;
    this._version = "";
    this._deck = deckOf({});
    this._sent = new Map(); // what was last sent for each tile and page
    this._open = new Set(); // pages on show, as "name\u0000id"
    this._handlers = new Map(); // key id -> { press, hold }, from what was drawn last
    this._drawn = new Map(); // each tile and page -> the key ids it drew last, to let go of a closed page's handlers
    this._due = new Map(); // what to draw again -> when (ms)
    this._cache = "";
    this._running = false;
    this._timer = null;
    this._home = null; // home's rows as given to home(), resolved for the manifest
    this._pageLayouts = new Map(); // page name -> its layout, as deckd's names
  }

  /** Report the features negotiated at initialization, without exposing a mutable host capability set. */
  get capabilities() { return new Set(this._capabilities); }

  /** Puts a key on home, where deckd's settings grid names it "<extension>:<name>"; draw works it out each time.
   * What it returns stands for the tile in home(...). */
  tile(name, draw, options = {}) {
    notAsync(draw, `tile ${name}`);
    const { replaces } = options;
    if (replaces !== undefined && !(replaces instanceof Place && (replaces.on === "home" || replaces.on === "both"))) {
      throw new Error(`tile ${name}: replaces is one of deckd's home keys, such as Plans, or Blank`);
    }
    const n = this._newName(name, this.tiles);
    this.tiles.set(n, draw);
    if (replaces) this._replaces[n] = replaces.name; // its spot on the home deckd lays out
    if (options.more) this._more.push(n); // MORE lists it too, after MORE's own keys
    return new Tile(n);
  }

  /** Logs an icon name that is not deckd's, once, with the nearest of deckd's: it may be one of yours. */
  _noteIcon(keyId, icon) {
    if (!icon || ICONS.includes(icon) || (this._iconsNoted ??= new Set()).has(icon)) return;
    this._iconsNoted.add(icon);
    let best = "", bestD = Infinity;
    for (const n of ICONS) {
      const d = editDistance(String(icon), n);
      if (d < bestD) [best, bestD] = [n, d];
    }
    const hint = bestD <= Math.max(2, String(icon).length / 3) ? ` Did you mean ${best}?` : "";
    log(`${keyId}: icon ${JSON.stringify(icon)} is not one of deckd's; it shows if it is one of yours in ~/.config/deckd/icons.${hint}`);
  }

  _byHand() {
    const script = process.argv[1] ? resolveScript(process.argv[1]) : "your-file.mjs";
    const base = script.split("/").pop();
    const name = extensionName(base.replace(/\.[^.]*$/, ""));
    const tiles = [...this.tiles.keys()].map((t) => `${name}:${t}`).join(", ") || "none";
    const pages = [...this.pages.keys()].join(", ") || "none";
    return `${base} is a deckd extension; deckd runs it. In ~/.config/deckd/config.json:\n` +
      `  "extensions": {"${name}": ${JSON.stringify({ command: [stableProgram(process.execPath, "node"), script] })}}\n` +
      `Tiles: ${tiles}. Pages: ${pages}.`;
  }

  /** Makes a page; what it returns is what a key's opens takes, and .with({...}) opens it for one of many things.
   * options.layout, three rows of five as the deck shows them, puts keys where you want them: the key objects the
   * page draws, Back, Title, Blank for a key left empty, and null for a spot its other keys fill in order. */
  page(name, draw, options = {}) {
    notAsync(draw, `page ${name}`);
    const n = this._newName(name, this.pages);
    check(options, ["layout", "onCall", ...PAGE_EVENTS], `page ${name}`);
    const { layout, onCall } = options;
    if (onCall !== undefined && onCall !== "yield") throw new Error(`page ${name}: onCall must be "yield"`);
    for (const key of PAGE_EVENTS) {
      if (options[key] !== undefined && typeof options[key] !== "function") throw new Error(`page ${name}: ${key} needs a function`);
    }
    if (layout !== undefined) this._pageLayouts.set(n, pageLayout(n, layout));
    this._pageOptions.set(n, { ...options });
    this.pages.set(n, draw);
    return new Opening(n, {});
  }

  /** Lays home out in code: three rows of five, as the deck shows them, of deckd's own keys (Chats, Mic...), this
   * extension's tiles (what tile(...) returned), named("focus:timer") for any other key, and null for a key left
   * empty. deckd's settings win when they lay home out too. */
  home(rows) {
    this._home = checkRows("home", rows).map((row) => row.map((v) => {
      if (v === null || v === undefined) return null;
      if (v instanceof Place && (v.on === "home" || v.on === "both")) return v;
      if (v instanceof Tile && this.tiles.has(v.name)) return v;
      throw new Error(`home: ${describe(v)} is not one of deckd's home keys, a tile of this extension, named(...) or null`);
    }));
  }

  /** The layouts for deckd's manifest: home's, with this extension's tiles by their names in the grid, and its
   * pages'; undefined with none. */
  _layouts() {
    const out = {};
    if (this._home) {
      out.home = this._home.map((row) => row.map((v) => (v === null ? "blank" : v instanceof Tile ? `${this.name}:${v.name}` : v.name)));
    }
    for (const [n, rows] of this._pageLayouts) out[n] = rows;
    return Object.keys(out).length ? out : undefined;
  }

  /** Runs fn once deckd has started the extension and its settings are known, before any key is drawn. */
  /** Runs fn every ms milliseconds from when deckd starts the extension, then draws the keys again: for data from
   * elsewhere, kept for the draws to return. fn may be async; one that fails is logged, and runs again at its next
   * time. */
  every(ms, fn) {
    if (!(typeof ms === "number" && ms >= 1000)) throw new Error(`every(${ms}): once a second at most`);
    if (ms > 2147483647) throw new Error(`every(${ms}): at most 2147483647 ms (24.8 days), the longest timer Node keeps`);
    this._every.push([ms, fn]);
  }

  /** Runs fn, then again ms after that run ends, until deckd stops the extension: runs never overlap, as a slow fetch
   * would otherwise start another each time. */
  _loopEvery(i, ms, fn) {
    const next = async () => {
      await this._runEvery(fn);
      if (!this._closed) this._timers[i] = setTimeout(next, ms);
    };
    next();
  }

  async _runEvery(fn) {
    try {
      await fn();
    } catch (e) {
      log(`every failed: ${e && e.stack || e}`);
    }
    this.refresh();
  }

  onStart(fn) {
    this._starts.push(fn);
  }

  _newName(raw, taken) {
    if (!NAME.test(raw)) throw new Error(`${JSON.stringify(raw)}: a name is lower-case letters, digits and dashes, 32 at most`);
    if (taken.has(raw)) throw new Error(`${JSON.stringify(raw)} is named twice`);
    return raw;
  }

  /** Runs the extension until deckd stops it. Standard output is deckd's alone from here: console.log writes to
   * standard error, which deckd keeps in its log. */
  run({ version = "", input = process.stdin, output = null } = {}) {
    if (input === process.stdin && !process.env.DECKD_PROTOCOL) { // run by hand: say what it is, and how deckd runs it
      process.stderr.write(this._byHand() + "\n");
      return Promise.resolve();
    }
    if (output === null) {
      output = process.stdout;
      console.log = (...a) => log(...a);
      console.info = console.log;
    }
    this._out = output;
    this._version = version;
    this._timer = setInterval(() => this._tick(), 250);
    const lines = createInterface({ input, crlfDelay: Infinity });
    lines.on("line", (line) => {
      if (!line.trim()) return;
      let msg;
      try {
        msg = JSON.parse(line);
      } catch {
        log("deckd sent a line that is not JSON");
        return;
      }
      this._handle(msg);
    });
    return new Promise((resolve) => lines.on("close", () => {
      this._running = false;
      this._closed = true;
      this._endPages();
      clearInterval(this._timer);
      for (const t of this._timers) clearTimeout(t);
      resolve();
    }));
  }

  /** Draws every tile and every page on show again now: call it when your data changes. */
  refresh() {
    if (this._running) this._drawAll();
  }

  _handle(msg) {
    const params = msg.params || {};
    switch (msg.method) {
      case "initialize": {
        const caps = this._capabilities = new Set(Array.isArray(params.capabilities) ? params.capabilities : []);
        const policies = new Map();
        let lifecycle = false, suspend = false;
        for (const [page, options] of this._pageOptions) {
          if (options.onCall) policies.set(page, { onCall: options.onCall });
          if (options.onSuspend || options.onResume) suspend = true;
          if (options.onShow || options.onHide) lifecycle = true;
        }
        // A page that requires call protection must never silently open on an older host.
        const missing = policies.size && !caps.has("pagePolicies") ? "pagePolicies"
          : suspend && !caps.has("pageLifecycle") ? "pageLifecycle" : "";
        if (missing) {
          this._write({ jsonrpc: "2.0", id: msg.id, error: { code: -32602, message: `Update deckd to support ${missing}` } });
          return;
        }
        this.name = params.name || "";
        for (const k of Object.keys(this.settings)) delete this.settings[k];
        Object.assign(this.settings, params.settings || {});
        this._cache = join(homedir(), ".deckd", "extensions", this.name || "extension");
        tidyPictures(this._cache);
        this._tidied = Date.now();
        this._reply(msg.id, drop({ protocol: PROTOCOL, version: this._version, sdkVersion: SDK_VERSION,
          pagePolicies: policies.size ? Object.fromEntries(policies) : undefined,
          pageLifecycle: caps.has("pageLifecycle") && !!(lifecycle || suspend || policies.size),
          tiles: [...this.tiles.keys()], replaces: Object.keys(this._replaces).length ? this._replaces : undefined, more: this._more, pages: [...this.pages.keys()],
          actions: [{ kind: "press", effect: "go" }, { kind: "hold", effect: "do" }, { kind: "doubletap", effect: "go" }],
          subscribe: SUBSCRIBE, layouts: this._layouts() }));
        break;
      }
      case "initialized":
        // onStart is awaited before the first draw: a client it connects is there when the keys are drawn, where
        // the first draw ran before an async onStart ended (customization review, E2).
        (async () => {
          for (const fn of this._starts) {
            try {
              await fn();
            } catch (e) {
              log(`onStart failed: ${e && e.stack || e}`);
            }
          }
          if (this._closed) return; // deckd stopped it while onStart ran
          this._running = true;
          for (const [method, params] of this._startingPages.values()) this._pageEvent(method, params, false);
          this._startingPages.clear();
          this._drawAll();
          this._every.forEach(([ms, fn], i) => this._loopEvery(i, ms, fn));
        })();
        break;
      case "state": // deckd sends it while an async onStart may still run: the first draw, after it, takes it
        this._deck = deckOf(params);
        if (this._running) this._drawAll();
        break;
      case "page/open":
      case "page/close":
      case "page/suspend":
      case "page/resume":
        this._pageEvent(msg.method, params);
        break;
      case "action/run":
        this._press(msg.id, params);
        break;
      case "shutdown":
        this._running = false;
        this._closed = true;
        this._endPages();
        this._reply(msg.id, null);
        break;
    }
  }

  _pageEvent(method, { page, id = "", reason = "" }, draw = true) {
    if (!this.pages.has(page)) return;
    const where = `${page}\u0000${id}`;
    const show = method === "page/open" || method === "page/resume";
    // During an async onStart a page can come and go before we can show it.
    if (!this._running && !this._closed) {
      if (show) this._startingPages.set(where, [method, { page, id, reason }]);
      else this._startingPages.delete(where);
      return;
    }
    let event;
    if (show) {
      if (this._closed) return;
      if (!this._open.has(where)) {
        event = this._suspended.delete(where) ? "onResume" : "onShow";
        this._open.add(where);
      }
    } else {
      const wasOpen = this._open.delete(where);
      if (method === "page/suspend") {
        if (!wasOpen) return;
        this._suspended.add(where);
        event = "onSuspend";
      } else {
        if (!wasOpen && !this._suspended.delete(where)) return;
        event = "onHide";
      }
      // No draw timers or stale presses may reach a suspended page.
      this._forgetPage(page, id);
    }
    const fn = event && this._pageOptions.get(page)?.[event];
    if (fn) {
      try {
        const args = id ? JSON.parse(id) : {};
        Promise.resolve(fn({ page, id, args, reason, deck: this._deck })).catch(() => log(`page ${page}: ${event} failed`));
      } catch {
        log(`page ${page}: ${event} failed`);
      }
    }
    if (show && draw) this._drawPage(page, id, true);
  }

  _endPages() {
    this._startingPages.clear();
    for (const key of [...this._open, ...this._suspended]) {
      const [page, id] = key.split("\u0000");
      this._pageEvent("page/close", { page, id, reason: "shutdown" });
    }
  }

  async _press(id, params) {
    if (params.dryRun) {
      this._reply(id, { ok: true, word: "DRY RUN" }); // deckd preview: none of your code runs
      return;
    }
    const pair = this._handlers.get(params.id || "");
    const fn = pair && { press: pair.press, hold: pair.hold, doubletap: pair.double }[params.kind];
    if (!fn) {
      this._reply(id, { ok: false, word: "GONE" }); // the key changed under the press
      return;
    }
    try {
      const got = await fn();
      this._reply(id, typeof got === "string" && got ? { ok: true, word: got } : { ok: true });
    } catch (e) {
      log(`${params.id}: the press failed: ${e && e.stack || e}`);
      this._reply(id, { ok: false, word: "FAILED" });
    }
    this._drawAll(); // what a press did may change what the keys show
  }

  _tick() {
    if (!this._running) return;
    const now = Date.now();
    for (const [what, when] of [...this._due]) {
      if (when > now) continue;
      this._due.delete(what);
      const [kind, name, id] = what.split("\u0000");
      if (kind === "tile") this._drawTile(name);
      else if (this._open.has(`${name}\u0000${id}`)) this._drawPage(name, id);
    }
  }

  _drawAll() {
    for (const name of this.tiles.keys()) this._drawTile(name);
    for (const where of [...this._open]) {
      const [name, id] = where.split("\u0000");
      this._drawPage(name, id);
    }
  }

  _drawTile(name) {
    const where = `tile\u0000${name}\u0000`;
    let keys;
    try {
      keys = [this._keyJSON(this.tiles.get(name)(this._deck), name, where)];
      this._drawn.set(where, [name]);
    } catch (e) {
      log(`tile ${name} failed: ${e && e.stack || e}`);
      keys = [{ face: { kind: "label", words: "TILE FAILED", state: name.toUpperCase(), lane: "notice" }, id: `${name}:failed` }];
    }
    this._sendIfNew(where, "tiles/set", { tile: name, keys });
  }

  _drawPage(name, id, force = false) {
    const draw = this.pages.get(name);
    if (!draw) return;
    const where = `page\u0000${name}\u0000${id}`;
    let params;
    try {
      const p = draw(this._deck, id ? JSON.parse(id) : {}) || {};
      check(p, PAGE_FIELDS, `page ${name}`);
      const ids = keyIds(name, p.keys || []);
      // A live page's key IDs can change. Forget handlers for keys that
      // disappeared before a later suspend or close.
      const old = this._drawn.get(where);
      if (old && (old.length !== ids.length || old.some((v, i) => v !== ids[i]))) this._forgetPage(name, id);
      this._drawn.set(where, ids);
      params = drop({ page: name, id, title: str(p.title) || name.toUpperCase(), state: str(p.subtitle), stay: p.stay ? true : undefined });
      params.keys = (p.keys || []).map((k, i) => this._keyJSON(k, ids[i], where));
    } catch (e) {
      this._forgetPage(name, id);
      log(`page ${name} failed: ${e && e.stack || e}`);
      params = drop({ page: name, id, title: "PAGE FAILED", state: name.toUpperCase() });
      params.keys = [];
    }
    this._sendIfNew(where, "page/set", params, force);
  }

  _keyJSON(k, keyId, where) {
    k = k || {};
    check(k, KEY_FIELDS, keyId);
    const style = k.style || "button";
    const status = k.status || "idle";
    if (!(style in STYLES)) throw new Error(`${keyId}: style ${JSON.stringify(style)} is one of ${Object.keys(STYLES).join(", ")}`);
    if (!(status in STATUSES)) throw new Error(`${keyId}: status ${JSON.stringify(status)} is one of ${Object.keys(STATUSES).join(", ")}`);
    const holdFor = k.holdFor || 0;
    if (holdFor < 0 || holdFor > 5) throw new Error(`${keyId}: holdFor ${holdFor}: 0 to 5 seconds`);
    const taps = ["opens", "link", "copy", "chat", "onPress"].filter((n) => k[n]);
    if (taps.length > 1) throw new Error(`${keyId}: a tap does one thing, but it has ${taps.join(" and ")}`);
    this._noteIcon(keyId, k.icon);
    const face = { ...drop({ kind: STYLES[style], icon: k.icon, words: str(k.title), state: str(k.subtitle), lane: STATUSES[status],
      dim: !!k.dim, spin: !!k.spin }), ...gauge(k, keyId) };
    if (k.animation) {
      const frames = k.animation.frames || [];
      if (!frames.length) throw new Error(`${keyId}: an animation needs frames`);
      face.frames = frames.map((f) => this._picture(f, false));
      face.fps = k.animation.fps || 10;
    } else if (k.image) {
      face.image = this._picture(k.image, true);
    }
    const id = str(k.id) || keyId;
    const key = { face, id };
    if (k.answer) { // what a press that worked shows where the icon was, in place of deckd's check
      if (k.answer.frames) {
        if (!k.answer.frames.length) throw new Error(`${keyId}: an answer's animation needs frames`);
        key.answer = { frames: k.answer.frames.map((f) => this._picture(f, false)), fps: k.answer.fps || 10 };
      } else {
        key.answer = { image: this._picture(k.answer, true) };
      }
    }
    if (k.opens) {
      if (!(k.opens instanceof Opening)) throw new Error(`${keyId}: opens is what page(...) returns`);
      key.tap = drop({ kind: "page", page: k.opens.name, id: Object.keys(k.opens.args).length ? JSON.stringify(k.opens.args, Object.keys(k.opens.args).sort()) : "" });
      face.mark = "page";
    } else if (k.link) {
      key.tap = { kind: "open", link: String(k.link) };
      face.mark = "out";
    } else if (k.copy) {
      key.tap = { kind: "copy", text: String(k.copy) };
    } else if (k.chat) { // a chat from deck.chats, or its id: deckd finds its tab
      key.tap = { kind: "chat", id: typeof k.chat === "string" ? k.chat : String(k.chat.id) };
      face.mark = "out";
    } else if (k.onPress) {
      key.tap = { kind: "press", id: keyId };
    }
    if (k.onDoubleTap) key.doubleTap = { kind: "doubletap", id: keyId }; // deckd waits a moment after a tap for a second
    if (k.onHold) {
      key.hold = { kind: "hold", id: keyId };
      if (holdFor) key.holdMs = Math.round(holdFor * 1000);
      if (!face.state) {
        const secs = holdFor || 1;
        face.state = `HOLD ${secs} SECOND${secs === 1 ? "" : "S"}`;
      }
    }
    this._handlers.set(keyId, { press: k.onPress || null, hold: k.onHold || null, double: k.onDoubleTap || null });
    if (k.refresh) {
      const when = Date.now() + k.refresh * 1000;
      this._due.set(where, Math.min(this._due.get(where) ?? Infinity, when));
    }
    return key;
  }

  _sendIfNew(what, method, params, force = false) {
    const text = JSON.stringify(params);
    if (!force && this._sent.get(what) === text) return;
    this._sent.set(what, text);
    this._write({ jsonrpc: "2.0", method, params });
  }

  _reply(id, result) {
    this._write({ jsonrpc: "2.0", id, result });
  }

  _write(msg) {
    this._out.write(JSON.stringify(msg) + "\n");
  }

  /** The address deckd reads a picture from: a full path, ~/ or https:// as it is, and any other path next to the
   * extension's script; a file: URL as its path; SVG markup and bytes as a data: address when small and inline, else
   * as a file in this extension's own folder, named by what is in it. */
  _picture(p, inline) {
    if (p instanceof URL && p.protocol === "file:") p = fileURLToPath(p);
    if (typeof p === "string") {
      const head = p.trimStart().slice(0, 512);
      if (head.startsWith("<svg") || (head.startsWith("<?xml") && head.includes("<svg"))) p = new TextEncoder().encode(p.trim());
      else if (p && !/^(\/|~|data:|frames:)/.test(p) && !p.includes("://")) return join(HERE, p);
      else return p;
    }
    if (!(p instanceof Uint8Array)) throw new Error(`a picture is a path, an address, SVG markup or bytes, not ${typeof p}`);
    const data = Buffer.from(p.buffer, p.byteOffset, p.byteLength);
    const svg = data.subarray(0, 512).toString("utf8").trimStart().startsWith("<svg") || data.subarray(0, 5).toString("ascii") === "<?xml";
    const kind = svg ? "svg" : data.subarray(0, 4).toString("ascii") === "GIF8" ? "gif" : data[0] === 0xff && data[1] === 0xd8 ? "jpeg" : "png";
    if (inline && data.length <= INLINE) return `data:image/${svg ? "svg+xml" : kind};base64,${data.toString("base64")}`;
    mkdirSync(this._cache, { recursive: true, mode: 0o700 });
    const path = join(this._cache, `${createHash("sha256").update(data).digest("hex").slice(0, 24)}.${kind}`);
    if (!existsSync(path)) {
      if (Date.now() - (this._tidied ?? 0) > 3600 * 1000) { // a long run that keeps drawing new frames tidies too
        this._tidied = Date.now();
        tidyPictures(this._cache);
      }
      const tmp = `${path}.${process.pid}.part`;
      writeFileSync(tmp, data, { mode: 0o600 });
      renameSync(tmp, path);
    } else {
      try {
        utimesSync(path, new Date(), new Date()); // in use: tidyPictures keeps it
      } catch { /* gone meanwhile: written again next time */ }
    }
    return path;
  }

  /** Lets go of a closed page's last JSON, its refresh, and the handlers of the keys it drew that no tile or open page
   * drew too: an entry for each page id ever opened stayed for the run (growth review of 2026-12-12, S6). */
  _forgetPage(name, id) {
    const where = `page\u0000${name}\u0000${id}`;
    this._sent.delete(where);
    this._due.delete(where);
    const ids = this._drawn.get(where) || [];
    this._drawn.delete(where);
    const kept = new Set([...this._drawn.values()].flat());
    for (const k of ids) if (!kept.has(k)) this._handlers.delete(k);
  }
}

/** A page a key opens: what page(...) returns, or that .with({...}) for one of many things. */
export class Opening {
  constructor(name, args) {
    this.name = name;
    this.args = args;
  }

  with(args) {
    for (const [k, v] of Object.entries(args)) {
      if (typeof v !== "string" && typeof v !== "number" && typeof v !== "boolean") {
        throw new Error(`a page's arguments are words and numbers, not ${k}: ${typeof v}`);
      }
    }
    return new Opening(this.name, { ...args });
  }
}

/** A draw is called on every draw and must return a key at once: an async one drew an empty key, with no word. */
function notAsync(draw, owner) {
  if (typeof draw === "function" && draw.constructor && draw.constructor.name === "AsyncFunction") {
    throw new Error(`${owner}: a draw cannot be async: fetch in onStart or every(), keep the value, return it here`);
  }
}

/** How many letters to change, add or drop to turn a into b. */
function editDistance(a, b) {
  const row = Array.from({ length: b.length + 1 }, (_, j) => j);
  for (let i = 1; i <= a.length; i++) {
    let prev = row[0];
    row[0] = i;
    for (let j = 1; j <= b.length; j++) {
      const here = row[j];
      row[j] = Math.min(row[j] + 1, row[j - 1] + 1, prev + (a[i - 1] === b[j - 1] ? 0 : 1));
      prev = here;
    }
  }
  return row[b.length];
}

function resolveScript(p) {
  return p.startsWith("/") ? p : `${process.cwd()}/${p}`;
}

function check(obj, allowed, owner) {
  for (const name of Object.keys(obj)) {
    if (!allowed.includes(name)) throw new Error(`${owner}: ${name} is not something it has. It may have ${allowed.join(", ")}`);
  }
}

/** One of deckd's own keys in a layout: Back and Title on a page, the home keys (Chats, Mic, More...) on home, Blank
 * on either. named("focus:timer") is any other home key, by the name deckd's settings grid gives it. */
export class Place {
  constructor(name, on) {
    this.name = name;
    this.on = on; // "page", "home" or "both"
    Object.freeze(this);
  }
}

/** A tile of this extension, as tile(...) returns it, for home(...). */
export class Tile {
  constructor(name) {
    this.name = name;
    Object.freeze(this);
  }
}

export const Back = new Place("back", "page");
export const Title = new Place("title", "page");
export const Blank = new Place("blank", "both");
export const Chats = new Place("chats", "home");
export const AllChats = new Place("allchats", "home");
export const NewChat = new Place("newchat", "home");
export const AWS = new Place("aws", "home");
export const Commands = new Place("commands", "home");
export const Plans = new Place("plans", "home");
export const PRs = new Place("prs", "home");
export const Usage = new Place("usage", "home");
export const Slack = new Place("slack", "home");
export const Browsers = new Place("browser", "home");
export const Mic = new Place("mic", "home");
export const Camera = new Place("camera", "home");
export const More = new Place("more", "home");
export const Docs = new Place("docs", "home");
export const Sites = new Place("sites", "home");
export const Artifacts = new Place("artifacts", "home");
export const Granola = new Place("granola", "home");

/** A home key by the name deckd's settings grid gives it: another extension's tile ("focus:timer"), a link
 * ("link:docs") or a script ("script:deploy"). */
export function named(name) {
  if (typeof name !== "string" || !name.trim()) throw new Error(`named(${JSON.stringify(name)}): a key's name in the grid, such as "focus:timer"`);
  return new Place(name, "home");
}

/** rows, checked to be three rows of five, as the deck shows them. */
function checkRows(what, rows) {
  if (!Array.isArray(rows) || rows.length !== 3 || rows.some((r) => !Array.isArray(r) || r.length !== 5)) {
    throw new Error(`${what}: a layout is 3 rows of 5 keys, as the deck shows them`);
  }
  return rows;
}

function describe(v) {
  return typeof v === "string" ? JSON.stringify(v) : v && v.constructor ? v.constructor.name : String(v);
}

/** A page's layout as deckd's names: its keys by the name in their id (their id, or their title in lower case with
 * dashes, as keyIds gives it), Back, Title, Blank, and "" for null. */
function pageLayout(page, rows) {
  return checkRows(`page ${page}: layout`, rows).map((row) => row.map((v) => {
    if (v === null || v === undefined) return "";
    if (v instanceof Place) {
      if (v.on === "page" || v.on === "both") return v.name;
      throw new Error(`page ${page}: layout: ${v.name} is a home key; a page has Back, Title, Blank and its own keys`);
    }
    if (v && typeof v === "object" && !(v instanceof Tile) && (v.id || v.title)) {
      return v.id ? String(v.id).split("/").pop() : keyIds(page, [v])[0].split("/").pop();
    }
    throw new Error(`page ${page}: layout: ${describe(v)} is not a key object, Back, Title, Blank or null (deckd's own keys are names, not strings)`);
  }));
}

/** Names deckd keeps for its own keys, which no extension may take. */
const RESERVED = new Set(["script", "link", "app", "page", "launcher", "folder", "deck"]);

/** A name deckd takes for an extension, from a file's name: lower-case letters, digits and dashes, starting with a
 * letter, at most 32, and not one deckd keeps for itself (deck.mjs is deck-ext). */
function extensionName(stem) {
  let name = stem.toLowerCase().replace(/[^a-z0-9-]+/g, "-").replace(/^-+|-+$/g, "");
  const first = name.charAt(0);
  if (!(first >= "a" && first <= "z")) name = name ? `ext-${name}` : "mine";
  name = name.slice(0, 32).replace(/-+$/, "");
  return RESERVED.has(name) ? `${name}-ext` : name;
}

/** The program's lasting path: Homebrew's own link (/opt/homebrew/bin/node) when it is the same file as path, which is
 * often a versioned folder an upgrade removes; else path as it is. */
function stableProgram(path, name) {
  try {
    const real = realpathSync(path);
    for (const dir of ["/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"]) {
      const p = join(dir, name);
      if (existsSync(p) && statSync(p).isFile()) return realpathSync(p) === real ? p : path;
    }
  } catch {
    // a path that cannot be read stays as it is
  }
  return path;
}

function keyIds(page, keys) {
  const used = new Set(); // every id given so far: a "-2" made for one key may be another's own name
  return keys.map((k) => {
    const base = (k && k.id) || `${page}/${str(k && k.title).toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") || "key"}`;
    let id = base;
    for (let n = 2; used.has(id); n++) id = `${base}-${n}`;
    used.add(id);
    return id;
  });
}

/** Deletes the picture files in this extension's folder not used for a week, and pieces of writes that never finished:
 * frames whose content kept changing added a file each for good (growth review of 2026-12-12, S4). A file in use is
 * touched each time a key shows it (_picture). Only files named as _picture names them are touched. */
function tidyPictures(folder) {
  let names;
  try {
    names = readdirSync(folder);
  } catch {
    return;
  }
  const now = Date.now();
  for (const n of names) {
    const m = PICTURE_FILE.exec(n);
    if (!m) continue;
    const path = join(folder, n);
    try {
      const age = now - statSync(path).mtimeMs;
      if (age > PICTURE_KEEP || (m[2] && age > 3600 * 1000)) unlinkSync(path);
    } catch { /* gone meanwhile */ }
  }
}

function str(v) {
  return v === undefined || v === null ? "" : String(v);
}

/** A Dock badge's number, digit by digit: 0 for none or a dot. */
function badgeCount(label) {
  let n = 0;
  for (const ch of label) {
    if (ch < "0" || ch > "9") return 0;
    n = n * 10 + (ch.charCodeAt(0) - 48);
  }
  return n;
}

/** o without its empty fields, which JSON leaves out. */
function drop(o) {
  return Object.fromEntries(Object.entries(o).filter(([, v]) => !(v === "" || v === null || v === undefined || v === false || v === 0 ||
    (Array.isArray(v) && v.length === 0))));
}

const LANES = Object.fromEntries(Object.entries(STATUSES).map(([s, l]) => [l, s]));

/** What a deck subscribes to: everything deckd has. */
const SUBSCRIBE = ["chats", "pullRequests", "commands", "usage", "aws", "call", "granola", "slack", "badges", "tabs", "meetings",
  "mac"];

/** A time as deckd writes it (RFC 3339), or null for none or one that cannot be read. */
function timeOf(v) {
  if (!v) return null;
  const t = new Date(v);
  return Number.isNaN(t.getTime()) ? null : t;
}

/** A percent, or null for a limit not known. */
function pctOf(v) {
  return typeof v === "number" ? v : null;
}

/** What a key may read of what deckd sees: the same values deckd's own keys are drawn from. */
function deckOf(d) {
  const chats = (d.chats || []).map((c) => {
    const status = LANES[c.lane || ""] || "idle";
    return { id: c.id || "", name: c.name || "", state: c.state || "", status, waiting: status === "your-turn" || status === "decide",
      since: timeOf(c.since), folder: c.folder || "", repo: c.repo || "" };
  });
  const u = d.usage || {}, a = d.aws || {}, c = d.call || {}, g = d.granola || {}, s = d.slack || {}, m = d.mac || {};
  return {
    page: d.page || "home",
    chats,
    waitingChats: chats.filter((c) => c.waiting),
    pullRequests: (d.pullRequests || []).map((p) => ({ repo: p.repo || "", number: p.number || 0, title: p.title || "", link: p.link || "",
      open: !!p.open, checks: p.checks || "", review: p.review || "", ready: !!p.ready })),
    commands: (d.commands || []).map((x) => ({ id: x.id || "", chat: x.chat || "", kind: x.kind || "", verb: x.verb || "",
      text: x.text || "", ready: !!x.ready, why: x.why || "" })),
    usage: { fiveHour: pctOf(u.fiveHour), fiveHourResets: timeOf(u.fiveHourResets), week: pctOf(u.week), weekResets: timeOf(u.weekResets) },
    aws: { signedIn: !!a.signedIn, until: timeOf(a.until), unsure: !!a.unsure },
    call: { app: c.app || "", inCall: !!c.inCall, link: c.link || "", mic: c.mic || "", camera: c.camera || "", hand: c.hand || "",
      sharing: c.sharing || "", canLeave: !!c.canLeave, since: timeOf(c.since), problem: c.problem || "" },
    granola: { installed: !!g.installed, canTell: !!g.canTell, recording: !!g.recording, since: timeOf(g.since) },
    slack: { running: !!s.running, badge: s.badge || "" },
    badges: Object.fromEntries(Object.entries(d.badges || {}).map(([app, b]) => [app, { running: !!b.running, label: b.label || "",
      count: badgeCount(b.label || "") }])),
    tabs: (d.tabs || []).map((t) => ({ browser: t.browser || "", id: t.id || "", title: t.title || "", link: t.link || "",
      front: !!t.front, pinned: !!t.pinned })),
    meetings: (d.meetings || []).map((x) => ({ title: x.title || "", start: timeOf(x.start), end: timeOf(x.end), link: x.link || "" })),
    mac: { micKnown: !!m.micKnown, micMuted: !!m.micMuted, awakeUntil: timeOf(m.awakeUntil) },
  };
}

/** A display-only drawing. The same JSON works in deck_draw and in both SDKs.
 * Ink coordinates span 100 × 40. Hotspot coordinates address the 5 × 2 keys. */
export class Sketch {
  #ink = [];
  #nodes = [];

  mark(op, points, color, text, width) {
    const p = [...points];
    if (!p.every(Number.isInteger)) throw new TypeError(`${op} points must be integers`);
    if (width !== undefined && (!Number.isInteger(width) || width < 1 || width > 6)) {
      throw new RangeError("a stroke needs a width of 1–6 pixels");
    }
    const item = { op, points: p };
    if (color !== undefined) item.color = color;
    if (text !== undefined) item.text = text;
    if (width !== undefined) item.width = width;
    this.#ink.push(item);
    return this;
  }
  line(x1, y1, x2, y2, color, width) { return this.mark("line", [x1, y1, x2, y2], color, undefined, width); }
  arrow(x1, y1, x2, y2, color, width) { return this.mark("arrow", [x1, y1, x2, y2], color, undefined, width); }
  rect(x1, y1, x2, y2, color, width) { return this.mark("rect", [x1, y1, x2, y2], color, undefined, width); }
  box(x1, y1, x2, y2, color) { return this.mark("box", [x1, y1, x2, y2], color); }
  circle(x, y, r, color, width) { return this.mark("circle", [x, y, r], color, undefined, width); }
  dot(x, y, r, color) { return this.mark("dot", [x, y, r], color); }
  path(points, color, width) { return this.mark("path", points, color, undefined, width); }
  polygon(points, color) { return this.mark("polygon", points, color); }
  curve(x1, y1, ax, ay, bx, by, x2, y2, color, width) {
    return this.mark("curve", [x1, y1, ax, ay, bx, by, x2, y2], color, undefined, width);
  }
  arc(x, y, r, start, sweep, color, width) { return this.mark("arc", [x, y, r, start, sweep], color, undefined, width); }
  badge(x, y, label, color) { return this.mark("badge", [x, y], color, label); }
  glyph(x, y, icon, color) { return this.mark("glyph", [x, y], color, icon); }
  station(x, y, color) { return this.mark("station", [x, y], color); }
  text(x, y, label, color) { return this.mark("text", [x, y], color, label); }
  value(x, y, nodeId, color) { return this.mark("value", [x, y], color, nodeId); }
  hotspot(x, y, node) {
    if (!Number.isInteger(x) || !Number.isInteger(y) || x < 0 || x >= 5 || y < 0 || y >= 2) {
      throw new RangeError("a hotspot needs a column 0–4 and a row 0–1");
    }
    if (this.#nodes.some((n) => n.x === x && n.y === y)) throw new Error("two hotspots occupy the same key");
    this.#nodes.push({ ...structuredClone(node), x, y });
    return this;
  }
  build() {
    return structuredClone({ kind: "sketch", ink: this.#ink, nodes: this.#nodes });
  }
}

export const sketch = () => new Sketch();

/** Host rejections include the complete response. A transport failure has no response. */
export class EaselError extends Error {
  constructor(message, response) {
    super(message);
    this.name = "EaselError";
    this.response = response;
  }
}

// An async CLI call needs no extra listener or runtime dependency. Send data only on stdin.
// Keep raw transport diagnostics out of extension logs since they can include local paths.
function easelCommand(bin, operation, request, timeout) {
  const data = JSON.stringify(request, (_, v) => {
    if (typeof v === "number" && !Number.isFinite(v)) throw new EaselError("Use finite drawing values");
    return v;
  });
  if (data === undefined || Buffer.byteLength(data) > 32768) throw new EaselError("Easel needs one JSON message up to 32 KiB");
  bin ||= process.env.DECKD_BIN || join(homedir(), ".deckd", "bin", "deckd");
  if (bin.startsWith("~/")) bin = join(homedir(), bin.slice(2));
  return new Promise((resolve, reject) => {
    const child = execFile(bin, ["easel", operation], { encoding: "buffer", timeout, maxBuffer: 2 << 20 }, (err, out, stderr) => {
      const fail = (message) => reject(new EaselError(message));
      if (err?.code === "ENOENT") return fail("Install deckd or set DECKD_BIN to its executable");
      if (err?.killed) return fail("Easel command timed out");
      if (operation === "render") {
        if (err) return fail(stderr.toString().trim().slice(0, 256) || "Easel could not render the board");
        if (!out.subarray(0, 8).equals(Buffer.from("89504e470d0a1a0a", "hex"))) return fail("Easel did not return a PNG");
        return resolve(out);
      }
      let result;
      try { result = JSON.parse(out); } catch { return fail("Expected an Easel reply. Check the deckd version"); }
      if (result?.ok === false) return reject(new EaselError(result.error || result.reason || "Easel rejected the request", result));
      if (err || result?.ok !== true) return fail("Invalid Easel reply");
      resolve(result);
    });
    // An older CLI can exit without reading stdin. Its exit status is handled above.
    child.stdin.on("error", () => {});
    child.stdin.end(data);
  });
}

export class Easel {
  #host;
  #executable;
  constructor(executable, host) {
    this.#host = host;
    this.#executable = executable;
  }
  async #execute(operation, request, timeout = 5000) {
    const caps = this.#host?._capabilities;
    if (operation === "rpc" && caps && !caps.has("easelV1")) throw new EaselError("The host did not advertise easelV1. Update deckd");
    const board = operation === "render" ? request : request.board;
    if (board && Object.keys(board).some((key) => key.toLowerCase() === "source")) throw new EaselError("deckd supplies the board source");
    return easelCommand(this.#executable, operation, request, timeout);
  }
  status(id) { return this.#execute("rpc", { op: "status", id }); }
  draw(board) { return this.#execute("rpc", { op: "draw", board }); }
  patch(id, patch) { return this.#execute("rpc", { op: "patch", id, patch }); }
  clear(id) { return this.#execute("rpc", { op: "clear", id }); }
  async follow(id, after, seconds = 8) {
    if (!Number.isInteger(seconds) || seconds < 1 || seconds > 15) throw new EaselError("Follow waits 1–15 seconds");
    if (!Number.isSafeInteger(after) || after < 0) throw new EaselError("Follow needs a nonnegative integer cursor");
    return this.#execute("rpc", { op: "follow", id, after, seconds }, seconds * 1000 + 5000);
  }
  render(board) { return this.#execute("render", board); }
}

let extension = new Extension();
export let easel = extension.easel;
export const tile = (name, draw, options) => extension.tile(name, draw, options);
export const page = (name, draw, options) => extension.page(name, draw, options);
export const onStart = (fn) => extension.onStart(fn);
export const every = (ms, fn) => extension.every(ms, fn);
export const home = (rows) => extension.home(rows);
export const run = (options) => extension.run(options);
export const refresh = () => extension.refresh();
export let settings = extension.settings;

/** For testing.mjs: the module's own functions (tile, page, run...) and settings go to ext until the function it
 * returns is called, as they go to this module's extension when deckd runs your file. Your extension needs none of
 * it. */
export function _useExtension(ext) {
  const was = extension;
  extension = ext;
  settings = ext.settings;
  easel = ext.easel;
  return () => {
    extension = was;
    settings = was.settings;
    easel = was.easel;
  };
}
