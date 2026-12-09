# deckd calls (browser extension)

Google Meet, and Microsoft Teams on the web, run inside a browser tab, where macOS scripting cannot see their
buttons. This small extension can: it reads a call's mic, camera, hand and leave buttons and presses them when you
press a key on the deck.

## What it does and does not do

- It runs only on `meet.google.com`, `teams.cloud.microsoft`, `teams.microsoft.com` and `teams.live.com` pages.
- It reads the call's own buttons and clicks one when deckd asks for mic, camera, hand or leave. Leave needs a hold on
  the deck; when Meet asks whether to leave or end the call for everyone, it chooses "just leave the call".
- It talks only to deckd on this Mac, over `ws://127.0.0.1:47391/meet`. deckd accepts that connection only from this
  extension's id (`mfmmeepamehpdbhebaonjpgcnfgmabmf`), which the `key` in `manifest.json` fixes; the browser sets the
  Origin of a connection itself, so no web page can pretend to be the extension.
- It pairs with deckd before it says anything. Another program can take the port, or send the extension's Origin, so
  the two share a key: deckd proves it holds the key first, and only then does the extension prove the same, report
  the call and take presses. The key is `pairing.json`, which `deckd install` writes beside these files; web pages
  cannot read it, and it never crosses the connection (`internal/bridge/pair.go` has the exchange).
- It asks for no browser permissions: no tabs, no history, no other sites.
- It finds each button by the site's own id first, then by its English label. Meet's ids and mute attributes are the
  ones ChrisRegado/streamdeck-googlemeet (MIT) uses; Teams's hang-up button id is the one vivek-nexus/transcriptonic
  and screenpipe use. Teams's mic, camera and hand buttons have not been checked against a live Teams call yet. When
  a site changes, a control reads as unknown and the deck says it cannot tell.

## Install (Dia, Chrome and other Chromium browsers)

`deckd install -yes` writes this extension, with its pairing key, to `~/.deckd/browser-extension`. Load that copy, not
this folder: this one has no key, and deckd refuses it.

1. Open the browser's extensions page: `dia://extensions` in Dia, `chrome://extensions` in Chrome.
2. Turn on **Developer mode**.
3. Click **Load unpacked**. In the folder picker press Cmd+Shift+G, type `~/.deckd/browser-extension`, press Return,
   then choose the folder.
4. Check that the id under "deckd calls" is `mfmmeepamehpdbhebaonjpgcnfgmabmf`. deckd refuses any other id.

The deck's call keys appear when you are in a Meet or Teams call in that browser and deckd is running. Join a call
after loading the extension, or reload a call tab that was already open. After each `deckd install`, press the
extension's reload button on the extensions page. A Meet tab's key that says OLD DECK EXTENSION means the browser runs a
copy without the key (loaded before deckd paired, or from another folder); `deckd doctor` says what it saw.

## Checks

`node --test integrations/browser-extension/test/*.test.mjs` runs the content script against fake Meet and Teams
pages, and the service worker's pairing against a fake deckd, with the same proof values `internal/pairing` checks.
The fake pages hold only what the script looks at; whether Meet and Teams still use these ids shows only in a real
call.
