# deck-state for Claude Code

This optional plugin writes one JSON file per active Claude Code session for local programs
that need session events. Its own [version](.claude-plugin/plugin.json) is 0.1.0. You can
use deckd 0.3.0 with either layout without installing this plugin.

| What you want | Where to start |
| --- | --- |
| See which sessions need you | **Waiting** on [Console](../../docs/console.md#reading-the-deck) or the chat row on classic Home. deckd reads Claude Code's session list and transcripts. |
| Show usage and reset times | Set up [`deckd statusline`](../../docs/integrations.md#claude-usage). |
| Draw interactive diagrams from Claude Code | Register [Easel and its prompt hook](../../docs/easel.md#local-client-configuration). |
| Export session events to your own program | [Install deck-state](#install) from this folder. |

## Where it writes

One file per running session:

```
~/.deckd/live/<sessionId>.json
```

The [hook module](hooks/register.ts) writes its snapshots locally. The manifest allows no network hosts.
The file includes the working directory and any custom session name. Treat both as private.

## What the file holds

Every key is always present. A value is `null` until the plugin has heard it.
Times are ISO 8601 in UTC. An example, for a session waiting on a permission
prompt in its second turn:

```json
{
  "sessionId": "5b2c1f0e-7d1a-4c3e-9a55-2f0d8e6b1c47",
  "name": "deck work",
  "cwd": "/Users/you/repos/app",
  "pid": 48213,
  "state": {
    "status": "waiting",
    "waitingFor": "permission prompt",
    "since": "2026-12-08T04:39:55.417Z"
  },
  "turnStart": { "origin": "composer", "at": "2026-12-08T04:39:41.002Z" },
  "turnEnd": { "reason": "answer", "at": "2026-12-08T04:31:12.880Z" },
  "rateLimits": [
    { "kind": "five_hour", "percentUsed": 41, "resetsAt": "2026-12-08T07:00:00.000Z" },
    { "kind": "seven_day", "percentUsed": 29, "resetsAt": "2026-12-14T23:00:00.000Z" }
  ]
}
```

| Key | Meaning | Source in the plugin API |
| --- | --- | --- |
| `sessionId` | The session id, the same as the transcript's file name. | `$.session.id()` |
| `name` | The custom session name, set with `--name` or `/rename`. `null` when there is none. Titles Claude Code makes up by itself are not given to plugins. A `/rename` shows here at the next prompt. | `session_title` on `classic.SessionStart` and `classic.UserPromptSubmit` |
| `cwd` | The session's working folder. | `session.start`, `$.session.cwd()` |
| `pid` | The Claude Code process id, so a reader can tell whether the session still runs. `null` when it could not be read. | the parent of `/bin/sh -c 'echo $PPID'`, run once per load |
| `state.status` | `busy`, `waiting` or `idle`. | `session.state` (`SessionState`) |
| `state.waitingFor` | While waiting: `permission prompt`, `input needed`, `dialog open`, `goal proposal`, `sandbox request` or `worker request`. Otherwise `null`. | `session.state` |
| `state.since` | When this status began. A plugin reload keeps the time of a status the file already had. | when the event arrived |
| `turnStart.origin` | Where the prompt that started the last main turn came from: `composer` (typed), `sdk`, `task-notification`, `scheduled-trigger`, `peer`, `auto-continuation`, `plugin` or another `PromptOrigin` kind. `null` when the turn began without a prompt the plugin could match, such as a continuation. | `prompt.submit` (`PromptSubmitInput.origin.kind`), matched to `turn.start` |
| `turnStart.at` | When that turn started. | `turn.start` |
| `turnEnd.reason` | How the last main turn ended: `answer`, `aborted`, `refusal` or `error`. While a turn runs, this still describes the turn before it; compare the two times. | `turn.complete` (`TurnCompleteReason`) |
| `turnEnd.at` | When that turn ended. | `turn.complete` |
| `rateLimits` | Each limit's `kind`, `percentUsed` and `resetsAt` (`null` when not given). `null` while Claude Code reports none. | `session.measure` (`SessionRateLimit`) |

Only the main conversation counts. Subagent turns change nothing.

A message sent while a turn runs is either handed to that turn or starts a
later one, and Claude Code does not say which. The plugin keeps a fingerprint
of each such message (its length and a 32-bit hash, in memory only, never the
text) and gives a turn the origin of the queued message its text begins with.

## What it never writes

Prompt text, assistant answers, tool names, tool inputs and outputs, file
contents, attachments, added context, costs, token counts and anything else
from the conversation. The hooks that receive such text (`prompt.submit`,
`turn.complete`, `classic.UserPromptSubmit`) read only the fields in the table
above, and the file is built from a fixed list of keys.

## How it writes

- Each update goes to a new file in the same folder, `.<sessionId>.<random>.tmp`,
  which is then renamed over `<sessionId>.json`. A reader never sees half a
  file. Skip names that start with a dot.
- Because each update is a new file, watch the folder rather than the file.
- The file is rewritten only when something in it changed.
- Claude Code's file API creates new folders as `0700` and new files as
  `0600` (seen on Claude Code 2.1.339). A `~/.deckd` that already exists
  keeps its mode; `chmod 700 ~/.deckd` tightens it.

## When the file goes away

The plugin removes the file when the session ends (`session.end`): on `/exit`
or ctrl+c, at the end of a `claude -p` run, on SIGINT, SIGTERM or SIGHUP, on
logout, and when the plugin is turned off. After `/clear` or a resume, the old
file is removed and a new one is written under the new session id.

If Claude Code is killed with SIGKILL or crashes, no end event runs and the
file stays. Check `pid`: when no process with that id is running, or it is not
Claude Code, the file is stale and the reader may delete it.

`claude -p` runs and SDK sessions write a file too while they run. Their
`turnStart.origin` is `sdk`.

## Install

From the root of a deckd source checkout, point Claude Code at the local marketplace.
These commands use Claude Code 2.1.346. Use `claude --version` to check your CLI.

```sh
claude plugin install deck-state --marketplace "$PWD/integrations/claude-code"
```

This adds the [local marketplace](.claude-plugin/marketplace.json) named `deckd` and installs
the plugin for your user. Start a fresh Claude Code session and check `~/.deckd/live/` while it runs.
For a newer plugin version, update your source checkout, run `claude plugin update deck-state@deckd`
and restart Claude Code.

To try the source directly for one session, skip the install step and run this from the same root.

```sh
claude --plugin-dir "$PWD/integrations/claude-code"
```

## Tests

```sh
claude plugin test "$PWD/integrations/claude-code"
```

The tests in `tests/` drive the plugin's hooks with made-up sessions and check
the file after each step, including that prompt and answer text never reach it.

## Name

The plugin is called `deck-state` because Claude Code reserves plugin names
that start with `claude-`.
