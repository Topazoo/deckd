# Stream Deck easel

A local chat can turn a hard-to-follow explanation into a drawing on the connected 5 × 3 deck. The assistant chooses what merits a drawing. The plugin decides whether to show it now, collect it for later or refuse the update. The chat answer should always stand alone.

## Choose your host

Set `"easel": true` in the local settings to enable drawings independently of the dashboard.
You can place the `easel` tile anywhere on your grid to open the library. The optional Console
already includes this service and opens it through Tools. Both hosts use the same renderer.

![Relay with tappable stations](media/easel-relay.png)

The [relay drawing](../integrations/deck-easel/examples/orbit-transfer.json) uses an orbital path,
custom filled polygons and curves. A live `value` mark reads a node by ID. Patch that node to
change the reading without reconstructing the artwork. Select the satellite to open a child view.
The [drawing reference](../integrations/deck-easel/references/draw.md) defines the operations and limits.

### Script clients

Each [extension](../EXTENDING.md) gets its executable and name from the host. Script boards use a
separate namespace per extension. Standalone scripts use Local unless given a distinct
`DECKD_EXTENSION_NAME` matching an extension name. This prevents accidental ID collisions within
one account. It does not isolate processes with the same OS user.

For standalone Python, JavaScript, TypeScript or Go clients, run `export DECKD_BIN="$(command -v deckd)"`
in the shell that starts your script. Hosted extensions get `DECKD_BIN` automatically.

The SDKs use `deckd easel rpc` with one JSON request on stdin and one JSON response on stdout.
Supported requests are `{"op":"status"}`, `{"op":"draw","board":{...}}`, `{"op":"patch","id":"…","patch":{...}}`,
`{"op":"follow","id":"…","after":1,"seconds":8}` and `{"op":"clear","id":"…"}`. The command exits
nonzero with a structured error on rejection. Omit source. Use `deckd easel render` for an offline
PNG. Schedule updates at milestones outside draw callbacks.

A board response includes a `disposition`, alongside `visible`, `queued` and `revision`.

| Disposition | Meaning |
|---|---|
| visible | The drawing is on the active screen. |
| waiting_for_home | The latest eligible drawing can still open on a safe return to Home. |
| library_only | The drawing was saved. A call, Manual mode or a missing purpose can prevent automatic display. |
| dismissed | Back suppressed automatic reopening of the same subject. |
| unavailable | Check readiness. The device, profile or service may be unavailable. |

## What runs on each prompt

1. Claude Code or Codex invokes `deckd easel hint Claude` or `deckd easel hint ChatGPT` on `UserPromptSubmit`. The handler reads the event name and session ID from the host's JSON envelope. It ignores prompt text, paths and transcripts. It derives a short board ID from SHA-256 of the provider and session ID.
2. A status request checks for a compatible device with all 15 key contexts, profile visibility, service availability, lock and sleep state, and the Easel setting. If unavailable, the handler returns silently. It waits up to 300 ms for the plugin. A client timeout of two seconds bounds the external command.
3. If ready, the hook adds a short instruction, the ID, and when applicable the revision and a hint about an open branch. The current assistant judges whether a picture clarifies the answer. The hook does no model inference and asks for no additional cloud credentials.
4. The assistant can draw or revise via the local MCP server. For multi-step work the installed instructions call for an early plan with the current step highlighted and milestone updates. A prompt hook cannot guarantee a tool call. A chat host can still require permission to use its tools. Clients without a prompt hook can use the server instructions and check status explicitly.

## Local client configuration

Enable [Console](console.md) or set `"easel": true` in your existing settings. The installer leaves
your chat clients alone. If you used the [Mac installer](../README.md#mac-installer), add the bundled CLI to
your PATH first. Homebrew already puts it there. With Stream Deck running, use the printed path for MCP and hooks.

```sh
export DECKD_BIN="$(command -v deckd)"
echo "$DECKD_BIN"
"$DECKD_BIN" easel status
```

In the same terminal, run the line for each client you use. Skip any existing `deck_easel` registration.

```sh
codex mcp add deck_easel -- "$DECKD_BIN" easel mcp ChatGPT
claude mcp add --scope user --transport stdio deck_easel -- "$DECKD_BIN" easel mcp Claude
```

For automatic drawings, the [skill](../integrations/deck-easel/) and [rule](../integrations/deck-easel/rule.md)
ship in `$(brew --prefix topazoo/deckd/deckd)/share/deckd/integrations/deck-easel`. Copy the whole folder,
including its references, into each client's skills directory. For the Mac installer, get the same
folder from the [SDK archive](https://github.com/Topazoo/deckd/releases/download/v0.3.0/deckd-0.3.0-sdk.zip).
Add the rule once.

| Client | Skills directory | Rule | Prompt hook settings |
|---|---|---|---|
| Codex | `~/.codex/skills/` | Append to `~/.codex/AGENTS.md` | `~/.codex/hooks.json` |
| Claude Code | `~/.claude/skills/` | `~/.claude/rules/deck-easel.md` | `~/.claude/settings.json` |

Append this group to the `hooks.UserPromptSubmit` array in the matching file, preserving existing entries.
Replace `/opt/homebrew/bin/deckd` with the path printed above if yours differs. Use `Claude` in
place of `ChatGPT` for Claude Code. If the path contains spaces, quote it inside the command string.
For example, a Mac installer hook for Codex can use the following entry in the array. Use only one hook per client.

```json
{"hooks":[{"type":"command","command":"\"$HOME/Library/Application Support/com.elgato.StreamDeck/Plugins/com.topazoo.deckd.sdPlugin/bin/deckd\" easel hint ChatGPT","timeout":2}]}
```

For a typical Apple silicon Homebrew installation:

```json
{"hooks":[{"type":"command","command":"/opt/homebrew/bin/deckd easel hint ChatGPT","timeout":2}]}
```

- **Codex** requires review of the exact command in the CLI's [`/hooks` menu](https://developers.openai.com/codex/hooks/). A newly added command can be enabled and still be skipped until trusted. Open a fresh local session after registration. The [local MCP configuration](https://developers.openai.com/codex/mcp/) is shared on the same Codex host. The web client would need a separate remote connection.
- **Claude Code** loads the [prompt hook](https://code.claude.com/docs/en/hooks#userpromptsubmit) from user settings. Review [workspace trust](https://code.claude.com/docs/en/security) when starting an interactive session. Inspect `/mcp` and `/hooks` there.
- **Claude Desktop** uses the MCP server instructions. Add `deck_easel` to `mcpServers` in `~/Library/Application Support/Claude/claude_desktop_config.json`, with `command` set to the absolute executable path and `args` set to `["easel","mcp","Claude"]`. [Quit and reopen Claude Desktop](https://modelcontextprotocol.io/docs/develop/connect-local-servers) to load it. The Claude Code prompt hook is specific to Claude Code.

## Decide what belongs on the keys

| Conversation | Useful visual | Skip |
|---|---|---|
| A support case stalls after a retry | Trace the observed branch, show the delay and put the evidence behind the failed step. | A transcript, incident identifiers or unfiltered log lines |
| A change affects multiple services | Show the dependency that makes deployment order matter. Open the rollback condition on tap. | A decorative task checklist |
| A metric changes during a rollout | Show the measured shape, the comparison window and a marked turning point. | A made-up threshold or a single unexplained number |
| A PR needs attention | Show the dependency between a proposed fix and two other services if that is the actual question. | A duplicate of the existing GitHub checks view |

Use one stable ID per conversation, one question per drawing and stable node IDs. Redraw when the shape changes. Patch the same ID when evidence changes. Reuse the open branch when it still exists. Respect dismissal. Keep the complete answer in chat.

## Illustrated scenes

Start with the question, then choose the relationship. Send labeled facts through `deck_draw`. Each panel can choose its own kind. These scenes compose up to three diagram levels. A normal drawing takes one call when a current prompt hint has already confirmed readiness.

| Kind | Use | On the keys |
|---|---|---|
| metro | 2–5 ordered stops, up to two additional leaves, six nodes maximum | A railway map with interchanges, highlighted path, custom terminus colors and a city silhouette. Append the leaves after the main stops and include every link when branching. |
| orbit | Hub first, then 2–4 direct dependents | Orbit rings and separate satellite icons. Choose this only when all spokes connect directly to the hub. |
| spotlight | Subject first, then 1–2 supporting observations | A robot portrait changes expression with the subject state. Side keys use pictograms and short readings. |
| waterfall | 2–4 sequential stages | A proportional time axis, total and largest share. Never add overlapping spans. |
| compare | 2–4 independent values with a shared unit | Bars start at zero. The gap between two percentages is expressed in percentage points. |
| trend | One named timestamped sample of 3–30 points | A scaled history with a marked peak and a tappable latest point. Old samples remain visibly historical. |
| skyline | 2–3 destinations, each containing a child | A continuous illuminated city with one named entrance per perspective. |

Omitting kind chooses from supplied structure. Explicit links preserve the graph. Compatible lines and direct hubs receive metro or orbit art automatically. A complete set of child views can turn into a skyline. Comparable same-unit numbers can become a bar chart. Consecutive durations require explicit waterfall because summation depends on meaning. Complex graphs, labeled decisions and hand-positioned nodes retain their detailed layouts. Short labels work best. A label or readout too wide for a single illustrated key falls back to a wrapping layout with an explanation in `advice`.

The [scene recipes](../integrations/deck-easel/references/scenes.md) show the same syntax available to the assistants. Use one of 17 icons and the sketch marks `glyph`, `station` or `badge` to assemble custom shapes without drawing the component strokes. Use key centers for stamps. Individual arrows, paths, fills and text remain available.

### Inspect before showing

Set `preview` to true on `deck_draw` to get a 414 × 171 PNG of the two drawing rows at 72 pixels per key with 9-pixel gaps. Preview uses a new local board store, skips the hardware socket and makes no AWS query. The PNG is returned to the requesting chat. Omit private data even when previewing. For routine scenes skip preview and inspect the published `scene`, optional `advice` and visibility fields.

The same pipeline works offline in a terminal.

```sh
deckd easel example night | deckd easel render > night.png
```

The Night Shift example uses illustrative data. Find it in **Tools → Easel** or **Examples** when saved boards are present. It is built into the application and survives board expiry. Its input is editable with `deckd easel example night`.

### Keeping defaults consistent

The local [skill](../integrations/deck-easel/SKILL.md), [user rule](../integrations/deck-easel/rule.md), [prompt handler](../app/easel_hook.go) and [MCP descriptions](../internal/easel/mcp.go) teach the same scene vocabulary. Keep example JSON executable. The [recipe test](../app/easel_recipes_test.go) validates the example drawings against both local server identities. [Scene selection](../internal/easel/scenes.go) owns graph and numerical validity. [Layout](../internal/layout/easel_scenes.go) composes only the visible panel. [Shared shapes](../internal/layout/easel_art.go) supply icons, station colors and labels. Add tests for topology, key positions, readability, state changes and a full device-size render when extending the palette.

## MCP tools

| Tool | Contract |
|---|---|
| `deck_status` | Check connection, readiness and mode. Include an ID for revision, visibility, cursor and selected node path. No catalogue of other chats is exposed. |
| `deck_draw` | Create or replace one board. Inspect `scene`, `advice`, `visible`, `queued` and `reason`. An identical retry preserves the revision. |
| `deck_patch` | Pass the ID, current positive revision and a path of stable node IDs. Replace a measurement, state, detail or child. Change a route with a separate trace patch, using an empty path for the root. With a revision mismatch, read status and reconcile before retrying. |
| `deck_follow` | In a guided conversation, wait once for a navigation change using the last cursor as `after`. The default is eight seconds, bounded to 1–15. Taps do not launch another chat turn or authorize actions. |
| `deck_clear` | Remove one board in the provider's namespace when asked. The on-deck library also has a one-second Clear all hold. |

See the [worked JSON examples](../integrations/deck-easel/references/draw.md). For offline examples run `deckd easel example` to see IDs, then append an ID to print a drawing. CLI drawings use the Local namespace.

### Layout limits

- The first five keys show Back, the title and version, Context, Boards and Pin. The lower two rows hold the drawing. Use flow for forks, system for dependencies, plan for ordered stages, list for independent entries and sketch for spatial relationships. A node can open a child diagram, a chart or a short detail.
- Give the drawing a purpose for automatic display. Omit it for library-only use. Clarity advice is returned separately. Aim for 2–6 distinct subjects, at most two words and 18 characters per label, at most one active node and seven edges. A trend uses one timestamped sample instead. Sketches can omit nodes and should usually stay within 24 marks and four text labels. A valid denser drawing with a purpose still appears on Home.
- Each panel supports up to ten nodes and fourteen directed edges. A board allows three diagram levels and forty nodes total. The local message limit is 32 KiB. A sketch uses coordinates 0–99 × 0–39, up to 64 marks and 256 path vertices. A hotspot uses a key position 0–4 × 0–1. Reserve the visible peak or branch for the tap.
- Auto takes over Full or Reduced Home on the first accepted drawing with a purpose. There is no post-press cooldown. During a gesture or another view, only the most recent eligible drawing waits for Home, for up to two minutes from its latest material update. The first safe Home frame shows it. A call, lock, disconnect, explicit exit from a drawing, or switching out of Auto cancels pending display. Dismissed boards stay in the library. Manual collects boards. Off stops incoming draws and patches and ends local metric subscriptions. Six boards can be held in memory. The default idle return is two minutes. Pin suspends that return. All boards expire 30 minutes after the last material update, including pinned boards.

### Meetings

While a detected call owns the controls, a ready deck still accepts drawings and patches. Status reports `reason` as `meeting has priority`. An accepted drawing reports `visible=false` and `queued=true`. The assistant should keep answering in chat, revise the same board as needed and avoid retries to force display. A call can interrupt even a pinned board, a detail view, the library or an example. Held Easel gestures are canceled. The unified Meeting page takes over with Camera and Mic in their usual positions. A drawing received while on a call stays in **Tools → Easel** after hangup until it expires. Only a fresh change can request automatic display again.

This follows the console's call detection, including multiple simultaneous meetings. An ordinary Meet or Teams lobby alone allows drawings. Call detection depends on provider reports, such as the paired extension in a Chromium browser.

### Measured values

For a measurement already available to the assistant, send one short `value` or a timestamped `sample`. A sample carries 1–30 finite readings in chronological order, a UTC RFC 3339 `at` for the latest point, and optional `label` and `unit`. Send a new sample as the data changes. A sample older than 15 minutes is marked stale. A snapshot cannot refresh itself. Only send safe aggregates and use the real observation time.

For independent local refresh, a `metric` specifies an existing profile, region, namespace, metric name, statistic and optional dimensions. A tap opens the exact query for inspection. A separate one-second **Start read** hold enables that query for 15 minutes. The local AWS CLI runs GetMetricStatistics once a minute on a 20-minute window. Up to three subscriptions may run. The six-minute data freshness limit is separate from the subscription lifetime. Changes to the query require a fresh hold. Stop ends it early. The assistant cannot start a subscription through MCP or read its results back through these tools.

### Privacy and troubleshooting

The local MCP process uses standard input and output and a user-only Unix socket in the private deckd state directory. Provider names prevent ordinary cross-client collisions. Other programs running as the same macOS user are within the trust boundary. The plugin does not save board payloads in its persistent memory or normal screenshot mirror. The display, Elgato editor and any screen capture can show them. Chat clients may retain tool calls in their own history. Common credentials and URLs are filtered, but arbitrary private text cannot be detected reliably. Omit personal data, credentials, raw logs and sensitive resource names.

If nothing appears, check `deckd easel status`, then **Tools → Easel**. A queued board can be opened manually. Check hook trust, local server discovery and the selected profile separately. Preview has no hardware socket. To disable, select Off. For removal, remove only the deck_easel server entries, corresponding prompt hook groups, installed skill directories and easel guidance. Keep unrelated configuration intact.

## Source map

[Prompt handler](../app/easel_hook.go) · [Private transport](../app/easel.go) · [MCP tools](../internal/easel/mcp.go) · [Display rules](../internal/easel/clarity.go) · [Device state and navigation](../internal/device/easel.go) · [Rendering](../internal/layout/console_easel_draw.go) · [Measurements](../internal/easelmetrics/)
