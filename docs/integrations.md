# Integrations

Claude Code, Claude usage and GitHub are always on. Atlantis, AWS, browsers, Slack, docs and sites are tools you turn
on in the [settings](settings.md). Zoom, Meet and Teams show only while you are in a call, and the calendar only once its
feed is in the Keychain.

| Integration | What it reads | How |
| --- | --- | --- |
| Claude Code | sessions, turns, questions, permission prompts | its session list and transcripts under `~/.claude` |
| Claude usage | how much of the five-hour and weekly limits you have used | Claude Code's status line command, `deckd statusline` (below) |
| GitHub | your pull requests, checks, reviews | the `gh` CLI |
| Atlantis | plans and applies on pull requests | Atlantis's statuses, and comments only by Atlantis itself: a GitHub App named like Atlantis, or the login in `atlantisUser` when it runs with a user token |
| AWS | sign-in expiry, which roles answer now | the SSO cache's expiry time and `aws sts get-caller-identity` per role |
| Browsers | open tabs; a link opens in the tab that already shows it | AppleScript (Dia, Chrome, Brave, Edge, Vivaldi, Chromium, Safari) |
| Slack | unread badge | `lsappinfo` |
| Zoom | mic, camera, hand, leave, sharing the screen | the Meeting menu, through System Events |
| Google Meet, Microsoft Teams (web) | mic, camera, hand, leave | the deckd calls browser extension, over a WebSocket on 127.0.0.1 |
| Google Meet, Microsoft Teams in Safari | mic, camera, hand, leave, while the call's tab is on show in its window | the page's own buttons, through Accessibility; Safari named in `browser` or `browsers` |
| Calendar | the next day's meetings and their Meet, Zoom or Teams links | the calendar's iCalendar feed, its address kept in the Keychain |

## Claude usage

The CLAUDE USED key shows how much of Claude's five-hour and weekly limits you have used, and when each resets.
Claude Code gives those figures only to its status line command, so the deck reads them by being that command. In
`~/.claude/settings.json`, with the path to your deckd binary:

```json
"statusLine": { "type": "command", "command": "/path/to/deckd statusline" }
```

`deckd statusline` keeps the two percentages and their reset times in `~/.deckd/statusline.json` and prints nothing,
so the status line itself stays empty. Claude Code has one status line, so this replaces any you already have.

## Calls

Home has MIC and CAMERA. In a call the deck can read, they are the call's own mute and camera, so the call app shows
the change too. Outside a call, MIC is the Mac's microphone (MAC MIC ON, MAC MIC MUTED), which mutes you in any app,
including calls the deck cannot read, such as a Slack huddle; CAMERA says NO CALL and does nothing. If the Mac's
microphone is muted while the call's mic is on, the call hears nothing, so MIC says MAC MIC MUTED and a tap unmutes the
Mac.

A Meet or Teams call in Safari needs no extension, only Safari named in `browser` or `browsers`, since the deck
finds the call's tab among the tabs it reads. Safari runs extensions only from an app built with Xcode, so the
deck reads the call's own buttons (Turn off microphone, Leave call) through Accessibility, the permission the Stream
Deck app has for Zoom, and presses them the same way. Safari shows Accessibility only the tab on show in each window,
so the call's keys come while its tab is the one showing; behind another tab, the deck shows GO TO MEET. Meet's mic,
camera and leave buttons have been read this way; Teams's buttons and Meet's hand have not been seen in Safari yet.
When Meet asks whether to leave or end the call for everyone, answer in Meet.

Accessibility shows the labels of every button on the page, and a meeting's organizer and its participants have
buttons that begin with the same words as yours (Mute all, Mute and a person's name, Lower all hands). The deck never
reads or presses a button whose label names everyone or all of the call. On Teams, whose labels have not been seen in
Safari, it takes only a whole label it knows (Mute, Unmute, Turn camera off, Raise hand, Leave and the like, with at
most a shortcut in brackets after it), and presses nothing when two different labels name the same control.

In a call, one key of the call row (the bottom row, unless `callRow` names another) names the call and how long it
has run (ZOOM CALL, IN CALL 12M) and opens its page: the mic, the camera, SHARE SCREEN, the hand, LEAVE CALL (a hold)
and GO TO ZOOM, with MORE in its usual corner. The call takes the row's last blank key, or else its last key other
than MORE, MIC and CAMERA: in the default grid, BROWSER's, beside MIC and CAMERA. MORE stays, since it is the way to
every page not on home, and what the call covers is first on MORE until the call ends. In Zoom, SHARE SCREEN opens
Zoom's own picker of what to show, and while you share, the same key stops sharing. The deck cannot share in Meet or
Teams, so their page has no SHARE SCREEN key; GO TO MEET brings the call forward to share there. A `grid` without
`mic` gives a call the call row's other keys instead: mic, camera, hand, leave and the call (with MORE in the row:
mic, camera, leave, and the call's page, which has the hand).

## Calendar

The deck reads your meetings from your calendar's private iCalendar address, so the calendar does not have to be in
the Mac's Calendar app. In Google Calendar, open Settings, pick your calendar, and copy "Secret address in iCal
format" (in Outlook: Settings, Calendar, Shared calendars, Publish a calendar, the ICS link). Then, in Terminal:

```sh
security add-generic-password -U -s "deckd calendar" -a ics -w
```

and paste the address when it asks. Set `calendarEmail` to your own address so meetings you declined stay off the
deck. `bin/deckd doctor` reads the feed once and says how many meetings it found. MORE then has a MEETINGS key, and
from five minutes before a meeting with a video link until ten minutes after it starts, the key a call takes on the
home page says JOIN; once you are in the call, the same key opens the call's page.
