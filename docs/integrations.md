# Integrations

Start with [installation](../README.md#install). Run `deckd --version` for the CLI build and
`deckd doctor` to check the installed plugin, linked tools, account access and browser pairing.
The settings below live in [`~/.config/deckd/config.json`](settings.md). Merge only the options
you use. The [Console preset](console.md#existing-settings) and classic Home share this file.

## Coding sessions and usage

| Source | What you can see | Setup |
| --- | --- | --- |
| Claude Code | Chats on classic Home. **Waiting** in Console shows sessions needing attention. | deckd reads Claude Code's session files and transcripts. Opening a Terminal tab or [running a command there](commands.md) requires macOS Terminal and Automation access. |
| Claude usage | Five-hour and weekly limits, reset times and spend limits when reported | [Configure the status line](#claude-usage). |
| Codex in Console | Recent threads and usage reports. Recent activity alone cannot tell you whether a thread is waiting. | Reads the local thread index and session reports under `CODEX_HOME` or `~/.codex`. Set `"codexRecent": false` or `"codexUsage": false` to turn off either source. |
| Claude Code and Codex drawings | A plan, diagram or custom sketch that can update as the chat progresses | Enable `"easel": true` on an existing layout or use Console. [Connect each client](easel.md#local-client-configuration) separately. |

The optional [deck-state plugin](../integrations/claude-code/README.md) exports Claude session
events for other programs. Neither layout needs it.

## Claude usage

Find the executable with `command -v deckd`. If you have no status line command, merge this
entry into `~/.claude/settings.json`, using the path from your Mac.

```json
{
  "statusLine": {
    "type": "command",
    "command": "/opt/homebrew/bin/deckd statusline"
  }
}
```

Claude Code has one status line command. `deckd statusline` consumes the JSON on standard input
and prints nothing. If you already use a formatter, keep it and arrange for your wrapper to pass the
same input to deckd. Check **Week used** on Console or **Claude used** on classic Home once
Claude Code reports usage.

deckd saves only the reported usage windows in `~/.deckd/statusline.json`, including spend amounts
when provided. A report with no usable numbers leaves the last file in place. The extra-usage
indicator reads `oauthAccount.hasExtraUsageEnabled` from `~/.claude.json`.

## Developer tools

| Integration | What it does | What it needs |
| --- | --- | --- |
| GitHub | Classic Home surfaces PRs mentioned by chats. Console separates authored PRs from review requests and shows failing CI. | Sign in with `gh`. Check with `gh auth status`. [Command holds](commands.md) require explicit settings. |
| Atlantis | Shows plans and their change counts for PRs | Add `atlantis` to `tools` or set `atlantisUser` for a user account. Enable the `apply` gate separately to act on a plan. |
| AWS | Checks sign-in and which roles respond. The role keys open the AWS console. | Configure AWS CLI SSO profiles, then set `ssoSession`, `aws.roles` or `awsPortal`. Role links need the portal URL. |
| CloudWatch | Updates a metric on an Easel drawing once a minute for 15 minutes | A local AWS profile with access to the metric. Inspect the query and hold **Start read** on the deck. [Metric details](easel.md#measured-values). |
| Docker in Console | Local container health and exposed ports. **Macros → Debug** opens Docker Desktop and copies a logs command. | Docker Desktop on this Mac. deckd reads the local Desktop socket. The logs command stays on the clipboard until you run it. |
| Your own widgets | Live gauges, animations, pages and actions | [JavaScript and TypeScript](../sdk/typescript/README.md), [Python](../sdk/python/README.md), [Go](../EXTENDING.md) or the [JSON-RPC protocol](protocol.md). |

## Desktop apps

- **Browsers** — Set `browser` for the app that opens links, or `browsers` to list tabs from
  several apps. Allow Automation for the browsers you choose. The supported apps are Dia, Chrome,
  Brave, Edge, Vivaldi, Chromium and Safari.
- **Slack** — Enable `slack` in `tools` or configure your workspace and channels. The macOS Dock
  badge can cover several workspaces. With `slack.team` and the `consoleslack` tile on the visible
  layout, deckd can also read matching sidebar rows through Accessibility. A recent link alone
  does not establish that a message is unread.
- **Spectrum** — In Console, open **Fun → Spectrum** and hold **Start mic**. Allow microphone access if
  prompted. The audio meter processes input in memory. The [tour examples](../examples/tour/README.md)
  use simulated readings and need no microphone.

## Calls

| Provider | Setup and controls |
| --- | --- |
| Zoom on macOS | Allow Accessibility and Automation for System Events. deckd reads the Meeting menu. Share opens Zoom's picker. |
| Meet and Teams in Chromium browsers | [Load and pair deckd calls 0.5.0](../integrations/browser-extension/README.md). The browser controls sharing and asks you to choose what to show. |
| Meet and Teams in Safari | Include Safari in `browser` or `browsers`. Allow Automation and Accessibility. Keep the call tab visible in its window. Setup uses the page's buttons. |
| Granola | With Granola installed, hold **Transcribe** in Console or **Record in Granola** on the classic call page. On macOS 14.2+, Core Audio can report when Granola is using input. deckd cannot verify the resulting transcript. |

A call can expose mic, camera, raised hand, sharing and leave controls. Availability depends on the
provider and whether deckd can identify a single active call. Leaving takes a one-second hold.
For Safari, the Meet mic, camera and leave buttons have been observed in a live call. Teams controls
and Meet's hand button there still need live verification. Use the call window for missing controls.

### Console

On the [Meeting page](console.md#one-meeting-page), **Mac muted** at the top center controls the Mac
input for every app using it. **Call muted** at the bottom right controls the call. If both are muted,
each requires a separate tap. You can still reach the Mac input when several calls are open or a browser
needs a reload. Outside a call the bottom-right mic key controls the Mac.

A call takes priority over a drawing. Updates continue in the Easel library. Open **Tools → Easel**
after the call to return to the drawing.

### Classic Home

In a recognized call, **Mic** and **Camera** target the meeting. If the meeting mic is on and the Mac
input is muted, **Mac mic muted** lets you restore the Mac input. Outside a call **Mic** controls
the Mac input and Camera is inactive.

The call key opens the full controls and appears in the bottom row by default. Choose row 1–3 with
`callRow` or set it to `-1` to leave Home alone. Find a displaced key on **More**. If Home has no
`mic` tile, the call can use several positions in the row.

## Calendar

Copy your calendar's private iCalendar feed URL. For Google Calendar use the secret iCal address.
For Outlook use the published ICS link. Run this in Terminal and paste the address at the prompt
to store it in Keychain.

```sh
security add-generic-password -U -s "deckd calendar" -a ics -w
```

Set `calendarEmail` to filter out declined events. `deckd doctor` reads the feed and reports how
many events it found. Open **Meeting → Agenda** in Console or **More → Meetings** on classic Home.
For an event with a supported video link, Join is available from five minutes before the start until
ten minutes after. During a Console call, look under **Meeting → Setup** for the calendar.
