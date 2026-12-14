// Tests of deckd.mjs: an extension run over streams, as deckd talks to it. Run: node --test sdk/typescript/
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readdirSync, readFileSync, realpathSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { PassThrough } from "node:stream";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import * as zlib from "node:zlib";
import { inflateSync } from "node:zlib";
import { AllChats, AWS, Back, Blank, Browsers, Chats, Commands, Extension, LOADING, Mic, named, NewChat, png, PRs, Slack, SPECTRUM, Title, Usage, KEY, block, ICONS } from "./deckd.mjs";

const here = dirname(fileURLToPath(import.meta.url));

/** deckd's end of the streams: sends messages to the extension and reads what it sends back. The extension stops
 * when the test ends, passed or failed, so a failing test fails instead of hanging. */
function rig(ext, t) {
  const input = new PassThrough();
  t.after(() => { if (!input.writableEnded) input.end(); });
  const output = new PassThrough();
  const got = [];
  let buf = "";
  output.setEncoding("utf8");
  output.on("data", (chunk) => {
    buf += chunk;
    for (let i = buf.indexOf("\n"); i >= 0; i = buf.indexOf("\n")) {
      got.push(JSON.parse(buf.slice(0, i)));
      buf = buf.slice(i + 1);
    }
  });
  const done = ext.run({ version: "1.0", input, output });
  let next = 0;
  const r = {
    send(method, params, request = false) {
      const m = { jsonrpc: "2.0", method };
      if (params !== undefined) m.params = params;
      if (request) m.id = ++next;
      input.write(JSON.stringify(m) + "\n");
      return next;
    },
    /** The next message with method want, or the answer to request id want. */
    async expect(want, ms = 3000) {
      const end = Date.now() + ms;
      while (Date.now() < end) {
        const i = got.findIndex((m) => m.method === want || (typeof want === "number" && m.id === want));
        if (i >= 0) return got.splice(i, 1)[0];
        await new Promise((res) => setTimeout(res, 5));
      }
      throw new Error(`no ${want} within ${ms} ms`);
    },
    async start(settings = {}) {
      const id = r.send("initialize", { protocol: 1, deckd: "test", name: "sky", settings, tiles: [] }, true);
      const manifest = (await r.expect(id)).result;
      r.send("initialized", {});
      return manifest;
    },
    async press(keyId, hold = false, dryRun = false) {
      const id = r.send("action/run", { kind: hold ? "hold" : "press", id: keyId, dryRun }, true);
      return (await r.expect(id)).result;
    },
    async run(kind, keyId) {
      const id = r.send("action/run", { kind, id: keyId }, true);
      return (await r.expect(id)).result;
    },
    async stop() {
      const id = r.send("shutdown", undefined, true);
      await r.expect(id);
      input.end();
      await done;
    },
  };
  return r;
}

test("old picture files are tidied, and a closed page is forgotten", async (t) => {
  const home = mkdtempSync(join(tmpdir(), "deckd-home-"));
  const old = process.env.HOME;
  process.env.HOME = home;
  try {
    const folder = join(home, ".deckd", "extensions", "sky");
    mkdirSync(folder, { recursive: true });
    const day = 24 * 3600;
    const files = { "aaaaaaaaaaaaaaaaaaaaaaaa.png": day + 60, "bbbbbbbbbbbbbbbbbbbbbbbb.gif": 60,
      "dddddddddddddddddddddddd.svg": day - 3600, "cccccccccccccccccccccccc.png.123.part": 7200, "notes.txt": day + 60 };
    for (const [name, age] of Object.entries(files)) {
      const path = join(folder, name);
      writeFileSync(path, "x");
      const when = new Date(Date.now() - age * 1000);
      utimesSync(path, when, when);
    }
    const ext = new Extension();
    const counter = ext.page("counter", () => ({ title: "COUNTER", keys: [
      { id: "plus", title: "ADD ONE", onPress: () => "ADDED" }, { title: "RESET", onHold: () => {} }] }));
    ext.tile("count", () => ({ title: "5", opens: counter }));
    const r = rig(ext, t);
    await r.start();
    await r.expect("tiles/set");
    assert.deepEqual(readdirSync(folder).sort(), ["bbbbbbbbbbbbbbbbbbbbbbbb.gif", "dddddddddddddddddddddddd.svg", "notes.txt"]);
    r.send("page/open", { page: "counter" });
    await r.expect("page/set");
    assert.ok(ext._handlers.has("plus") && ext._handlers.has("counter/reset"));
    r.send("page/close", { page: "counter" });
    await r.press("nobody"); // a round trip: each line is handled in order, so the close is handled by now
    assert.ok(!ext._sent.has("page\u0000counter\u0000"));
    assert.ok(!ext._handlers.has("plus") && !ext._handlers.has("counter/reset"), [...ext._handlers.keys()].join(" "));
    await r.stop();
  } finally {
    process.env.HOME = old;
    rmSync(home, { recursive: true, force: true });
  }
});

test("a counter declared as keys and a page", async (t) => {
  const ext = new Extension();
  let count = 5;
  const started = [];
  const counter = ext.page("counter", (deck) => ({
    title: "COUNTER",
    subtitle: `${deck.waitingChats.length} CHATS WAIT`,
    keys: [
      { title: "ADD ONE", icon: "plus-circle", onPress: () => { count++; return "ADDED"; } },
      { title: "RESET", icon: "clock-counter-clockwise", onHold: async () => { count = 0; } },
    ],
  }));
  ext.tile("count", () => ({ title: String(count), subtitle: "COUNTED", style: "number", opens: counter }));
  ext.onStart(() => started.push({ ...ext.settings }));
  const r = rig(ext, t);
  assert.deepEqual(await r.start({ start: 5 }), { protocol: 1, version: "1.0", sdkVersion: "0.3.0", tiles: ["count"], pages: ["counter"],
    actions: [{ kind: "press", effect: "go" }, { kind: "hold", effect: "do" }, { kind: "doubletap", effect: "go" }],
    subscribe: ["chats", "pullRequests", "commands", "usage", "aws", "call", "granola", "slack", "badges", "tabs", "meetings", "mac"] });
  assert.deepEqual((await r.expect("tiles/set")).params, { tile: "count", keys: [{
    face: { kind: "count", words: "5", state: "COUNTED", mark: "page" }, id: "count", tap: { kind: "page", page: "counter" } }] });
  assert.deepEqual(started, [{ start: 5 }]);

  r.send("state", { page: "home", chats: [{ name: "a", lane: "decide" }, { name: "b", lane: "work" }] });
  r.send("page/open", { page: "counter" });
  const page = (await r.expect("page/set")).params;
  assert.deepEqual([page.page, page.title, page.state], ["counter", "COUNTER", "1 CHATS WAIT"]);
  assert.deepEqual(page.keys, [
    { face: { icon: "plus-circle", words: "ADD ONE" }, id: "counter/add-one", tap: { kind: "press", id: "counter/add-one" } },
    { face: { icon: "clock-counter-clockwise", words: "RESET", state: "HOLD 1 SECOND" }, id: "counter/reset",
      hold: { kind: "hold", id: "counter/reset" } },
  ]);

  assert.deepEqual(await r.press("counter/add-one"), { ok: true, word: "ADDED" });
  assert.equal((await r.expect("tiles/set")).params.keys[0].face.words, "6");
  assert.deepEqual(await r.press("counter/reset", true), { ok: true });
  assert.equal(count, 0);
  assert.deepEqual(await r.press("counter/add-one", false, true), { ok: true, word: "DRY RUN" });
  assert.equal(count, 0, "a dry run reached the code");
  assert.deepEqual(await r.press("nobody"), { ok: false, word: "GONE" });
  await r.stop();
});

test("everything deckd reads", async (t) => {
  const ext = new Extension();
  let seen = null;
  ext.page("look", (deck) => { seen = deck; return { title: "LOOK" }; });
  const r = rig(ext, t);
  await r.start({});
  r.send("state", {
    page: "look",
    chats: [{ id: "s1", name: "a", lane: "decide" }],
    commands: [{ id: "c1", chat: "s1", kind: "merge", verb: "MERGE", text: "gh pr merge 3", why: "NEEDS A REVIEW" }],
    usage: { fiveHour: 31, fiveHourResets: "2026-03-04T11:30:00Z", week: null },
    aws: { signedIn: true, until: "2026-03-04T18:00:00.123456789-08:00" },
    call: { app: "meet", inCall: true, mic: "off", camera: "on", hand: "down", canLeave: true },
    granola: { installed: true, canTell: true, recording: true },
    slack: { running: true, badge: "3" },
    tabs: [{ browser: "Dia", id: "Dia/w1/t9", title: "Meet", front: true }],
    meetings: [{ title: "Standup", start: "2026-03-04T11:00:00Z", end: "2026-03-04T11:15:00Z" }],
    mac: { micKnown: true, micMuted: true },
  });
  r.send("page/open", { page: "look" });
  await r.expect("page/set");
  assert.equal(seen.chats[0].id, "s1");
  assert.deepEqual(seen.commands, [{ id: "c1", chat: "s1", kind: "merge", verb: "MERGE", text: "gh pr merge 3", ready: false, why: "NEEDS A REVIEW" }]);
  assert.deepEqual([seen.usage.fiveHour, seen.usage.week, seen.usage.fiveHourResets.toISOString()], [31, null, "2026-03-04T11:30:00.000Z"]);
  assert.deepEqual([seen.aws.signedIn, seen.aws.until.toISOString()], [true, "2026-03-05T02:00:00.123Z"]);
  assert.deepEqual([seen.call.app, seen.call.inCall, seen.call.mic, seen.call.camera, seen.call.canLeave], ["meet", true, "off", "on", true]);
  assert.deepEqual([seen.granola.recording, seen.slack.badge, seen.tabs[0].id, seen.meetings[0].title, seen.mac.micMuted],
    [true, "3", "Dia/w1/t9", "Standup", true]);
  assert.equal(seen.mac.awakeUntil, null);

  r.send("state", { page: "look" }); // nothing subscribed to, or nothing read
  r.send("page/open", { page: "look" });
  await r.expect("page/set");
  assert.deepEqual([seen.commands, seen.tabs, seen.usage.week, seen.call.inCall, seen.aws.signedIn, seen.aws.until], [[], [], null, false, false, null]);
  await r.stop();
});

test("a page and home laid out in code, with deckd's own keys as names", async (t) => {
  const ext = new Extension();
  const addOne = { title: "ADD ONE", icon: "plus-circle", onPress: () => "ADDED" };
  const reset = { title: "RESET", onHold: () => "RESET" };
  ext.page("counter", () => ({ title: "COUNTER", keys: [addOne, reset] }), {
    layout: [
      [Back, Title, addOne, null, null],
      [null, null, null, null, null],
      [null, null, null, Blank, reset],
    ],
  });
  const count = ext.tile("count", () => ({ title: "5" }));
  ext.home([
    [Chats, Chats, Chats, AllChats, NewChat],
    [AWS, Commands, count, PRs, Usage],
    [Slack, Browsers, Mic, named("focus:timer"), null],
  ]);
  const r = rig(ext, t);
  const m = await r.start({});
  assert.deepEqual(m.layouts, {
    home: [["chats", "chats", "chats", "allchats", "newchat"], ["aws", "commands", "sky:count", "prs", "usage"], ["slack", "browser", "mic", "focus:timer", "blank"]],
    counter: [["back", "title", "add-one", "", ""], ["", "", "", "", ""], ["", "", "", "blank", "reset"]],
  });
  await r.stop();
});

test("a layout that cannot be fails as the code loads", () => {
  const ext = new Extension();
  const empty = [null, null, null, null, null];
  const draw = () => ({ title: "X" });
  assert.throws(() => ext.page("short", draw, { layout: [[Back, Title]] }), /3 rows of 5/);
  assert.throws(() => ext.page("strings", draw, { layout: [["back", null, null, null, null], empty, empty] }), /not strings/);
  assert.throws(() => ext.page("homekey", draw, { layout: [[Back, Chats, null, null, null], empty, empty] }), /a home key/);
  assert.throws(() => ext.home([[Back, null, null, null, null], empty, empty]), /not one of deckd's home keys/);
  assert.throws(() => ext.home([["chats", null, null, null, null], empty, empty]), /not one of deckd's home keys/);
  const other = new Extension().tile("elsewhere", draw);
  assert.throws(() => ext.home([[other, null, null, null, null], empty, empty]), /a tile of this extension/);
  assert.throws(() => named(""), /a key's name in the grid/);
  assert.equal(ext.pages.size, 0, "no page was made from a layout that cannot be");
});

test("a page for one thing, and keys with the same title", async (t) => {
  const ext = new Extension();
  const week = ext.page("week", (deck, args) => ({
    title: "WEEK",
    subtitle: `FOR ${String(args.city).toUpperCase()}`,
    keys: [{ title: "DAY", onPress: () => "ONE" }, { title: "DAY", onPress: () => "TWO" },
      { title: "SLOW", onHold: () => "HELD", holdFor: 2.5 }],
  }));
  ext.tile("north", () => ({ title: "NORTH", opens: week.with({ city: "north" }) }));
  const r = rig(ext, t);
  await r.start();
  const tap = (await r.expect("tiles/set")).params.keys[0].tap;
  assert.deepEqual(tap, { kind: "page", page: "week", id: '{"city":"north"}' });
  r.send("page/open", { page: "week", id: tap.id });
  const page = (await r.expect("page/set")).params;
  assert.deepEqual([page.title, page.state, page.keys.map((k) => k.id)], ["WEEK", "FOR NORTH", ["week/day", "week/day-2", "week/slow"]]);
  assert.deepEqual([page.keys[2].face.state, page.keys[2].holdMs], ["HOLD 2.5 SECONDS", 2500]);
  assert.deepEqual(await r.press("week/day-2"), { ok: true, word: "TWO" });
  await r.stop();
});

test("keys that cannot be, and presses that fail", async (t) => {
  const ext = new Extension();
  ext.tile("purple", () => ({ title: "SKY", status: "purple" }));
  ext.tile("typo", () => ({ title: "SKY", subtitel: "CLEAR" }));
  ext.tile("both", () => ({ title: "SKY", link: "https://example.com", onPress: () => "" }));
  ext.tile("broken", () => ({ title: "BROKEN", onPress: async () => { throw new Error("a bug"); } }));
  const r = rig(ext, t);
  await r.start();
  const faces = {};
  for (let i = 0; i < 4; i++) {
    const p = (await r.expect("tiles/set")).params;
    faces[p.tile] = p.keys[0].face;
  }
  for (const name of ["purple", "typo", "both"]) {
    assert.deepEqual(faces[name], { kind: "label", words: "TILE FAILED", state: name.toUpperCase(), lane: "notice" }, name);
  }
  assert.deepEqual(await r.press("broken"), { ok: false, word: "FAILED" });
  await r.stop();
});

test("refresh, pictures and animations", async (t) => {
  const home = mkdtempSync(join(tmpdir(), "deckd-home-"));
  const old = process.env.HOME;
  process.env.HOME = home;
  try {
    const ext = new Extension();
    let ticks = 0;
    const small = png(2, 2, new Array(16).fill(0).map((_, i) => (i % 4 === 3 ? 255 : 200)));
    const frames = [60, 120, 180].map((v) => png(4, 4, new Array(64).fill(0).map((_, i) => (i % 4 === 2 ? v : 255))));
    ext.tile("clock", () => ({ title: String(++ticks), image: small, status: "busy", refresh: 0.3 }));
    ext.tile("spinner", () => ({ style: "picture", animation: { frames, fps: 12 } }));
    ext.tile("sun", () => ({ title: "SUN", image: "~/deck/sun.gif", link: "https://example.com/sun" }));
    const r = rig(ext, t);
    await r.start();
    const got = {};
    for (let i = 0; i < 3; i++) {
      const p = (await r.expect("tiles/set")).params;
      got[p.tile] = p.keys[0];
    }
    assert.deepEqual(got.clock.face, { words: "1", lane: "work", image: `data:image/png;base64,${Buffer.from(small).toString("base64")}` });
    assert.equal(got.spinner.face.kind, "picture");
    assert.equal(got.spinner.face.fps, 12);
    got.spinner.face.frames.forEach((path, i) => {
      assert.ok(path.startsWith(join(home, ".deckd", "extensions", "sky")), path);
      assert.deepEqual(readFileSync(path), Buffer.from(frames[i]));
    });
    assert.equal(got.sun.face.image, "~/deck/sun.gif");
    assert.deepEqual([got.sun.tap, got.sun.face.mark], [{ kind: "open", link: "https://example.com/sun" }, "out"]);
    assert.equal((await r.expect("tiles/set", 2000)).params.keys[0].face.words, "2", "refresh");
    await r.stop();
  } finally {
    process.env.HOME = old;
    rmSync(home, { recursive: true, force: true });
  }
});

test("a key's own answer: a picture or an animation in place of deckd's check", async (t) => {
  const home = mkdtempSync(join(tmpdir(), "deckd-home-"));
  const old = process.env.HOME;
  process.env.HOME = home;
  try {
    const ext = new Extension();
    const small = png(2, 2, new Array(16).fill(0).map((_, i) => (i % 4 === 3 ? 255 : 120)));
    const frames = [80, 160].map((v) => png(4, 4, new Array(64).fill(0).map((_, i) => (i % 4 === 1 ? v : 255))));
    ext.tile("burst", () => ({ title: "ADD ONE", icon: "plus-circle", answer: { frames, fps: 30 }, onPress: () => "ADDED" }));
    ext.tile("star", () => ({ title: "STAR", icon: "sparkle", answer: small, onPress: () => {} }));
    const r = rig(ext, t);
    await r.start();
    const got = {};
    for (let i = 0; i < 2; i++) {
      const p = (await r.expect("tiles/set")).params;
      got[p.tile] = p.keys[0];
    }
    assert.equal(got.burst.answer.fps, 30);
    got.burst.answer.frames.forEach((path, i) => assert.deepEqual(readFileSync(path), Buffer.from(frames[i])));
    assert.deepEqual(got.star.answer, { image: `data:image/png;base64,${Buffer.from(small).toString("base64")}` });
    await r.stop();
  } finally {
    process.env.HOME = old;
    rmSync(home, { recursive: true, force: true });
  }
});

test("gauges: a meter, a dial, rows and an equalizer's bars", async (t) => {
  const ext = new Extension();
  const box = { done: 0 };
  ext.tile("build", () => ({ style: "meter", title: "BUILD", warnAt: 0.8, progress: box.done / 10 }));
  ext.tile("index", () => ({ style: "dial", title: "INDEX", progress: LOADING }));
  ext.tile("checks", () => ({ style: "meter", title: "CHECKS",
    bars: [{ label: "TESTS", progress: 0.7, reading: "35/50" }, { label: "LINT", progress: 1, status: "done" }] }));
  ext.tile("eq", () => ({ style: "levels", segments: true, peaks: true, colors: SPECTRUM, levels: [0.2, 1.4, NaN] }));
  ext.tile("bad", () => ({ style: "meter", colors: ["teal"] }));
  ext.tile("percent", () => ({ style: "meter", progress: 42 })); // a percent where a share goes: refused with a hint
  const r = rig(ext, t);
  await r.start();
  const faces = {};
  for (let i = 0; i < 6; i++) {
    const p = (await r.expect("tiles/set")).params;
    faces[p.tile] = p.keys[0].face;
  }
  assert.deepEqual(faces.build, { kind: "meter", words: "BUILD", progress: 0, warnAt: 0.8 });
  assert.deepEqual(faces.index, { kind: "dial", words: "INDEX", progress: "loading" });
  assert.deepEqual(faces.checks.bars, [{ label: "TESTS", progress: 0.7, reading: "35/50" }, { label: "LINT", progress: 1, lane: "ok" }]);
  assert.deepEqual(faces.eq, { kind: "levels", colors: SPECTRUM, levels: [0.2, 1, 0], segments: true, peaks: true });
  assert.deepEqual([faces.bad.words, faces.bad.lane], ["TILE FAILED", "notice"]);
  assert.equal(faces.percent.words, "TILE FAILED");
  box.done = 4;
  ext.refresh();
  assert.equal((await r.expect("tiles/set")).params.keys[0].face.progress, 0.4);
  await r.stop();
});

test("a double tap: onDoubleTap runs on two taps, onPress on one", async (t) => {
  const ext = new Extension();
  const box = { taps: 0, doubles: 0 };
  ext.tile("count", () => ({ title: "COUNT", onPress: () => { box.taps++; return "ONCE"; }, onDoubleTap: () => { box.doubles++; return "TWICE"; } }));
  ext.tile("plain", () => ({ title: "PLAIN", onPress: () => {} }));
  const r = rig(ext, t);
  await r.start();
  const got = {};
  for (let i = 0; i < 2; i++) {
    const p = (await r.expect("tiles/set")).params;
    got[p.tile] = p.keys[0];
  }
  assert.deepEqual(got.count.doubleTap, { kind: "doubletap", id: "count" });
  assert.deepEqual(got.count.tap, { kind: "press", id: "count" });
  assert.equal(got.plain.doubleTap, undefined);
  assert.deepEqual(await r.run("doubletap", "count"), { ok: true, word: "TWICE" });
  assert.deepEqual(await r.run("press", "count"), { ok: true, word: "ONCE" });
  assert.deepEqual(box, { taps: 1, doubles: 1 });
  await r.stop();
});

test("png holds the pixels", () => {
  const data = png(2, 1, [255, 0, 0, 255, 0, 0, 255, 128]);
  assert.deepEqual([...data.subarray(0, 8)], [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  const b = Buffer.from(data);
  assert.deepEqual([b.readUInt32BE(16), b.readUInt32BE(20), b[24], b[25]], [2, 1, 8, 6]);
  const idat = b.indexOf("IDAT");
  const size = b.readUInt32BE(idat - 4);
  assert.deepEqual([...inflateSync(b.subarray(idat + 4, idat + 4 + size))], [0, 255, 0, 0, 255, 0, 0, 255, 128]);
  assert.deepEqual([...b.subarray(b.length - 4)], [0xae, 0x42, 0x60, 0x82], "IEND's checksum, the same in every PNG");
  if (zlib.crc32) assert.equal(b.readUInt32BE(29), zlib.crc32(b.subarray(12, 29)), "IHDR's checksum");
  assert.throws(() => png(2, 2, [0, 0, 0, 0]));
});

test("console.log goes to deckd's log, not to deckd", () => {
  const prog = `import { tile, run } from ${JSON.stringify(join(here, "deckd.mjs"))};
console.log("before run goes to stdout, as it would");
tile("now", () => { console.log("a stray log"); return { title: "SKY" }; });
run();`;
  const msgs = [{ jsonrpc: "2.0", id: 1, method: "initialize", params: { protocol: 1, name: "sky" } },
    { jsonrpc: "2.0", method: "initialized", params: {} }, { jsonrpc: "2.0", id: 2, method: "shutdown" }];
  const done = spawnSync(process.execPath, ["--input-type=module", "-e", prog],
    { env: { ...process.env, DECKD_PROTOCOL: "1" }, input: msgs.map((m) => JSON.stringify(m)).join("\n") + "\n", encoding: "utf8", timeout: 30000 });
  const lines = done.stdout.trim().split("\n");
  assert.equal(lines[0], "before run goes to stdout, as it would");
  for (const line of lines.slice(1)) JSON.parse(line);
  assert.match(done.stderr, /a stray log/);
});

test("a logo key", async (t) => {
  const ext = new Extension();
  ext.tile("brand", () => ({ style: "logo", title: "LEDGERLY", image: "~/art/logo.png" }));
  const r = rig(ext, t);
  await r.start();
  const face = (await r.expect("tiles/set")).params.keys[0].face;
  assert.deepEqual([face.kind, face.words, face.image], ["logo", "LEDGERLY", "~/art/logo.png"]);
});

test("picture paths, SVG markup and sizes", async (t) => {
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="9" fill="#f5b94a"/></svg>';
  const looks = { near: "logo.png", url: new URL("file:///opt/art/logo.png"), home: "~/art/logo.png", web: "https://example.com/logo.png", svg };
  const ext = new Extension();
  for (const [name, image] of Object.entries(looks)) ext.tile(name, () => ({ title: name.toUpperCase(), image }));
  const r = rig(ext, t);
  await r.start();
  const got = {};
  for (let i = 0; i < Object.keys(looks).length; i++) {
    const p = (await r.expect("tiles/set")).params;
    got[p.tile] = p.keys[0].face.image;
  }
  assert.equal(got.near, join(dirname(resolve(process.argv[1])), "logo.png"), "a relative path is next to the script");
  assert.equal(got.url, "/opt/art/logo.png");
  assert.equal(got.home, "~/art/logo.png");
  assert.equal(got.web, "https://example.com/logo.png");
  assert.equal(got.svg, `data:image/svg+xml;base64,${Buffer.from(svg).toString("base64")}`);
  assert.deepEqual([KEY, block(3, 3), block(5, 2)], [144, { width: 468, height: 468 }, { width: 792, height: 306 }]);
});

test("a page that stays says so", async (t) => {
  const ext = new Extension();
  ext.page("board", () => ({ title: "BOARD", stay: true, keys: [{ title: "UP" }] }));
  ext.page("tools", () => ({ keys: [{ title: "GO" }] }));
  const r = rig(ext, t);
  await r.start();
  r.send("page/open", { page: "board" });
  assert.equal((await r.expect("page/set")).params.stay, true);
  r.send("page/open", { page: "tools" });
  assert.equal((await r.expect("page/set")).params.stay, undefined);
});

test("a tile on MORE", async (t) => {
  const ext = new Extension();
  ext.tile("radar", () => ({ title: "RADAR" }), { more: true });
  ext.tile("now", () => ({ title: "NOW" }));
  const r = rig(ext, t);
  const manifest = await r.start();
  assert.deepEqual(manifest.more, ["radar"]);
  assert.deepEqual(manifest.tiles, ["radar", "now"]);
});

test("Dock badges in the deck's state", async (t) => {
  const ext = new Extension();
  ext.tile("mail", (deck) => ({ title: `${(deck.badges.Mail || { count: 0 }).count} MAIL`,
    subtitle: `${(deck.badges.Messages || { count: 9 }).count} ${deck.badges.Messages ? deck.badges.Messages.label : ""}` }));
  const r = rig(ext, t);
  await r.start();
  await r.expect("tiles/set");
  r.send("state", { page: "home", badges: { Mail: { running: true, label: "4" }, Messages: { running: true, label: "•" } } });
  const face = (await r.expect("tiles/set")).params.keys[0].face;
  assert.equal(face.words, "4 MAIL");
  assert.equal(face.state, "0 •");
});

test("a key brings a chat forward", async (t) => {
  const ext = new Extension();
  ext.tile("first", (deck) => ({ title: "FIRST", chat: deck.chats[0] }));
  ext.tile("by-id", () => ({ title: "BY ID", chat: "abc" }));
  ext.tile("both", () => ({ title: "BOTH", chat: "abc", link: "https://example.com" }));
  const r = rig(ext, t);
  await r.start();
  const got = {};
  for (let i = 0; i < 3; i++) {
    const m = (await r.expect("tiles/set")).params;
    got[m.tile] = m.keys[0];
  }
  assert.equal(got.both.face.words, "TILE FAILED", "a tap does one thing");
  r.send("state", { page: "home", chats: [{ id: "s1", name: "api", lane: "turn" }] });
  const m = (await r.expect("tiles/set")).params; // only the key that changed comes again
  got[m.tile] = m.keys[0];
  assert.deepEqual(got.first.tap, { kind: "chat", id: "s1" });
  assert.equal(got.first.face.mark, "out");
  assert.deepEqual(got["by-id"].tap, { kind: "chat", id: "abc" });
});

test("an async draw is refused, onStart is awaited, every runs, and a run by hand says what it is", async (t) => {
  const ext = new Extension();
  assert.throws(() => ext.tile("weather", async () => ({ title: "X" })), /a draw cannot be async/);
  let client = null;
  let ticks = 0;
  ext.onStart(async () => { await new Promise((r) => setTimeout(r, 30)); client = { name: "READY" }; });
  ext.every(1000, () => { ticks++; });
  ext.tile("ready", () => ({ title: client ? client.name : "NOT YET" }));
  const r = rig(ext, t);
  await r.start();
  assert.equal((await r.expect("tiles/set")).params.keys[0].face.words, "READY", "the first draw comes after onStart");
  await new Promise((res) => setTimeout(res, 1200));
  assert.ok(ticks >= 2, `every ran ${ticks} times`);
  const done = spawnSync(process.execPath, ["-e", `import("${new URL("./deckd.mjs", import.meta.url).href}").then((m) => { m.tile("now", () => ({ title: "NOW" })); m.run(); })`],
    { env: Object.fromEntries(Object.entries(process.env).filter(([k]) => k !== "DECKD_PROTOCOL")), encoding: "utf8", input: "" });
  assert.equal(done.status, 0);
  assert.match(done.stderr, /is a deckd extension; deckd runs it/);
  const line = done.stderr.split("\n").find((x) => x.includes('"extensions":'));
  const program = Object.values(JSON.parse(line.split('"extensions": ')[1]))[0].command[0];
  assert.equal(realpathSync(program), realpathSync(process.execPath), "the same program, by a lasting path");
});

test("ICONS is deckd's own icons", () => {
  const dir = fileURLToPath(new URL("../../internal/render/icons/", import.meta.url));
  const names = readdirSync(dir).filter((n) => n.endsWith(".svg")).map((n) => n.slice(0, -4)).sort();
  assert.deepEqual([...ICONS], names);
});

test("the testing harness loads a file, draws and presses its keys", async () => {
  const { load } = await import("./testing.mjs");
  const lib = new URL("./deckd.mjs", import.meta.url).href;
  const dir = mkdtempSync(join(tmpdir(), "deckd-harness-"));
  const file = join(dir, "hello.mjs");
  writeFileSync(file, `import { tile, page, every, run, settings } from ${JSON.stringify(lib)};
let ticks = 0;
tile("hello", (deck) => ({ title: "HELLO", icon: "sparkle", subtitle: \`\${deck.waitingChats.length} CHATS WAIT\`,
  onPress: () => "HI " + String(settings.city || "").toUpperCase() }));
tile("ticks", () => ({ title: \`\${ticks} TICKS\` }));
every(60000, () => { ticks++; });
page("week", (deck, args) => ({ title: String(args.city || "south").toUpperCase(),
  keys: ["MONDAY", "TUESDAY"].map((day) => ({ title: day, onPress: () => \`\${day} IN \${String(args.city).toUpperCase()}\` })) }));
run();
`);
  try {
    const ext = await load(file, { settings: { city: "north" } });
    assert.deepEqual(ext.manifest.tiles, ["hello", "ticks"]);
    const key = ext.tile("hello", { chats: [{ id: "a", name: "api", lane: "turn" }] });
    assert.deepEqual([key.title, key.subtitle, key.icon, key.status], ["HELLO", "1 CHATS WAIT", "sparkle", "idle"]);
    assert.equal(await ext.press(key), "HI NORTH");
    assert.equal(ext.tile("ticks").title, "0 TICKS");
    await ext.tick();
    assert.equal(ext.tile("ticks").title, "1 TICKS", "every() runs on tick()");
    const week = ext.page("week", undefined, { city: "east" });
    assert.deepEqual([week.title, week.keys.map((k) => k.title)], ["EAST", ["MONDAY", "TUESDAY"]]);
    assert.equal(await ext.press(week.key("TUESDAY")), "TUESDAY IN EAST");
    await assert.rejects(ext.press(ext.tile("ticks")), /no tap/);
    assert.throws(() => ext.tile("nope"), /no tile/);
    ext.close();
    const again = await load(file);
    assert.equal(await again.press(again.tile("hello")), "HI ", "each load starts clean, with its own settings");
    again.close();
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("a tile in the spot of a home key", async (t) => {
  const { Plans, Blank, Back } = await import("./deckd.mjs");
  const ext = new Extension();
  ext.tile("radar", () => ({ title: "RADAR" }), { replaces: Plans });
  ext.tile("now", () => ({ title: "NOW" }), { replaces: Blank });
  assert.throws(() => ext.tile("bad", () => ({}), { replaces: Back }), /replaces is one of deckd's home keys/);
  const r = rig(ext, t);
  const manifest = await r.start();
  assert.deepEqual(manifest.replaces, { radar: "plans", now: "blank" });
  const plain = new Extension();
  plain.tile("x", () => ({ title: "X" }));
  const r2 = rig(plain, t);
  assert.equal((await r2.start()).replaces, undefined, "no replaces when none");
});

test("onStart ends before the first draw even when deckd's state comes first, and every() runs never overlap", async (t) => {
  const ext = new Extension();
  let client = null;
  ext.onStart(async () => { await new Promise((r) => setTimeout(r, 300)); client = { name: "READY" }; });
  ext.tile("ready", () => ({ title: client.name }));
  ext.page("detail", () => ({ title: client.name, keys: [] }));
  const r = rig(ext, t);
  await r.start();
  r.send("state", { page: "home", chats: [] }); // as deckd sends it, about 250 ms after initialized
  r.send("page/open", { page: "detail" });
  const first = await r.expect("tiles/set");
  assert.equal(first.params.keys[0].face.words, "READY", "no TILE FAILED before onStart ends");
  assert.equal((await r.expect("page/set")).params.title, "READY");
  assert.throws(() => ext.every(2147483648, () => {}), /at most 2147483647/);
  let running = 0, most = 0, runs = 0;
  ext._closed = false;
  ext._loopEvery(9, 1, async () => { running++; most = Math.max(most, running); runs++; await new Promise((r) => setTimeout(r, 30)); running--; });
  await new Promise((r) => setTimeout(r, 200));
  ext._closed = true;
  assert.ok(runs >= 2, `ran ${runs} times`);
  assert.equal(most, 1, "a run starts only after the last one ends");
});

test("key ids never collide, even with a -2 a title asked for", () => {
  const ext = new Extension();
  ext.page("p", () => ({ keys: [{ title: "DEPLOY 2" }, { title: "DEPLOY" }, { title: "DEPLOY" }] }));
  const sent = [];
  ext._out = { write: (s) => sent.push(JSON.parse(s)) };
  ext._running = true;
  ext._handle({ method: "page/open", params: { page: "p" } });
  const ids = sent.find((m) => m.method === "page/set").params.keys.map((k) => k.id);
  assert.equal(new Set(ids).size, ids.length, ids.join(" "));
});

test("page policy is registered before keys render, and suspension forgets gestures", async (t) => {
  const ext = new Extension();
  const history = [];
  let draws = 0, presses = 0;
  ext.page("timing", (_, args) => {
    draws++;
    return { title: args.name, stay: true, keys: [
      { title: "ADD", refresh: 1, onPress: () => { presses++; return "ADDED"; } },
    ] };
  }, {
    onCall: "yield",
    onShow: ({ args }) => { history.push(["show", args.name]); },
    onSuspend: ({ reason }) => { history.push(["suspend", reason]); },
    onResume: ({ reason }) => { history.push(["resume", reason]); },
    onHide: ({ id }) => { history.push(["hide", id]); },
  });
  ext.page("plain", () => ({}));
  const r = rig(ext, t);
  const capabilities = ["pagePolicies", "pageLifecycle", "easelV1"];
  const init = r.send("initialize", { protocol: 1, name: "latency", capabilities }, true);
  const { result } = await r.expect(init);
  assert.equal(result.sdkVersion, "0.3.0");
  assert.deepEqual(result.pagePolicies, { timing: { onCall: "yield" } });
  assert.equal(result.pageLifecycle, true);
  r.send("initialized");
  const ref = { page: "timing", id: '{"name":"API"}' };
  r.send("page/open", ref);
  const first = (await r.expect("page/set")).params;
  assert.equal(first.title, "API");
  r.send("page/suspend", { ...ref, reason: "call" });
  r.send("page/suspend", { ...ref, reason: "call" });
  r.send("state", { call: { inCall: true } });
  assert.deepEqual(await r.press(first.keys[0].tap.id), { ok: false, word: "GONE" });
  assert.equal(presses, 0);
  r.send("state", { call: { inCall: false } });
  ext.refresh();
  assert.equal(draws, 1);
  assert.equal(ext._due.size, 0);
  assert.deepEqual(history, [["show", "API"], ["suspend", "call"]]);
  r.send("page/resume", { ...ref, reason: "call" });
  const resumed = (await r.expect("page/set")).params;
  assert.deepEqual(resumed, first);
  assert.deepEqual(await r.press(resumed.keys[0].tap.id), { ok: true, word: "ADDED" });
  assert.equal(presses, 1);
  r.send("page/suspend", { ...ref, reason: "call" });
  r.send("page/close", ref);
  r.send("page/open", { page: "plain" });
  await r.expect("page/set");
  await r.stop();
  assert.deepEqual(history, [
    ["show", "API"], ["suspend", "call"], ["resume", "call"], ["suspend", "call"], ["hide", ref.id],
  ]);
});

test("older hosts can show normal pages but cannot silently lose a requested policy", async (t) => {
  for (const [options, capability] of [[{ onCall: "yield" }, "pagePolicies"], [{ onResume() {} }, "pageLifecycle"]]) {
    const ext = new Extension();
    ext.page("p", () => ({}), options);
    const r = rig(ext, t);
    const { error } = await r.expect(r.send("initialize", { protocol: 1 }, true));
    assert.equal(error.code, -32602);
    assert.match(error.message, new RegExp(capability));
    await r.stop();
  }
  const legacy = new Extension();
  assert.throws(() => legacy.page("x", () => ({}), { onCall: "override" }), /yield/);
  assert.throws(() => legacy.page("x", () => ({}), { onHide: true }), /function/);
  const events = [];
  legacy.page("p", () => ({}), { onShow: () => events.push("open"), onHide: () => events.push("close") });
  const r = rig(legacy, t);
  const manifest = await r.start();
  assert.equal(manifest.pagePolicies, undefined);
  assert.equal(manifest.pageLifecycle, undefined);
  r.send("page/open", { page: "p" });
  await r.expect("page/set");
  await assert.rejects(legacy.easel.status(), /easelV1/);
  await r.stop();
  assert.deepEqual(events, ["open", "close"]);
});

test("retired key IDs stay retired when a dynamic page is suspended", async (t) => {
  const ext = new Extension();
  ext.page("inbox", (deck) => ({
    keys: deck.chats.map((chat) => ({ title: chat.name, onPress: () => "OPENED" })),
  }), { onCall: "yield" });
  const r = rig(ext, t);
  const init = r.send("initialize", { protocol: 1, name: "inbox", capabilities: ["pagePolicies", "pageLifecycle"] }, true);
  await r.expect(init);
  r.send("initialized");
  r.send("state", { chats: [{ name: "First" }] });
  r.send("page/open", { page: "inbox" });
  const old = (await r.expect("page/set")).params.keys[0].tap.id;
  r.send("state", { chats: [{ name: "Second" }] });
  const current = (await r.expect("page/set")).params.keys[0].tap.id;
  r.send("page/suspend", { page: "inbox", reason: "call" });
  for (const id of [old, current]) assert.deepEqual(await r.press(id), { ok: false, word: "GONE" });
  await r.stop();
});
