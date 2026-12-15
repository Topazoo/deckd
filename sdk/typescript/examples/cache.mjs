// A custom two-route map. All readings are synthetic. With no arguments this
// prints a PNG to stdout. Only --draw and --update contact the local deck.
import { pathToFileURL } from "node:url";
import { easel, sketch } from "../deckd.mjs";

const fast = "#58f6cd", slow = "#ffab54";
const id = "demo-cache-path";

export function cacheMap() {
  const art = sketch()
    .arrow(15, 8, 24, 8, "cyan", 2)
    .arrow(36, 8, 45, 8, fast, 2)
    .line(54, 8, 62, 8, fast, 2)
    .arrow(78, 8, 84, 8, fast, 2)
    .glyph(10, 8, "web", "cyan").text(10, 16, "Read")
    .glyph(30, 8, "branch", "cyan").text(30, 16, "Cache")
    .station(50, 8, fast).text(50, 16, "Hit", fast)
    .value(70, 8, "hit").text(70, 16, "Fast", fast)
    .glyph(90, 8, "check", fast).text(90, 16, "Reply")
    // A miss peels away from the main line and rejoins it at Reply.
    .curve(34, 11, 41, 15, 37, 22, 32, 26, slow, 2)
    .station(30, 28, slow).text(30, 36, "Miss", slow)
    .arrow(34, 28, 44, 28, slow, 2)
    .glyph(50, 28, "db", slow).text(50, 36, "Origin")
    .line(56, 28, 61, 28, slow, 2)
    .value(70, 28, "miss").text(70, 36, "Slow", slow)
    .curve(78, 28, 87, 28, 97, 28, 97, 14, slow, 2)
    .polygon([95, 14, 99, 14, 97, 10], slow).text(90, 36, "Fill")
    // The gauge is measured against a 270-degree sweep.
    .arc(10, 28, 7, 135, 270, "slate", 3)
    .arc(10, 28, 7, 135, Math.round(0.86 * 270), fast, 3)
    .text(10, 28, "86%").text(10, 36, "Hit rate")
    .hotspot(1, 0, {
      id: "cache", label: "Cache",
      detail: "In this simulation 86 of 100 reads find an entry. The other 14 fetch it from the origin.",
    })
    .hotspot(3, 0, { id: "hit", label: "Hit", value: "2 ms", detail: "The cached value is current." })
    .hotspot(2, 1, {
      id: "origin", label: "Origin",
      child: { title: "Origin path", kind: "metro", nodes: [
        { id: "read", label: "Fetch", icon: "db", detail: "Read the source of truth." },
        { id: "store", label: "Fill", icon: "queue", detail: "Cache the result for later reads." },
        { id: "send", label: "Send", icon: "check", detail: "Return the fresh result to the caller." },
      ] },
    })
    .hotspot(3, 1, { id: "miss", label: "Miss", value: "84 ms", detail: "This timing includes fetching the missing entry." });

  return { id, title: "Demo cache", purpose: "Why can the same read take two different paths?", ...art.build() };
}

async function main() {
  switch (process.argv[2]) {
    case undefined:
      process.stdout.write(await easel.render(cacheMap()));
      return;
    case "--draw":
      console.log(await easel.draw(cacheMap()));
      return;
    case "--update": {
      const { revision } = await easel.status(id);
      if (!revision) throw new Error("Run with --draw first");
      console.log(await easel.patch(id, { revision, path: ["miss"], value: "39 ms" }));
      return;
    }
    default:
      throw new Error("Run with no arguments for a PNG, --draw to publish or --update to revise the demo");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) await main();
