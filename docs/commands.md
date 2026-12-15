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

- the chat still asks for that exact command;
- the chat waits at its prompt, and runs Claude Code 2.1.333 or later. Claude Code says idle; or its turn has ended
  and only background tasks still run in its shell (Claude Code says shell then, for as long as they run), with no
  `!` command you or the deck typed still running and none that finished in the last 5 seconds;
- the command is one line of at most 1,500 UTF-8 bytes, with no control characters;
- Claude Code's own keys are in use (there is no `~/.claude/keybindings.json`);
- the chat's Claude Code is the program in front on its Terminal tab.

Anything you had typed at that chat's prompt is put aside first (Claude Code's ctrl+s) and comes back after the
command runs. A multiline command such as a heredoc is available to copy only.

## Merge a PR or apply a plan

A merge or an apply a chat asked for goes into that chat too, so the chat sees it done, but only after the deck's own
checks: the hold reads the PR again and checks it as the deck's own merge or apply would (CI, the review, the commit
you saw, Atlantis's plan), then types the command it checked, pinned to that commit
(`gh pr merge 11 --repo acme/widgets --squash --match-head-commit <sha>`), in place of the chat's own line. The key
says MERGED once GitHub does. This holds on COMMANDS and on the PR and plan pages, whose holds read TO MERGE IN CHAT
and TO APPLY IN CHAT. While the chat is working, asking you something or running a command typed into it, the key
says CHAT IS BUSY, CHAT IS ASKING or COMMAND RUNNING, and waits. A merge no chat asked for, and one
whose chat the deck cannot type into (no Terminal tab, an older Claude Code), is run by the deck itself, as it is with
`run` off.

A chain of them in one line (`gh pr merge 11 ... && gh pr merge 12 ...`) holds on COMMANDS the same way, on a key that
names every PR it merges (MERGE WIDGETS #11 AND #12): the deck checks every step, then types the steps it checked,
each pinned to its commit, joined with `&&`, and says MERGED once GitHub says each is. A step that cannot go names its
PR when you hold the key (CAN'T MERGE, #12 NEEDS A REVIEW), and nothing is typed. The deck does not run a chain
itself: with `run` off a hold copies it, as a tap does, and a chat it cannot type into says why (NO TAB, UPDATE
CLAUDE). A chat's key on the home screen opens that chat's commands for a chain, as it opens a PR's page for one
merge.

A key whose command cannot run or merge right now says why when you hold it, and does nothing else: CAN'T RUN, CHAT
IS BUSY (or CHAT IS ASKING, COMMAND RUNNING); CAN'T MERGE, NOT YOUR PR. A quick tap still copies it.

## A deployment waiting for your approval

A GitHub Actions run can stop and wait for someone to approve a deployment to an environment, such as `production`
with required reviewers. When a chat's reply links a run (`https://github.com/acme/widgets/actions/runs/123`), the
deck asks GitHub whether that run waits for you. Only an environment GitHub says you may approve gets a key, or one
you may start as an admin (below). Most runs a chat links to are CI runs that wait on nobody: those get no key and do
not light the chat.

The key is on COMMANDS and names the repository and the environment: APPROVE WIDGETS PRODUCTION. A tap opens the run
on GitHub, to see what it would deploy. With `deploy` in `gates`, a hold approves it. The hold reads the run again
first, and approves nothing unless the run is still at the commit the key showed, the environment still waits, and
GitHub still says you may approve it; otherwise the key says why (RUN CHANGED, NOT WAITING, NOT YOUR REVIEW). A key
drawn from a read of GitHub more than 3 minutes old does not approve (CAN'T APPROVE, GITHUB 4M OLD).

With `run` in `gates` too, the hold types the approval into the chat that linked the run, so the chat sees it done,
and while that chat is working, asking or running a command the key says why (CHAT IS BUSY, CHAT IS ASKING, COMMAND
RUNNING) and waits. Without `run`, or when the deck cannot type into the
chat (no Terminal tab, an older Claude Code), the deck approves it itself. Either way the approval is one call to
GitHub's API, with the environment's id from GitHub's answer:

```
gh api --method POST repos/acme/widgets/actions/runs/123/pending_deployments \
  -F 'environment_ids[]=456' -f 'state=approved' -f 'comment=Approved from the Stream Deck (deckd)'
```

The key says APPROVED once the run's review history shows your approval, and NOT APPROVED when the environment
stopped waiting for another reason (someone rejected the run, or it was cancelled). On home, a chat that waits only on
that approval reads APPROVE?, and with `deploy` on a hold of its key approves it the same way.

GitHub takes no approval from the person who started the run when the environment has "Prevent self-review" on, and
its API has no call for the way an admin goes past that rule: the "Start all waiting jobs" button on the run's page.
So when you started the run yourself, are an admin of the repository, and the environment lets admins past its rules
(GitHub's "Allow administrators to bypass configured protection rules", on unless turned off), the key still shows,
reading APPROVE ON GITHUB: a tap opens the run, where that button takes it, and a hold says ON GITHUB ONLY and
approves nothing. On home the chat's key reads APPROVE PYPI? as for any approval, and its hold says to open the run
from COMMANDS.

While a linked run waits for you, the deck reads it every 15 seconds when the deck is in view; other linked runs once
a minute; a finished run not again. Whether you are an admin of a repository, and whether an environment lets admins
past its rules, it reads at most every 30 minutes. A run leaves the deck when the chat no longer offers it: when you
next prompt that chat, or 24 hours after the reply.
