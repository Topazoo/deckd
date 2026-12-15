# Settings

The plugin reads `~/.config/deckd/config.json`. Every field is optional. The CLI can also use
`DECKD_CONFIG` to test a separate file. Keep the file and parent folder owned by you and protected
from other users' writes. After an edit, deckd keeps the last working settings if it cannot read the
new file. A valid change triggers a restart. Run `deckd doctor` to diagnose errors.

For the layout in the demo, follow the [Console setup](console.md#existing-settings). The example
below shows optional integrations for classic Home. Merge just the fields you need. Leave out
`gates` unless you want to enable the corresponding actions.

```json
{
  "browser": "Dia",
  "browsers": ["Dia", "Google Chrome"],
  "ssoSession": "work",
  "awsPortal": "https://example.awsapps.com/start",
  "aws": {
    "roles": ["dev-admin", "prod-read"],
    "accounts": { "111111111111": "Dev", "222222222222": "Prod" },
    "links": [{ "name": "PROD ACCESS REQUEST", "url": "https://forms.example.com/prod-access" }]
  },
  "slack": {
    "team": "T0ABC1234",
    "channels": [{ "name": "team-core", "id": "C0ABC1234" }]
  },
  "calendarEmail": "you@example.com",
  "tools": ["atlantis"],
  "gates": ["merge", "apply", "run", "deploy"]
}
```

`deckd doctor` reports any setting it could not use and why.

`browser` is the app links open in. `browsers` lists the browsers whose tabs the deck shows. With two or more, the
home key is BROWSERS, and its page has a key for each one that is open, in the order `browsers` names them; that key
opens the browser's own tabs, the one you were on last first. A tap brings the tab forward in its own browser. Without
`browsers`, the deck shows the tabs of `browser`. Name a browser as its app does (`Google Chrome`) or in a word
(`Chrome`, `Edge`, `Brave`).

On classic Home the following tools stay off until configured: Atlantis, AWS, Slack, a browser's
tabs, and docs and team-site links. A tool is on when `tools` names it (`"tools": ["atlantis", "aws"]`) or when its
own settings are there (`atlantisUser` for Atlantis; `ssoSession`, `aws` or `awsPortal` for AWS; `slack`; `browser` or
`browsers`; `docs`; `sites`). A tool that is off has no keys of its own, on home or on MORE, and the deck does not check AWS,
Slack or the browser for it; where your own `grid` places its key anyway, that key says AWS IS OFF (or SLACK, BROWSER)
and TURN ON IN SETTINGS, and a tap opens this file. Atlantis's statuses on a pull request are still read, so the deck still refuses to merge
one whose plan was not applied. With none on, home shows your chats, COMMANDS TO RUN, PRS TO MERGE, CLAUDE USED, MIC,
CAMERA and MORE. Docs and team-site links, when on, are on the BROWSERS page and on MORE. An `atlantis apply` a chat
leaves runs from the deck only with `atlantis` in `tools` and `apply` in `gates`; otherwise COMMANDS TO RUN lists it to
copy. `deckd doctor` lists which tools are on.

`gates` turns on the holds that change something: `merge` and `apply` for pull requests and plans, `run` for commands
a chat leaves you, and `deploy` for approving a deployment a chat links to ([commands.md](commands.md#a-deployment-waiting-for-your-approval)). Without them, those keys show
status and copy commands, and run nothing.

## Every setting

Console includes Easel. To keep your current layout and
accept drawings, set `"easel": true` and optionally put `easel` in one cell. The [first-run preset](../app/console.json)
uses an explicit grid. A custom `layouts.home` wins over `grid`. Neither is replaced when you upgrade.


| Setting | What it does | When empty |
| --- | --- | --- |
| `console` | Enable Console services, meeting priority and Easel. For the 15-key dashboard also set the [Console grid](console.md#existing-settings). | off |
| `easel` | Accept [drawings](easel.md) without requiring Console. Use the on-device Off mode to pause drawings while keeping Console. | off unless Console is enabled |
| `consoleStill` | Suppress decorative Console motion including the GitHub orbit and browser stack. Readings continue to update. | off |
| `consoleTimer` | Put a registered extension tile such as `timer:open` in Tools. Define its program in `extensions`. | no extra timer tile |
| `codexRecent` | Set to `false` to disable local Codex recent thread discovery. Recent threads do not count towards Waiting. | on in Console |
| `codexUsage` | Set to `false` to disable reading local Codex usage observations. | on in Console |
| `grid` | Home as rows of tile names (`deckd doctor` lists the tiles; `link:<name>`, `script:<name>`, `app:<name>`, `page:<name>` and an extension's `<name>:<tile>` add your own). MORE's own keys may stand on home too (`awake`, `gallery`, `meetings`, `autoapprove`, `log`, `settings`); MORE then leaves them out | the default grid |
| `layouts` | Screens laid out as rows of names, by screen: `"home"` as `grid` does (give one of the two), an extension's page as `"<extension>:<page>"`, and one of your `pages` as `"page:<name>"`, whose names are `back`, `title`, the page's own keys by name, `blank` for a key left empty, and `""` for a spot its other keys fill in reading order. A layout here wins over one in the extension's code; `deckd doctor` says where each comes from | the extension's own layout, else BACK, the title and the keys in reading order |
| `place` | One key in the spot of one of deckd's, with no grid of your own: `{"hello:hello": "plans"}` puts your extension's key where PLANS is on the home deckd lays out (every spot of it, so `"chats"` takes all three), and `"blank"` the first empty spot; a key whose spot is not on home (its tool is off) takes the first empty one. With a `grid` of your own, write the name in the grid instead | none |
| `tools` | Turns on the keys of tools not every developer uses: `atlantis`, `aws`, `slack`, `browser`, `docs`, `sites` | each is on only when its own settings are there |
| `gates` | Turns on the holds that change something: `merge`, `apply`, `run`, `deploy` | holds show status and copy commands |
| `githubLogin` | Whose pull requests the deck may merge | read from `gh api user` at start |
| `trustedAuthors` | Other authors whose pull requests the deck may merge, such as bots you merge for | none |
| `reviewBot` | A bot whose verdict since the last push must be "approved" before a merge | none |
| `mergeMethod` | How a pull request page's hold merges when no chat offered its own merge line: `squash`, `merge` or `rebase` | `squash` |
| `atlantisUser` | The GitHub login Atlantis comments as when it runs with a user token; setting it turns `atlantis` on | only a GitHub App named like Atlantis counts |
| `browser` | The app web links open in, such as `"Safari"` | the system's default browser |
| `browsers` | The browsers whose tabs the deck lists, such as `["Safari", "Google Chrome"]` | the one `browser` names |
| `browserSkip` | Link patterns that open with the system default even when `browser` is set | none |
| `ssoSession` | The AWS SSO session `aws sso login --sso-session` starts | the only one in `~/.aws/config` |
| `awsPortal` | Your AWS access portal (`https://<yours>.awsapps.com/start`): the AWS key opens it while you are signed in, and each role's key on the AWS page opens the console through it | no role keys on the AWS page; the AWS key only signs in |
| `aws` | The AWS page: `roles` (profile names, most used first), `accounts` (names for account ids), `roleDrop` (words left out of role names) and `links` (pages before the roles) | every profile on the SSO session |
| `slack` | The SLACK page: `team` (the workspace id, `T...`) and `channels` (`name` and `id`, `C...`) | the page only opens Slack |
| `calendarEmail` | Your address in the calendar feed, so meetings you declined stay off the deck (the feed's address lives in the Keychain, never here) | declined meetings show |
| `callRow` | The classic Home row (1 to 3) that a call can occupy. Use `-1` to disable this. Console uses its own meeting page. | `0`: the bottom row |
| `docs` | Pages on the DOCS page, most used first, each a link as `links` takes (`name`, `url` or `path`, `icon` or `image`, `state`); in order, with NEXT when they do not fit | none |
| `sites` | Pages pinned on the SITES page, after the ones your chats published or opened lately, each a link as `links` takes | only those from your chats |
| `docsTitle`, `sitesTitle` | The words on the DOCS and SITES keys and atop their pages | DOCS and SITES |
| `links` | Named links a home key can open, `link:<name>` in the grid, as a map by name: `{"wiki": {"name": "WIKI", "url": "https://wiki.example.com", "icon": "book-open-text", "state": "TEAM"}}`. `path` (a full path or `~/`) in place of `url`: a document or picture (.md, .txt, .pdf, .png, .html) opens, code and data (.json, .py, .csv and the like) open as text, and a folder or any other file is shown in Finder. `image` (a full path, `~/` or an https address) shows a picture in place of `icon` | none |
| `pages` | Pages of keys you make here, each opened by a `page:<name>` key: `{"tools": {"title": "TOOLS", "icon": "folder-simple", "state": "MY KEYS", "keys": ["link:wiki", "script:deploy", "app:Spotify"]}}`. Its keys take the grid's names, at most 60; they show in order with NEXT, or as `layouts["page:<name>"]` places them. A page goes home a minute after the last press; `"stay": true` keeps it on show until a press leaves it | none |
| `scripts` | Keys made by your own programs: `script:<name>` in the grid ([EXTENDING.md](../EXTENDING.md#a-key-without-go-script-keys)). One with a `hold` and no `command` is a button whose hold runs your command, with its own `title` and `icon` | none |
| `extensions` | Programs in any language that add keys, pages and actions, by name: `command` (run without a shell; `~` is your home) and `settings` (a JSON object it gets as it starts). Its tiles are `<name>:<tile>` in the grid ([protocol.md](protocol.md)) | none |
| `folders` | Where NEW CHAT starts a chat (`name`, `dir`), most used first. `folder:<name>` puts one's key on home or a page | the folders your recent chats ran in |
| `launchers` | What a launcher's key on NEW CHAT can begin from a copied link: `name`, `match` (a pattern the whole link must match), `dir` and `prompt` (`{link}` becomes the link). A launcher with no `match` starts its chat on a tap, with its `prompt` as it is. `launcher:<name>` puts one's key on home or a page | none |
| `apps` | Apps a key may bring forward by name: each gets a key on MORE, and `app:<name>` puts one on home or a page (an app named that way is added). 1Password is always one, as a chat's key brings it forward while a commit waits to be signed. An app's key shows its Dock badge: `4 NEW` for a count, `NEW` for a dot | 1Password |
| `awakeHours` | How long KEEP AWAKE keeps the Mac awake, 1 to 24 | 8 |
| `frameRate` | Animation ceiling from 10 to 120 FPS. Gauge values can arrive less often. Static images send no extra frames. The renderer drops frames if the Stream Deck app falls behind. Some animations use a lower limit. | 60 FPS |
| `gallery` | A page of pictures to step through, each across a 3 x 3 square of keys, an animated GIF playing at its own speed, up to `frameRate`: `name` (the key on MORE and the title), `items` (each a `name` and an `image`: an https address, fetched once with `curl` and kept in `~/.deckd/gallery` while it is shown (a picture unused for 30 days is deleted as deckd starts), or a file) and `dir` (a folder's GIF, PNG and JPEG files too, in name order). The gallery stays on show until a press leaves it, where other pages go home a minute after the last press, except in a call, when home has the mute key | none |
| `frameTest` | Puts FRAME RATE on MORE: five keys turning at 10, 20, 30, 60 and 120 frames a second, to see on your own device which rate looks smooth | off |
| `usageUrl` | The page CLAUDE USED opens | Claude's usage settings |
| `jiraKeys` | Your ticket projects: `"ACME"` finds ACME-1234 in a chat, and names a chat that has no better name | tickets are not looked for |
| `labelDrop` | Words left out of the names the deck gives chats, such as your company's | none |
| `repoDrop`, `repoShort` | Words dropped from repository names on keys, and shorter forms for others | names as they are |
| `autoApprove` | Approves one colleague's pull requests that a review bot approved since their last commit, while a hold on the deck has it on, for `hours` (1 to 12, default 5): `name`, `author`, `owners`, `bot`, `marker` | off |

`deckd doctor` reports any setting it could not use, and why.
