// A count on a key, written with deckd.mjs: tap the key for its page, ADD ONE with a tap, RESET with a one-second
// hold. The page's line says how many chats wait on you.
//
// In deckd's settings ("start" is where the count begins), and "counter:count" in the grid:
//
//   "extensions": {"counter": {"command": ["node", "/path/to/counter.mjs"], "settings": {"start": 10}}}
//
// deckd runs it with a short PATH, so give node's full path if it is not in /opt/homebrew/bin or /usr/local/bin.

import { onStart, page, run, settings, tile } from "../deckd.mjs";

let count = 0;

onStart(() => {
  count = Number(settings.start ?? 0);
});

const counter = page("counter", (deck) => ({
  title: "COUNTER",
  subtitle: `${deck.waitingChats.length} CHATS WAIT`,
  keys: [ // after BACK and the title, in order
    { title: "ADD ONE", icon: "plus-circle", onPress: () => { count++; return "ADDED"; } },
    { title: "RESET", icon: "clock-counter-clockwise", onHold: () => { count = 0; return "RESET"; } }, // only a hold
  ],
}));

tile("count", () => ({ title: String(count), subtitle: "COUNTED", style: "number", opens: counter })); // "counter:count"

run({ version: "1.0.0" });
