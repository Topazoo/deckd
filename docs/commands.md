# Commands a chat leaves you

Open **Tools → Commands** on [Console](console.md) or **Commands to run** on classic Home.
deckd reads command offers from Claude Code replies. A line like `! git status` is one offer.
Recent Codex threads and [Easel drawings](easel.md) cannot submit commands.

Tap a command to copy it. If the chat has a Terminal tab, deckd includes the `! ` prefix and brings
the tab forward. Review the line before pasting it. Without a tab, the key copies the plain command.
A deployment key opens its GitHub run instead.

## Choose which holds can act

Holds that run commands are off by default. Add only the actions you want to `gates` in
[`~/.config/deckd/config.json`](settings.md). For example, `"gates": ["merge"]` allows a one-second
hold to merge an eligible PR. Check what is enabled with `deckd doctor`.

| Gate | What a completed hold can do |
| --- | --- |
| `merge` | Merge a PR after checking the commit, CI and review state. |
| `apply` | Apply an Atlantis plan. Also enable the `atlantis` tool. |
| `deploy` | Approve a [pending GitHub deployment](#a-deployment-waiting-for-your-approval) you can review. |
| `run` | Type a command into the originating Claude Code session. The shell runs it with your permissions. |

`run` allows ordinary shell commands, including commands that change files. Check the full line
in the chat before holding. A hold on a newly changed key is ignored for 1.5 seconds.
[Console macros](console.md#macros) have their own controls. For example, **Fix CI** opens checks
and copies a prompt for you to paste.

## Run in Claude Code

With `run` enabled, a hold can run the offered line in its original session so Claude sees the output.
This needs macOS Terminal and permission to automate it. Before typing, deckd rereads the chat
and checks all of the following.

- The reply still offers that exact command.
- Claude Code 2.1.333 or later is the foreground process in the session's Terminal tab.
- The prompt is idle or the turn ended with only background shell tasks running. A running
  `!` command and the five seconds after it finishes can delay a hold.
- The command fits on one line of at most 1,500 UTF-8 bytes without control characters.
- Claude Code uses its default keys. An existing `~/.claude/keybindings.json` disables typing.

deckd uses Claude Code's Ctrl+S to put a draft aside before sending the command. Claude Code
restores it after the command runs. A multiline offer such as a heredoc is available to copy only.

## Merge a PR or apply a plan

Check the title and repository before holding the action key. On a hold, deckd rereads the PR
with `gh` and compares its current commit with the one shown. A new push stops the action. It
also checks the applicable review, CI and Atlantis conditions. A blocked key tells you why.
A merge uses the verified commit with `--match-head-commit`. **Merged** appears after GitHub
confirms the result.

| Situation | Where an enabled action runs |
| --- | --- |
| `run` is on and the requesting chat can accept input | deckd sends the checked command to that chat. |
| `run` is on but the chat is busy, asking a question or running a command | The key explains why it cannot run. Wait, check again and hold when ready. |
| `run` is off, no chat requested this action, or there is no compatible Terminal session | deckd runs an eligible single action directly with `gh`. |

A chain of merges or applies needs `run` and the gate for each operation. The key names the PRs.
deckd checks every step before typing the chain into its chat. A failed check identifies the PR
and prevents the entire submission. Once submitted, the shell runs the commands in order with
`&&`. A failed later command does not undo an earlier one.

## A deployment waiting for your approval

When a Claude reply links to a GitHub Actions run, deckd checks its pending environments.
**Commands** shows an approval key when you can review an environment. Tap the key to open the
run on GitHub. An ordinary CI run with no pending approval takes no space on the deck.

With `deploy` enabled, hold for one second to approve the displayed environment. deckd refuses a
read older than three minutes. It checks the commit, pending state and your permission again before
submitting an approval. With `run` enabled, the same chat routing rules above apply. A chat waiting
only on this approval can also offer the hold on its own key.

- **Approved** means the run's review history confirmed your approval.
- **Not approved** means the environment stopped waiting for another reason, such as cancellation.
- **Approve on GitHub** opens the run for a manual decision. A hold cannot override GitHub's
  self-review or environment rules.

While the deck is visible, deckd checks runs waiting on you every 15 seconds and other linked
runs once a minute. It stops checking completed runs. Repository admin and environment permissions
are cached for up to 30 minutes. An offer expires when you next prompt the chat or after 24 hours.
