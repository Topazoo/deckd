import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { Easel, EaselError, sketch } from "./deckd.mjs";
import { cacheMap } from "./examples/cache.mjs";

test("custom art keeps its geometry, physical key cells and nested data", () => {
  const data = {
    id: "latency", label: "P95", child: {
      title: "Breakdown", kind: "trend",
      nodes: [{ label: "Latency", sample: { values: [90, 84, 47], unit: "ms", at: "2026-04-04T00:00:00Z" } }],
    },
  };
  const builder = sketch()
    .line(1, 2, 4, 9, "violet", 1).arrow(3, 4, 5, 6).box(0, 2, 4, 6).rect(0, 0, 99, 39, "#12fabc")
    .circle(10, 10, 5, "white", 3).dot(10, 10, 1).path([1, 1, 2, 2, 3, 1])
    .curve(3, 4, 5, 6, 7, 8, 9, 10, "#123456", 2)
    .arc(50, 30, 7, 135, 210, "mint", 4).polygon([72, 2, 72, 4, 74, 3], "red")
    .glyph(30, 10, "db").badge(70, 30, "P95").text(90, 6, "Time").station(10, 30, "cyan")
    .value(90, 13, "latency", "white").hotspot(4, 0, { ...data, value: "47 ms" });
  const result = builder.build();
  assert.deepEqual(result.ink[7], { op: "curve", points: [3, 4, 5, 6, 7, 8, 9, 10], color: "#123456", width: 2 });
  assert.deepEqual(result.ink[8], { op: "arc", points: [50, 30, 7, 135, 210], color: "mint", width: 4 });
  assert.deepEqual(result.ink[14], { op: "value", points: [90, 13], color: "white", text: "latency" });
  assert.deepEqual(result.nodes[0], { ...data, value: "47 ms", x: 4, y: 0 });
  data.child.title = "Changed";
  result.nodes[0].child.title = "Another edit";
  result.ink[2].points[0] = 42;
  assert.equal(builder.build().nodes[0].child.title, "Breakdown");
  assert.equal(builder.build().ink[2].points[0], 0);
  assert.throws(() => builder.hotspot(4, 0, data), /same key/);
  assert.throws(() => builder.hotspot(5, 1, data), /column/);
  assert.throws(() => builder.line(1, 2, 3, 4, "cyan", 0), /width/);
  assert.throws(() => builder.path([0, 1, 0.5, 4]), /integers/);
});

// A local executable records its stdin. No credentials, network requests or physical device.
function fakeCLI(t) {
  const dir = mkdtempSync(join(tmpdir(), "easel-sdk-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const bin = join(dir, "deckd test");
  writeFileSync(bin, `#!/usr/bin/env node
const fs = require("node:fs");
const [group, op] = process.argv.slice(2);
if (group !== "easel" || process.argv.length !== 4) process.exit(2);
const req = JSON.parse(fs.readFileSync(0, "utf8"));
fs.appendFileSync(process.argv[1] + ".log", JSON.stringify({ op, req }) + "\\n");
if (op === "render") {
  process.stdout.write(Buffer.from("89504e470d0a1a0a", "hex"));
} else if (op === "rpc") {
  if (req.id === "stale") {
    console.log(JSON.stringify({ ok: false, error: "revision changed", visible: false, connected: true, ready: true }));
    process.exitCode = 1;
  } else if (req.id === "malformed") {
    console.log("secret diagnostics");
  } else {
    console.log(JSON.stringify({ ok: true, ready: true, connected: true, visible: false, queued: true, revision: 2,
      disposition: "library_only", reason: "meeting has priority", cursor: 4 }));
  }
}
`, { mode: 0o700 });
  return { client: new Easel(bin), log: () => readFileSync(bin + ".log", "utf8").trim().split("\n").map(JSON.parse) };
}

test("script APIs deliver JSON exclusively on stdin and preserve exact requests", async (t) => {
  const { client, log } = fakeCLI(t);
  const board = cacheMap();
  board.title = "Read $() & echo";
  const first = await client.status();
  assert.equal(first.disposition, "library_only");
  const drawn = await client.draw(board);
  assert.equal(drawn.visible, false);
  assert.equal(drawn.reason, "meeting has priority");
  const patch = { path: ["miss"], revision: drawn.revision, value: "39 ms" };
  const trace = { path: ["origin"], revision: 3, trace: ["read", "store"] };
  await client.patch(board.id, patch);
  await client.patch(board.id, trace);
  await client.follow(board.id, first.cursor, 2);
  await client.clear(board.id);
  const png = await client.render(board);
  assert.equal(Buffer.from(png).toString("hex"), "89504e470d0a1a0a");
  const id = board.id;
  assert.deepEqual(log(), [
    { op: "rpc", req: { op: "status" } },
    { op: "rpc", req: { op: "draw", board } },
    { op: "rpc", req: { op: "patch", id, patch } },
    { op: "rpc", req: { op: "patch", id, patch: trace } },
    { op: "rpc", req: { op: "follow", id, after: 4, seconds: 2 } },
    { op: "rpc", req: { op: "clear", id } },
    { op: "render", req: board },
  ]);
});

test("a rejection keeps its structured response and invalid messages never reach the process", async (t) => {
  const { client, log } = fakeCLI(t);
  await assert.rejects(client.patch("stale", { path: ["hit"], value: "4 ms", revision: 1 }), (err) =>
    err instanceof EaselError && err.response?.ok === false && err.message === "revision changed");
  await assert.rejects(client.status("malformed"), (err) => err instanceof EaselError && !err.message.includes("secret"));
  await assert.rejects(client.follow("counter", 2, 16), /1–15/);
  await assert.rejects(client.follow("counter", -1), /cursor/);
  await assert.rejects(client.draw({ ...cacheMap(), source: "Claude" }), /source/);
  await assert.rejects(client.render({ ...cacheMap(), title: "🧊".repeat(10000) }), /32 KiB/);
  await assert.rejects(client.patch("demo", { path: ["hit"], sample: { values: [NaN] } }), /finite/);
  await assert.rejects(new Easel(join(tmpdir(), "no-such-deckd-bin")).status(), /DECKD_BIN/);
  assert.equal(log().length, 2);
});
