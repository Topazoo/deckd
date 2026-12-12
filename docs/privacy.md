# Privacy: the deckd calls browser extension

deckd calls is the browser extension that lets deckd, a program on your Mac, show and press the buttons of your
Google Meet and Microsoft Teams calls. This page says what it reads, where that goes, and what is kept.

## What it reads

On `meet.google.com`, `teams.cloud.microsoft`, `teams.microsoft.com` and `teams.live.com` pages only:

- whether the call's microphone and camera are on, whether your hand is raised, and whether the page offers to leave;
- which of those sites the call is on, whether you have joined, and the call page's address.

When you pair a browser with deckd, the extension also tells deckd the browser's name (such as Google Chrome), so
`deckd doctor` can list the paired browsers.

It reads nothing on any other site, and nothing else on these: not who is in the call, the chat, the sound or the
picture.

## Where it goes

Only to deckd on the same Mac, over a connection to 127.0.0.1, which is the Mac itself: it never leaves the machine.
The extension sends nothing to any server, its developers' included, and has no analytics, advertising or tracking.
deckd uses what it hears to draw the deck's call keys. It also gives the call's state and address to the deckd
extensions you install that ask for calls: programs on your Mac that you chose to run, which may do with it what
their own code does. deckd itself sends none of it off your Mac.

## What is kept

- In the browser, in the extension's own storage, which web pages cannot read: this browser's pairing id and the key
  from pairing. Removing the extension deletes both.
- On your Mac, in deckd's folder `~/.deckd`, readable only by you: each paired browser's name, the date it was paired
  and its key, in `pairings.json`, until `deckd unpair` forgets it; a line in deckd's log when a browser connects,
  disconnects or pairs; and, for each press on a call key, a receipt of which control it pressed (the mic, say).

deckd keeps no record of a call's address or of anything said or shown in it.

## Permissions

- **storage**, to keep the key from pairing.
- **Access to the four call sites above**, to read the call's buttons and press them when you press a deck key.

It asks for nothing else: not your tabs, your history, or any other site.

## Changes and questions

This policy changes only in this file, so the repository's history shows every change. For questions, open an issue
at https://github.com/Topazoo/deckd/issues.
