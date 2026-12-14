// Test a deckd extension of your own without deckd: load your file, draw its keys for a deck you describe, and press
// them, all in this process. Put testing.mjs next to the deckd.mjs your file imports.
//
//   import { load } from "./testing.mjs";
//
//   const ext = await load("./hello.mjs", { settings: { city: "north" } });
//   const key = ext.tile("hello", { chats: [{ id: "a", name: "api", lane: "turn" }] });
//   assert.equal(key.title, "HELLO");
//   assert.equal(await ext.press(key), "HI");
//
// Your file's run() returns at once under load, so the file needs no change. A deck is the state as deckd sends it
// (docs/protocol.md, State): chats, pullRequests, usage and the rest, by their JSON names. Functions given to every()
// run when you call ext.tick(), not on a clock, so a test decides when.

import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, extname, join, resolve } from "node:path";
import { pathToFileURL } from "node:url";
import { Extension, STATUSES, STYLES, _useExtension } from "./deckd.mjs";

const STYLE_OF = Object.fromEntries(Object.entries(STYLES).map(([style, kind]) => [kind, style]));
const STATUS_OF = Object.fromEntries(Object.entries(STATUSES).map(([status, lane]) => [lane, status]));
const RUNS = new Set(["press", "hold", "doubletap"]); // the actions your own code answers; the rest are deckd's own
let loads = 0;

/** A key as your code drew it: its looks by the names a key takes, and what a tap, a hold and a double tap do. */
function drawn(key) {
  const f = key.face || {};
  return {
    face: f, id: key.id || "", title: f.words || "", subtitle: f.state || "", icon: f.icon || "", image: f.image || "",
    style: STYLE_OF[f.kind || ""] ?? f.kind, status: STATUS_OF[f.lane || ""] || "idle", dim: !!f.dim, spin: !!f.spin,
    tap: key.tap || null, hold: key.hold || null, doubleTap: key.doubleTap || null,
    failed: f.words === "TILE FAILED", // your code threw: the error is in the log
  };
}

/** Your extension, started as deckd starts it, with its keys drawn when you ask. */
class Harness {
  constructor(ext) {
    this.ext = ext;
    this.sent = []; // every message the extension sent, in order, as deckd would get it
    ext._out = { write: (text) => { for (const line of String(text).split("\n")) if (line.trim()) this.sent.push(JSON.parse(line)); } };
    this._every = ext._every;
    ext._every = []; // every() runs on tick(), not on a clock
    this._id = 0;
  }

  async _start(name, settings) {
    // Keep the physical Easel out of the in-process harness.
    this.manifest = this._as(() => this._request({ method: "initialize", params: { protocol: 1, deckd: "test", name, settings,
      capabilities: ["pagePolicies", "pageLifecycle"], tiles: [] } }));
    this.ext._cache = mkdtempSync(join(tmpdir(), "deckd-testing-")); // pictures it writes stay out of your home folder
    const restore = _useExtension(this.ext);
    try {
      this.ext._handle({ method: "initialized", params: {} });
      for (let waited = 0; !this.ext._running; waited++) { // onStart may be async: deckd draws after it ends
        if (waited > 5000) throw new Error("onStart did not end within 5 s");
        await new Promise((r) => setTimeout(r, 1));
      }
    } finally {
      restore();
    }
  }

  /** Deliver a page lifecycle event in tests. Resume is explicit, as it is on the deck. */
  lifecycle(event, page, args = {}, reason = "") {
    if (!["suspend", "resume", "close"].includes(event)) throw new Error("Choose suspend, resume or close");
    if (!this.ext.pages.has(page)) throw new Error(`unknown page ${page}`);
    const id = Object.keys(args).length ? JSON.stringify(args, Object.keys(args).sort()) : "";
    this._as(() => this.ext._handle({ method: `page/${event}`, params: { page, id, reason } }));
  }

  /** The tile's key, drawn now for deck (the state as deckd sends it), or for the deck given last. */
  tile(name, deck) {
    if (!this.ext.tiles.has(name)) throw new Error(`no tile ${JSON.stringify(name)}: the extension has ${[...this.ext.tiles.keys()].join(", ") || "none"}`);
    return this._as(() => {
      this._see(deck);
      this.ext._sent.delete(`tile\u0000${name}\u0000`);
      this.ext._drawTile(name);
      return drawn(this._last("tiles/set", (p) => p.tile === name).keys[0]);
    });
  }

  /** The page, opened and drawn now for deck; args are what a key's opens gives a page for one of many things. */
  page(name, deck, args = {}) {
    if (!this.ext.pages.has(name)) throw new Error(`no page ${JSON.stringify(name)}: the extension has ${[...this.ext.pages.keys()].join(", ") || "none"}`);
    return this._as(() => {
      this._see(deck);
      const id = Object.keys(args).length ? JSON.stringify(args, Object.keys(args).sort()) : "";
      this.ext._handle({ method: "page/open", params: { page: name, id } });
      const p = this._last("page/set", (q) => q.page === name && (q.id || "") === id);
      const keys = (p.keys || []).map(drawn);
      return {
        title: p.title || "", subtitle: p.state || "", keys, stay: !!p.stay, failed: p.title === "PAGE FAILED",
        key(title) {
          const k = keys.find((x) => x.title === title);
          if (!k) throw new Error(`no key ${JSON.stringify(title)} on the page; it has ${keys.map((x) => JSON.stringify(x.title)).join(", ") || "none"}`);
          return k;
        },
      };
    });
  }

  /** Presses a key that tile() or page() gave, as deckd does (a tap, or { hold: true }, or { double: true }), and
   * gives the word it answered. A press your code failed throws, and its error is in the log. */
  async press(key, { hold = false, double = false } = {}) {
    const what = hold ? "hold" : double ? "double tap" : "tap";
    const action = hold ? key.hold : double ? key.doubleTap : key.tap;
    if (!action) throw new Error(`${key.title || key.id}: no ${what}`);
    if (!RUNS.has(action.kind)) throw new Error(`${key.title || key.id}: a ${what} is deckd's own (${action.kind}), not your code`);
    const restore = _useExtension(this.ext);
    let got;
    try {
      const id = ++this._id;
      await this.ext._press(id, { kind: action.kind, id: action.id || "" });
      got = this._answer(id);
    } finally {
      restore();
    }
    if (!got || !got.ok) throw new Error(`${key.title || key.id}: the ${what} answered ${(got && got.word) || "nothing"}`);
    return got.word || "";
  }

  /** Runs each function given to every() once, as its clock would, then draws the keys again. */
  async tick() {
    const restore = _useExtension(this.ext);
    try {
      for (const [, fn] of this._every) await fn();
      this.ext.refresh();
    } finally {
      restore();
    }
  }

  /** Removes the folder pictures went to. */
  close() {
    this.ext._running = false;
    this.ext._closed = true;
    this._as(() => this.ext._endPages());
    rmSync(this.ext._cache, { recursive: true, force: true });
  }

  _as(fn) {
    const restore = _useExtension(this.ext);
    try {
      return fn();
    } finally {
      restore();
    }
  }

  _see(deck) {
    if (deck) this.ext._handle({ method: "state", params: { page: "home", ...deck } });
  }

  _request(msg) {
    const id = ++this._id;
    this.ext._handle({ jsonrpc: "2.0", id, ...msg });
    return this._answer(id);
  }

  _answer(id) {
    for (let i = this.sent.length - 1; i >= 0; i--) if (this.sent[i].id === id && !this.sent[i].method) return this.sent[i].result;
    throw new Error("no answer");
  }

  _last(method, which) {
    for (let i = this.sent.length - 1; i >= 0; i--) if (this.sent[i].method === method && which(this.sent[i].params || {})) return this.sent[i].params;
    throw new Error(`nothing sent for that ${method}`);
  }
}

/** Runs your extension's file under a harness and starts it as deckd would, with its settings. run() returns at once
 * while the file runs, and the file's keys go to a fresh extension, so each load starts clean. */
export async function load(path, { settings = {} } = {}) {
  const ext = new Extension();
  // Also isolate module-level calls during import, before initialize.
  ext._capabilities = new Set();
  const restore = _useExtension(ext);
  const runWas = Extension.prototype.run;
  Extension.prototype.run = function () { return Promise.resolve(); }; // an extension of its own, run at the end, too
  try {
    await import(`${pathToFileURL(resolve(path)).href}?deckd-testing=${++loads}`);
  } finally {
    Extension.prototype.run = runWas;
    restore();
  }
  if (!ext.tiles.size && !ext.pages.size) {
    throw new Error(`${path}: no tiles or pages (does it import the deckd.mjs next to testing.mjs?)`);
  }
  const name = basename(path, extname(path)).toLowerCase().replace(/[^a-z0-9-]+/g, "-").replace(/^-+|-+$/g, "") || "mine";
  const h = new Harness(ext);
  await h._start(`test-${name}`, settings);
  return h;
}
