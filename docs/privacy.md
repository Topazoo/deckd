# Privacy for the deckd calls browser extension

The Chromium extension reads the controls of Google Meet and Microsoft Teams tabs and relays button
presses from deckd on the same Mac. This page covers the [browser extension](../integrations/browser-extension/).
The [macOS plugin](../SECURITY.md) can separately read tabs through AppleScript, monitor microphone
levels with Spectrum, or ask Granola to start recording.

## What it reads

The content script runs on HTTPS pages on `meet.google.com`, `teams.cloud.microsoft`,
`teams.microsoft.com` and `teams.live.com`. It inspects button identifiers, labels and attributes
to infer whether you have joined and which controls are available. It looks for a Meet meeting
path. On Teams the script also checks pages outside an active call.

- A report can include the site, page origin and path, joined status, mic, camera, raised hand,
  screen sharing and availability of a leave button. **Paths can include meeting or other identifiers.**
  The extension leaves out the query string and fragment.
- The browser worker uses tab IDs locally. It sends a temporary session number, whether it can focus
  the tab and whether the script needs reloading. When it sees multiple joined tabs, it reports
  ambiguity instead of picking one to control.
- Pairing sends the browser brand so you can recognize the pairing in `deckd unpair`.
- The extension does not capture audio, camera images or screen contents. It does not collect
  chat messages or participant lists.

## Where it goes

The worker communicates with the calls bridge at `127.0.0.1:47391`. It verifies the pairing before
sending call reports. Reports update on changes and about every ten seconds while connected.
The extension has no analytics or remote reporting service.

The Mac plugin uses the report for call keys. A press can bring the matching tab and window forward,
toggle a recognized control, open the browser's sharing picker, stop sharing or leave a call.
You choose what to share in the browser. Actions in the meeting are visible to the meeting service.

**Other software may receive this data.** A deckd extension you install can subscribe to `call`,
including the page address. The separate `tabs` subscription can include tab titles and URLs from
configured browsers. Extensions run with your user account and control their own storage and network
access. Review their code before installing them.

## What is kept

- The worker keeps tab state in memory. Disconnecting a content script removes that tab's entry.
  The extension stores its pairing ID and key in browser-local extension storage. Removing the
  extension clears that storage.
- The Mac stores each browser's pairing ID, name, date and key in `~/.deckd/pairings.json`.
  Run `deckd unpair` to list pairings, then `deckd unpair <id>` to forget one on the Mac.
- The plugin can log connections, pairing events and action receipts, including which call control
  you used. The last-frame image can show the meeting status. Other features such as opening a meeting
  link can write a URL to an action receipt. See [local files](../SECURITY.md#files-the-deck-writes).
- Console's Decision and Action keys keep elapsed-time markers in memory. A completed review expires
  after an hour, when replaced by a new session or when the plugin restarts. A copied recap stays on
  your clipboard according to your Mac's settings.

## Permissions

The [manifest](../integrations/browser-extension/manifest.json) requests `storage` and installs a content
script on the four sites above. The worker uses browser tab and window functions to focus a connected
call and to open the pairing page. It does not request the general `tabs` or `history` permissions.

## Changes and questions

The repository history records changes to this policy. For general questions, [open an issue](https://github.com/Topazoo/deckd/issues).
For security concerns, [report privately](../SECURITY.md#reporting-a-problem). Leave meeting URLs and pairing details out of public reports.
