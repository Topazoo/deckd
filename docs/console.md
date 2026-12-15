# Live console on macOS

Console uses the standard 15-key deckd profile. It adds live dashboards, call controls and the Easel drawing service.

![Console with sample waiting counts, weekly usage, apps and device controls](media/console-home.png)

## First install

The [Mac installer](../README.md#mac-installer) sets up Console on first launch when no settings exist.
With [Homebrew](../README.md#install-with-homebrew), run `deckd install -console -yes` using deckd 0.3.0 or later.
Quit and reopen the Stream Deck app. Accept the profile if prompted. The first key on Home
should show **Waiting**. To try a drawing, open **Tools → Easel** and select **Night Shift**.
If you've already saved drawings, look under **Examples**.

Connect [Claude Code or Codex](easel.md#local-client-configuration) separately. For Meet and Teams,
follow the [browser pairing steps](../README.md#permissions-macos-will-ask-for). If you already loaded
the browser extension, reload it to pick up deckd calls 0.5.0. When pairing, use **Meeting → Setup**
in Console even if the browser refers to the classic Home screen.

## Existing settings

`-console` creates a preset only if the settings file is missing. If you already have
`~/.config/deckd/config.json`, keep your other settings and merge the fields below. You can move the
tiles to suit your workflow. If you use `layouts.home`, put the three rows there instead of adding
`grid`. To keep your current Home and add drawings alone, set `"easel": true` and skip the preset.

```json
{
  "console": true,
  "callRow": -1,
  "grid": [
    ["consoleagents","consoleclaude","consolecodex","consolemacros","consoleusage"],
    ["consoleslack","consolemeeting","consolegithub","consolebrowsers","consoletools"],
    ["consoleaws","consoledocker","consolefun","consolecamera","consolemic"]
  ]
}
```

Set `consoleStill` to true to suppress the GitHub orbit, rotating browser stack and animated alerts. The same data keeps updating. Test a candidate config with `DECKD_CONFIG=/absolute/path/to/config.json deckd preview`. Preview defaults to dry-run actions and leaves the call bridge port to the actual plugin. Keep its local URL private.

## Your local setup

The public distribution uses vector icons and a generated skyline. Keep optional personal artwork
beside the configuration under `theme/art/<symbol>.png` and `theme/scenes/<state>.png`. Scene names
are idle, working, waiting and failed. Use regular PNG files up to 2 MiB each and 32 MiB total,
up to 4096 × 2048 and two million pixels per file. Restart the plugin to reload them.
The binaries and SDKs do not embed that directory.

To place a timer in Tools, set `consoleTimer` to a registered extension tile such as `focus:timer`.
The timer is optional. Keep your extension commands, credentials and grid under your own settings
directory.

## Reading the deck

- **Waiting** counts Claude sessions that need attention. A plus is a lower bound. A dash means coverage is missing. Codex offers recent sessions without inferring that an agent is waiting. Tap either provider's Home key for its displayed conversation. Waiting opens the directory.
- **Weekly use** shows Claude above Codex, using the same marks as their chat keys. A dash means no verified current reading. Open the page for reset times.
- **Slack** shows the macOS badge. The page separates recent links and channels from unread evidence. Open DMs, Threads, or Activity for the corresponding view.
- **GitHub** counts authored open pull requests, including drafts. The page separates direct review requests from the authored list. CI failures take priority on Home. A partial or stale search suppresses the total.
- **Tools** shows a warning if local action receipts have issues. The reading covers this application, not the entire Mac. Background auto-approval is never armed by the console layout itself.
- **AWS** counts active roles over configured roles. **Docker** shows running containers or faults. Health status is shown only where available.
- **Fun** opens the panoramic scene, game, gallery and Spectrum. Spectrum needs an explicit start and Mac microphone access. Audio is processed in memory.
- **Back** is top left. Tap it for one level or hold for Home. The two short bars mark a hold. A padlock indicates an unavailable control.

## Ten-key Home

**Tools → Reduced Home** keeps Waiting, Claude, Codex, Macros and weekly usage across the top. The bottom row is AWS, Slack, Browsers, Camera and Mic. Tap anywhere on the middle panorama to restore Full Home, including Docker and Fun. Entering a page and returning preserves the chosen layout. Both preferences use the same local memory as chat positions, saved every minute and on a normal shutdown. A separate preview has its own temporary selection.

During a detected call, the middle key of the panorama opens Meeting. The other four pieces still restore Full Home. Camera and Mic stay in their usual positions. The continuous panorama returns when the call ends.

In **Fun**, pick a scene from the bottom row. Auto follows the work state. Moon is idle, Neon means working, Dawn means waiting, and Beacon means a local issue. A pinned scene is decorative. The live counts and controls still update. The selected scene carries a cyan line. The panorama on Fun opens the full city. Tap the full city to go back.

The smaller, static scenic fragments on short lists have no action. The list ends with its own results. A directory with ten tiles can put its controls around a full middle panorama. Multi-step instructions, pagers, fixed controls, and custom grids retain their positions.

## Easel

Open **Tools → Easel** for drawings from connected local clients such as Claude Code and Codex. Auto takes over Full or Reduced Home when a drawing with a purpose arrives. A gesture completes first. The newest waiting drawing can open when you return from a menu within two minutes. Manual puts drawings in the library. Off pauses incoming drawings. Tap a node to see the next layer. Pin keeps the current drawing open through the two-minute idle timeout. A tap on Back returns one level. Hold Back for Home. Refresh now lives in **Tools → Feeds**.

**Meetings take priority.** If a call starts on any Easel screen, including a pinned board, the deck opens Meeting. Back returns to your chosen Home. Incoming drawings and revisions stay in the library. Tools shows the saved count and **After call**. Once the call ends, open **Tools → Easel** to see them. Ending a call alone never triggers a drawing.

See [Easel setup, data handling and testing](easel.md) for the local prompt hooks, client settings, drawing schema, updates and CloudWatch options.

## Macros

Open **Macros** with key 4 in either Home layout. Numbering starts at the upper left and runs across each row.

| Key | Action | What happens |
|---|---|---|
| 3 | Fix CI | Pick a failing PR. Copy a diagnostic prompt and open its checks. |
| 4 | Review | Pick a direct review request. Copy a review checklist and open Files changed. |
| 5 | Resume | Pick an observed PR tab. Copy a short brief and focus the matching tab. |
| 6–10 | Copy CI, Copy queue, Copy tabs, Standup, Port map | Each tap replaces the clipboard with the indicated list or brief. No foreground app change. |
| 11 | Debug | Pick a container. Copy a logs command and open Docker Desktop. The command stays on the clipboard. |
| 12 | Call prep | Hold for Calendar and Granola, or Apple Notes if Granola is unavailable. No capture or transcription starts. |
| 13 | Focus PR | Pick an authored PR. Copy a work prompt, open the PR, then start a local countdown. |
| 14 | Set timer | Tap to cycle through 25, 45, 60 and 15 minutes. During a block, hold to stop it. The countdown ends on plugin restart. macOS Focus stays unchanged. |
| 15 | Last run | Shows the last multi-step result, including a partial copy or failed launch. |

On picker pages, the first row explains the steps. Tap a target for a hint. Once the two hold bars appear, hold the target for one second to run. A newly displayed target has a 1.5-second guard against accidental execution. The target is validated again before use. A lock means the required data is unavailable or there are no eligible results. Prompts are copied for you to paste. These recipes never post a review, run a shell command, merge a PR or submit a prompt.

## Reading subpages

The PR reference and check result flank the subject. The repository can be shortened to preserve the full number. Browser tiles show a tab count and cards retain the specific tab target. Slack uses the Mac badge, not a per-conversation unread API. Recent or linked items are labeled separately from verified unread evidence. Usage pairs a percentage with its next reset. A missing five-hour reading stays unknown. The core feed report in Tools covers the listed local sources. The separate inbox, Docker and usage observations retain their own freshness checks.

## One meeting page

![A sample Meet call with the Mac input on and the call muted](media/console-call.png)

Meet and Teams in supported browsers and Zoom on macOS use the same positions. The primary change for identical call data is the logo on Return. Each adapter supplies only the controls it can identify.

| Back | Return or rescan | Mac mic in a call, Calendar otherwise | Audio | Setup |
|---|---|---|---|---|
| Granola | Transcribe | Decision | Action | Copy recap |
| Leave | Raise hand | Share | Camera | Mic |

During a call, tap **Meeting → Mac muted** (top center) to unmute the Mac input. This key controls the default microphone for every app using it. The bottom-right **Call muted** key controls only the meeting. If both are muted, each needs a separate tap. Neither key navigates on hold.

The top-center Mac control works even when the browser needs reloading or several calls are open. Under those conditions the app disables unverified meeting actions. A Mac mute warning on Home opens Meeting. Calendar remains available under Setup. Audio shows input gain, speaker volume and speaker mute separately. Outside a call the bottom-right key controls the Mac input.

Hold Transcribe for one second to request a new Granola note with audio. Input active confirms Core Audio activity only. Granola handles stopping. The deck does not access note contents. Decision and Action create elapsed-time markers in memory. After a marked call, Review replaces Rescan, or the unused Leave position if the top slot is needed. The review expires after an hour, on replacement by a new session or on plugin restart. Claude and Codex copy prompt text for manual use. Neither sends it.

## Maintenance

- Keep action and data selection in `internal/layout`. Put presentation-only changes in `internal/render`. Short Home labels must preserve the full action target.
- Match browser worker, page script and bridge protocol changes. Preserve exact session, tab and expected-state checks before dispatching a press.
- Run `go test ./...`, `go vet ./...`, and `node --test integrations/browser-extension/test/*.test.mjs`. To export sample grids, set `DECKD_REVIEW_DIR` to an existing private folder and run `go test ./internal/layout -run 'TestConsole(DeviceTypography|ReviewFrames|ProviderComparison)$' -count=1`.
- Confirm `deckd doctor` identifies the active binary and fifteen device keys. Check the live editor and plugin log. Preview, test fixtures and the image mirror cannot establish physical display contrast or hardware input latency.
