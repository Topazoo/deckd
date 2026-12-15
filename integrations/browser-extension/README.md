# deckd calls 0.5.0

Use this extension with [deckd 0.3.0](../../README.md#install) for Google Meet and Microsoft Teams
in Chromium browsers. It reads the available controls, brings the meeting tab forward and responds
to your key presses. [Zoom and Safari](../../docs/integrations.md#calls) use separate Mac controls.
The native Teams app is outside the scope of this extension.

## What it does and does not do

- It runs only on `meet.google.com`, `teams.cloud.microsoft`, `teams.microsoft.com` and `teams.live.com` pages.
- It reads the call's own mic, camera, hand, sharing and leave buttons. Leaving takes a hold.
  When Meet asks whether to leave or end the call for everyone, the extension chooses "just leave the call".
- Sharing requires one visible, enabled button labeled **Present now** or **Stop presenting** in Meet,
  or **Share content** or **Stop sharing** in Teams. You choose the window or screen in the browser.
  The browser may require a manual click. The deck shows sharing only after the page offers to stop it.
  If the deck cannot identify a unique control, return to the call to share there.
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
- The [manifest](manifest.json) requests `storage` for pairing and loads a script on the four meeting
  sites above. It requests no general tabs or history access. See the [data and permissions guide](../../docs/privacy.md).
- It finds each button by the site's own id first, then by its English label. Meet's ids and mute attributes are the
  ones ChrisRegado/streamdeck-googlemeet (MIT) uses; Teams's hang-up button id is the one vivek-nexus/transcriptonic
  and screenpipe use. Teams's mic, camera and hand buttons have not been checked against a live Teams call yet. When
  a site changes, a control reads as unknown and the deck says it cannot tell.

## Install (Dia, Chrome and other Chromium browsers)

`deckd install -console -yes` and `deckd install -yes` write `~/.deckd/browser-extension`.
Use `deckd install -extension` to refresh just that folder. With the Stream Deck app running and
the deckd profile visible, repeat the steps below in each browser you use for meetings.

1. Open the browser's extensions page: `dia://extensions` in Dia, `chrome://extensions` in Chrome.
2. Turn on **Developer mode**.
3. Click **Load unpacked**. In the folder picker press Cmd+Shift+G, type `~/.deckd/browser-extension`, press Return,
   then choose the folder.
4. Check that the id under "deckd calls" is `mfmmeepamehpdbhebaonjpgcnfgmabmf`. deckd refuses any other id but the
   Chrome Web Store copy's, `fkkacheaknlijmbenbdadndfkdhdgodn`.
5. Click **Pair with deckd**. In Console, open **Meeting → Setup**. On classic Home, look at the
   bottom-right key. Match the six digits to the browser and hold that key for one second.
   The request expires after two minutes.
6. Wait for **Paired** in the browser. Open a new meeting tab and check the call controls.
   [Console](../../docs/console.md#one-meeting-page) has separate keys for the call mic and Mac input.

## After an upgrade

Between calls, reload **deckd calls** on the browser's extensions page and refresh existing Meet
or Teams tabs. Pairing survives these reloads. Refreshing an active tab can interrupt a call.

| Console message | What to do |
| --- | --- |
| **Reload ext** | Reload the extension, then refresh the meeting tab. |
| **Reload tab** | Refresh the meeting tab to pick up the current content script. |
| **Pair request** | Open **Meeting → Setup** and verify the code on both screens. |

An outdated worker or tab can still report a meeting. deckd counts that meeting when checking
for overlapping calls and disables its unverified controls.

A Meet tab's key that says OLD DECK EXTENSION means the browser runs a copy that could
not pair. Reload it and pair it again. `deckd doctor` reports the last connection.
`deckd unpair` lists pairing IDs. To forget one browser, run `deckd unpair <id>` with its listed ID.
Open the extension's toolbar button to pair again. For diagnostics, look for `deckd calls:` in the
service worker console on the browser's extensions page.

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
