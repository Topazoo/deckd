# deckd calls (browser extension)

Google Meet, and Microsoft Teams on the web, run inside a browser tab, where macOS scripting cannot see their
buttons. This extension reads a call's controls and can focus the meeting tab or operate a button when you use the deck.

## What it does and does not do

- It runs only on `meet.google.com`, `teams.cloud.microsoft`, `teams.microsoft.com` and `teams.live.com` pages.
- It reads the call's own mic, camera, hand, sharing and leave buttons. Leaving takes a hold.
  When Meet asks whether to leave or end the call for everyone, the extension chooses "just leave the call".
- Sharing requires one visible, enabled button labeled **Present now** or **Stop presenting** in Meet,
  or **Share content** or **Stop sharing** in Teams. You choose the window or screen in the browser.
  The browser may require a manual click. The deck shows sharing only after the page offers to stop it.
  With an ambiguous or missing control, the Meetings page opens the call so you can use its controls.
- To focus a call, the worker brings forward only the tab that reported the call and its containing window.
  It cannot be told a tab identifier or destination to open through the bridge.
- It talks only to deckd on this Mac, over `ws://127.0.0.1:47391/meet`. deckd accepts that connection only from this
  extension's two ids: `mfmmeepamehpdbhebaonjpgcnfgmabmf` for the copy deckd writes (the `key` in `manifest.json`
  fixes it) and `fkkacheaknlijmbenbdadndfkdhdgodn` for the Chrome Web Store's copy. The browser sets the Origin of a
  connection itself, so no web page can pretend to be the extension.
- It pairs with deckd before it says anything. Another program can take the port, or send the extension's Origin, so
  each browser and deckd share a key: deckd proves it holds the key first, and only then does the extension prove the
  same, report the call and take presses. The key comes from pairing on the deck, once per browser: the extension's
  pairing page shows six digits, a key on the deck shows the same six in amber, and a hold on that key pairs the
  browser. The extension keeps the key in its own storage, which web pages cannot read, and it never crosses the
  connection after pairing (`internal/bridge/pair.go` has the exchange).
- It asks for one browser permission, storage, to keep that key: no tabs, no history, no other sites.
- It finds each button by the site's own id first, then by its English label. Meet's ids and mute attributes are the
  ones ChrisRegado/streamdeck-googlemeet (MIT) uses; Teams's hang-up button id is the one vivek-nexus/transcriptonic
  and screenpipe use. Teams's mic, camera and hand buttons have not been checked against a live Teams call yet. When
  a site changes, a control reads as unknown and the deck says it cannot tell.

## Install (Dia, Chrome and other Chromium browsers)

`deckd install -yes` writes this extension to `~/.deckd/browser-extension` (`deckd install -extension` writes only
the extension, leaving the plugin alone). Load it in each browser you join calls from (Dia and Chrome are two
browsers, and each pairs on its own):

1. Open the browser's extensions page: `dia://extensions` in Dia, `chrome://extensions` in Chrome.
2. Turn on **Developer mode**.
3. Click **Load unpacked**. In the folder picker press Cmd+Shift+G, type `~/.deckd/browser-extension`, press Return,
   then choose the folder.
4. Check that the id under "deckd calls" is `mfmmeepamehpdbhebaonjpgcnfgmabmf`. deckd refuses any other id but the
   Chrome Web Store copy's, `fkkacheaknlijmbenbdadndfkdhdgodn`.
5. On its pairing page, click **Pair with deckd**. Look for the six digits on the home screen.
   On the console layout the code appears in the middle of the bottom row, or in the Rescan
   position on Meetings. Hold that key for one second only if both codes match.

The deck's call keys appear when you are in a Meet or Teams call in that browser and deckd is running. Join a call
after pairing, or reload a call tab that was already open. After each `deckd install`, press the extension's reload
button on the extensions page. If Meetings says **Reload extension**, the browser is still
running the earlier worker. Reload **deckd calls** on the browser's extensions page, then
refresh existing Meet or Teams tabs when convenient. **Reload call tab** means the worker
is current and the page is still using an earlier script. Reloading a live call tab can
interrupt the call, so do this between calls. Pairing survives these reloads. Until then
the deck counts the call for overlap detection and blocks its controls.

A Meet tab's key that says OLD DECK EXTENSION means the browser runs a copy that could
not pair; reload it and pair it again. `deckd doctor` lists the paired browsers and what it last saw, and
`deckd unpair` forgets one. A browser learns it was forgotten at its next call: its toolbar button then shows PAIR
and opens the pairing page. When a step fails, the extension's service worker console (the "service worker" link on the
extensions page) says which, in lines that start with `deckd calls:`.

## Icons and the Chrome Web Store

The icons are not in this folder: deckd draws them when it writes the extension (`render.ExtensionIcon`, a microphone
on the deck's amber key), at the sizes `manifest.json` names, as it draws the Stream Deck plugin's. So load the folder
deckd writes, not this one.

`deckd bundle -extension-zip deckd-calls.zip` writes the zip the Chrome Web Store takes: these files and the icons,
with the manifest's `key` left out, since the store gives the extension an id of its own. The store's listing links
to [the privacy policy](../../docs/privacy.md). A copy installed from the store has the store's id, which deckd
accepts as well. Until the store publishes the extension, load it unpacked as above.

## Checks

`node --test integrations/browser-extension/test/*.test.mjs` runs the content script against fake Meet and Teams
pages, and the service worker's pairing against a fake deckd, with the same proof and pairing values
`internal/pairing` checks. `internal/bridge`'s tests also run the real `worker.js` in Node against the real bridge,
pairing on the deck included.
The fake pages hold only what the script looks at; whether Meet and Teams still use these ids shows only in a real
call.
