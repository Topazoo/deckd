"use strict";

// Each picture is a frame from the deckd renderer using sample values.
// The interactive hotspots only switch frames in this local demo.
const scenes = {
  cache: ["cache", "A hit takes 2 ms. A miss takes 84 ms.", 12, "Origin", "origin", "Tap <b>Origin</b> to follow a cache miss."],
  origin: ["cache", "Fetch the data, fill the cache, then send the response.", 0, "Back", "update", "Fetch, fill and send. Tap <b>Back</b> for the next reading."],
  update: ["cache", "The new cache miss took 39 ms.", 12, "Origin", "origin", "The next miss took <b>39 ms</b>. Tap <b>Origin</b> to inspect it."],
  relay: ["relay", "A satellite link with a 27 ms uplink, a 6 ms relay and a 45 ms downlink.", 0, "Back", "cache", "Claude’s diagram spans ten keys. Tap <b>Back</b> for the cache."],
  call: ["call", "Zoom controls with the microphone on.", 14, "Mute the demo microphone", "muted", "Tap <b>Mic</b> to mute the sample call."],
  muted: ["call", "Zoom controls with the microphone muted.", 14, "Unmute the demo microphone", "call", "Muted. Tap <b>Mic</b> to unmute the sample call."]
};
const deck = document.querySelector(".deck");
const options = document.querySelectorAll("[data-scene]");
const caption = document.querySelector("figcaption");

function show(id, moveFocus = false) {
  const [tab, label, target, name, next, hint] = scenes[id];
  const keys = document.createDocumentFragment();
  let active;
  for (let n = 0; n < 15; n++) {
    const key = document.createElement(n === target ? "button" : "span");
    key.className = "key";
    key.style.backgroundPosition = (n % 5 * 25) + "% " + (Math.floor(n / 5) * 50) + "%";
    if (n === target) {
      active = key;
      key.classList.add("active");
      key.setAttribute("aria-label", name);
      key.addEventListener("click", () => show(next, true));
    }
    keys.append(key);
  }
  options.forEach(option => option.setAttribute("aria-pressed", String(option.dataset.scene === tab)));
  deck.setAttribute("aria-label", label);
  deck.style.setProperty("--image", "url(" + id + ".png)");
  deck.replaceChildren(keys);
  caption.innerHTML = hint;
  if (moveFocus) active.focus({preventScroll: true});
}
const previews = Object.keys(scenes).map(id => {
  const frame = new Image();
  frame.src = id + ".png";
  return frame;
});
deck.setAttribute("role", "group");
options.forEach(option => option.addEventListener("click", () => show(option.dataset.scene)));
document.querySelector(".demo-options").hidden = false;
show("cache");

const button = document.getElementById("copy");
const code = document.getElementById("code");
const notice = document.getElementById("notice");
button.hidden = false;
button.addEventListener("click", async () => {
  let copied = false;
  try {
    await navigator.clipboard.writeText(code.textContent);
    copied = true;
  } catch {
    // Private windows and some local previews don't expose Clipboard API.
    const range = document.createRange();
    range.selectNodeContents(code);
    const selected = window.getSelection();
    selected.removeAllRanges();
    selected.addRange(range);
    try { copied = document.execCommand("copy"); } catch {}
    if (copied) selected.removeAllRanges();
  }
  notice.textContent = copied ? "Copied. Paste in Terminal and press Return." : "Commands selected. Press ⌘C to copy.";
});

// Installation steps. Keep the clipboard identical to the visible commands.
const installer = document.getElementById("mode");
const fresh = document.getElementById("fresh");
const upgrade = document.getElementById("upgrade");
const installCommands = code.textContent;
const updateCommands = ["brew update", "brew upgrade topazoo/deckd/deckd", "deckd install -console -yes"].join("\n");
installer.hidden = false;
for (const choice of [fresh, upgrade]) {
  choice.addEventListener("click", () => {
    fresh.setAttribute("aria-pressed",String(choice === fresh));
    upgrade.setAttribute("aria-pressed",String(choice === upgrade));
    code.textContent = choice === fresh ? installCommands : updateCommands;
    notice.textContent = "";
  });
}

const brewSteps = document.getElementById("homebrew");
function revealInstall() {
  if (location.hash === "#homebrew") brewSteps.open = true;
}
window.addEventListener("hashchange", revealInstall);
document.querySelector('a[href="#homebrew"]').addEventListener("click",()=>{brewSteps.open=true});
revealInstall();
