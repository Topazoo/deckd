// Types for deckd.mjs: keys for deckd, the Stream Deck program, declared the way the deck shows them.

export declare const SDK_VERSION: "0.3.0";

/** A key's layout. */
export type Style = "button" | "number" | "note" | "picture" | "meter" | "dial" | "levels" | "logo";

/** A gauge's progress while it cannot tell how far along it is: a stretch slides along the bar or arc, or travels
 * round a button's edge. */
export declare const LOADING: "loading";

/** An equalizer's colours from the bottom up, green to red, for a gauge's colors. */
export declare const SPECTRUM: string[];
/** The styles a key takes, each with the kind of face deckd draws for it. */
export declare const STYLES: Readonly<Record<Style, string>>;
/** The statuses a key takes, each with the protocol's lane for it. */
export declare const STATUSES: Readonly<Record<Status, string>>;

/** One of deckd's own icons; any other string is one of yours, in ~/.config/deckd/icons. */
export type Icon =
  | "app-window" | "arrow-left" | "arrow-square-out" | "arrow-up-right" | "book-open-text" | "browsers" |
  "caret-double-left" | "caret-double-right" | "caret-right" | "chat-circle" | "chat-circle-dots" | "chat-circle-text"
  | "chats-circle" | "check-circle" | "circle-notch" | "clock-counter-clockwise" | "cloud" | "coffee" | "copy" |
  "dots-three-outline" | "file-text" | "folder-simple" | "gear" | "git-branch" | "git-merge" | "git-pull-request" |
  "github-logo" | "globe" | "hand-grabbing" | "hand-palm" | "hash" | "hourglass-medium" | "key" | "lifebuoy" | "link"
  | "list-checks" | "lock-key" | "microphone" | "microphone-slash" | "monitor-arrow-up" | "notebook" | "phone-x" |
  "plus-circle" | "question" | "receipt" | "robot" | "shield-check" | "slack-logo" | "sparkle" | "stack" | "terminal"
  | "terminal-window" | "ticket" | "users" | "video-camera" | "video-camera-slash" | "warning" | "x-circle"
  | (string & {});
/** deckd's own icons by name. */
export declare const ICONS: readonly string[];

/** Sizes to draw pictures at, in deckd's pixels: a key is KEY (144) square, and a Stream Deck MK.2 shows it at half
 * that; the picture place on a button is ICON (58), or ICON_WITH_LINE (46) with a bottom line; keys stand GAP (18)
 * apart. */
export declare const KEY: 144, ICON: 58, ICON_WITH_LINE: 46, GAP: 18;
/** The size of a picture across wide x tall keys and the gaps between them, in pixels. */
export declare function block(wide: number, tall: number): { width: number; height: number };

/** One row of a meter: what it measures, how full it is from 0 to 1, the words in place of its percent, and its own
 * status, which colours it ("done" green, "warning" amber, "alert" red; else the key's colour). */
export interface Bar {
  label: string;
  progress: number;
  reading?: string;
  status?: Status;
}

/** A key's colour, which always means a state. */
export type Status = "idle" | "your-turn" | "decide" | "busy" | "stuck" | "done" | "alert" | "warning";

/** A picture: a file path (~/ is your home; any other relative path is next to your script), a file: URL, an https
 * address, a data: address, SVG markup (a string starting with <svg), or PNG, JPEG, GIF or SVG bytes. */
export type Picture = string | URL | Uint8Array;

/** What a press runs: it may return a word the key shows for a moment, such as "ADDED". */
export type Handler = () => string | void | Promise<string | void>;

/** One key: what it shows, and what a press does. */
export interface Key {
  /** Its words: two lines at most; deckd picks the size and never cuts a word. */
  title?: string;
  /** The bottom line. */
  subtitle?: string;
  /** One of deckd's icons by name, such as "plus-circle" (the files in deckd's internal/render/icons). */
  icon?: Icon;
  /** A picture where the icon would go (across the key for style "picture"). An animated GIF plays at its own speed. */
  image?: Picture;
  /** Pictures shown in turn, fps a second (1 to 120; 10 when not given), looping: deckd plays them. */
  animation?: { frames: Picture[]; fps?: number };
  /** What a press that worked shows where the icon was, in place of deckd's check, with onPress's word under it:
   * a picture, or an animation deckd plays from its first frame. */
  answer?: Picture | { frames: Picture[]; fps?: number };
  /** "button" (the default), "number" (the title set large), "note" (no box), "picture" (across the whole key),
   * "meter" (a gauge: the title, the reading set large, a bar), "dial" (a gauge on an arc) or "levels" (vertical bars). */
  style?: Style;
  /** A gauge, from 0 to 1, or LOADING: a meter or dial fills to it, a button draws it round its edge. deckd eases it
   * from one value to the next. */
  progress?: number | typeof LOADING;
  /** A meter's or dial's words set large in place of the percent, such as "1.2 GB". */
  reading?: string;
  /** A meter's rows, in place of its reading and bar: two at most. */
  bars?: Bar[];
  /** The gauge turns amber at or above this, from 0 to 1. */
  warnAt?: number;
  /** The gauge turns red at or above this, from 0 to 1. */
  alertAt?: number;
  /** The gauge's own colours, "#rrggbb", empty to full (bottom to top on levels), blended: one is its colour; SPECTRUM
   * runs green to red, as an equalizer's. warnAt and alertAt win over them. Eight at most. */
  colors?: string | string[];
  /** A levels key's bars, each from 0 to 1, left to right; put the key over a rectangle of a layout to stretch them
   * across those keys. 64 at most. */
  levels?: number[];
  /** Levels: each bar stacked of blocks, lit to its height, as an LED meter's. */
  segments?: boolean;
  /** Levels: a cap at each bar's recent highest, which deckd holds and lets fall. */
  peaks?: boolean;
  /** The key's colour: "idle" (the default), "your-turn", "decide", "busy", "stuck", "done", "alert" or "warning". */
  status?: Status;
  /** Drawn at about half brightness: seen, or not for now. */
  dim?: boolean;
  /** Its icon turns: something is running. */
  spin?: boolean;
  /** A tap opens one of your pages, with a chevron in the corner. */
  opens?: Opening<any>;
  /** A tap opens an https address, with an arrow in the corner. */
  link?: string;
  /** A tap puts this text on the clipboard. */
  copy?: string;
  /** A tap brings this chat's tab forward: a chat from deck.chats, or its id. */
  chat?: Chat | string;
  /** A tap runs this. */
  onPress?: Handler;
  /** A completed hold runs this: for anything that changes something. The key says HOLD 1 SECOND when it has no subtitle. */
  onHold?: Handler;
  /** Two taps in a row run this, in place of onPress twice; it may return a word. A key with one waits a moment after
   * a tap to see whether a second comes, so its onPress runs that much later. */
  onDoubleTap?: Handler;
  /** How long the hold takes, in seconds: one when not given, five at most. */
  holdFor?: number;
  /** Draw the key again every so many seconds, for a key that shows time passing. */
  refresh?: number;
  /** What the key is about, unique on its page; deckd makes one from the title when not given. */
  id?: string;
}

/** What a page shows: its title (on the key after BACK), the line under it, and its keys after those two. */
export interface Page {
  title?: string;
  subtitle?: string;
  keys?: Key[];
  /** Keeps the page on show until a press leaves it (a dashboard, a timer), where a page goes home a minute after the
   * last press. */
  stay?: boolean;
}

/** A page's arguments: words, numbers and yes or no, by name. */
export type PageArgs = Record<string, string | number | boolean>;

/** A page a key opens: what page(...) returns, or that .with({...}) for one of many things. A = the arguments the
 * page takes, so .with checks them and the page's function reads them typed: page<{ city: string }>(...). */
export declare class Opening<A extends PageArgs = PageArgs> {
  readonly name: string;
  readonly args: Partial<A>;
  with(args: A): Opening<A>;
}

/** A Claude Code chat deckd sees. */
export interface Chat {
  /** The chat's own id, which stays as long as the chat. */
  id: string;
  name: string;
  /** What it waits for or does: ANSWER?, YOUR TURN, WORKING... */
  state: string;
  status: Status;
  /** It waits on you. */
  waiting: boolean;
  since: Date | null;
  folder: string;
  repo: string;
}

/** One of the pull requests deckd reads. */
export interface PullRequest {
  repo: string;
  number: number;
  title: string;
  link: string;
  open: boolean;
  /** pass, fail, pending or none */
  checks: string;
  review: string;
  ready: boolean;
}

/** A command a chat offered you (a line of its reply starting with "! "), as COMMANDS lists it. */
export interface Command {
  /** The same while the chat offers it. */
  id: string;
  /** The chat's id. */
  chat: string;
  /** merge, apply, approve, deploy, release, sso, script, command, deployment or batch (docs/protocol.md) */
  kind: string;
  /** What deckd's key says it does: MERGE, APPLY, RUN... */
  verb: string;
  /** The command, without the "! ". */
  text: string;
  /** deckd's checks pass: a hold on its key would run it now. */
  ready: boolean;
  /** When not ready, what stops it: NEEDS A REVIEW... */
  why: string;
}

/** How much of Claude's limits is used, in percent; null for a limit not read yet, or whose reset time has passed. */
export interface Limits {
  fiveHour: number | null;
  fiveHourResets: Date | null;
  week: number | null;
  weekResets: Date | null;
}

/** The AWS sign-in. */
export interface AWSSignIn {
  signedIn: boolean;
  /** When the sign-in ends. */
  until: Date | null;
  /** It ended, and AWS could not be asked whether it still works (offline, say). */
  unsure: boolean;
}

/** The Zoom, Meet or Teams call you are in, as deckd reads it. */
export interface Call {
  /** zoom, meet or teams; "" when there is no call */
  app: string;
  /** In the call itself, not a waiting room: deckd shows its keys. */
  inCall: boolean;
  /** meet and teams: the call page's address */
  link: string;
  /** on or off; "" when deckd cannot tell */
  mic: string;
  camera: string;
  /** up or down; "" when the call shows no hand */
  hand: string;
  /** zoom: on or off; "" when deckd cannot tell */
  sharing: string;
  canLeave: boolean;
  since: Date | null;
  /** What keeps deckd from reading it: ASKING, ACCESSIBILITY, ALLOW, NO MENU or FAILED. */
  problem: string;
}

/** The Granola meeting notes app. */
export interface GranolaApp {
  installed: boolean;
  /** This Mac can say whether it records (macOS 14.2 and later). */
  canTell: boolean;
  recording: boolean;
  since: Date | null;
}

/** The Slack app. */
export interface SlackApp {
  running: boolean;
  /** Its Dock badge: a count, "•", or "" for none. */
  badge: string;
}

/** What an app shows on its Dock icon. deckd reads it for the apps it has keys for: the settings' apps and
 * app:<name> keys. */
export interface DockBadge {
  running: boolean;
  /** A count, "•", or "" for none. */
  label: string;
  /** The badge's number: 0 for none or a dot. */
  count: number;
}

/** A browser tab deckd sees. */
export interface Tab {
  /** As deckd's settings name it: Dia, Google Chrome... */
  browser: string;
  id: string;
  title: string;
  link: string;
  /** The tab you are looking at. */
  front: boolean;
  pinned: boolean;
}

/** One of the next day's meetings from deckd's calendar feed, declined ones left out. */
export interface Meeting {
  title: string;
  start: Date | null;
  end: Date | null;
  /** Its Meet, Zoom or Teams link. */
  link: string;
}

/** The Mac's own microphone and sleep. */
export interface Mac {
  /** The microphone's level has been read. */
  micKnown: boolean;
  /** Its level is zero: no app hears you. */
  micMuted: boolean;
  /** Kept awake (KEEP AWAKE) until then. */
  awakeUntil: Date | null;
}

/** What a key may read of what deckd sees: the same values deckd's own keys are drawn from. */
export interface Deck {
  page: string;
  chats: Chat[];
  waitingChats: Chat[];
  pullRequests: PullRequest[];
  /** The commands chats offered you, newest chat first. */
  commands: Command[];
  usage: Limits;
  aws: AWSSignIn;
  call: Call;
  granola: GranolaApp;
  slack: SlackApp;
  /** The Dock badges of the apps the deck has keys for, by the app's name. */
  badges: Record<string, DockBadge>;
  tabs: Tab[];
  meetings: Meeting[];
  mac: Mac;
}

/** One of deckd's own keys in a layout: Back and Title on a page, the home keys (Chats, Mic, More...) on home, Blank
 * on either; named("focus:timer") is any other home key, by the name deckd's settings grid gives it. */
export declare class Place {
  readonly name: string;
  readonly on: "page" | "home" | "both";
}
/** A tile of this extension, as tile(...) returns it, for home(...). */
export declare class Tile {
  readonly name: string;
}
export declare const Back: Place;
export declare const Title: Place;
/** A key left empty, on a page or on home. */
export declare const Blank: Place;
export declare const Chats: Place;
export declare const AllChats: Place;
export declare const NewChat: Place;
export declare const AWS: Place;
export declare const Commands: Place;
export declare const Plans: Place;
export declare const PRs: Place;
export declare const Usage: Place;
export declare const Slack: Place;
export declare const Browsers: Place;
export declare const Mic: Place;
export declare const Camera: Place;
export declare const More: Place;
export declare const Docs: Place;
export declare const Sites: Place;
export declare const Artifacts: Place;
export declare const Granola: Place;
/** A home key by the name deckd's settings grid gives it: another extension's tile ("focus:timer"), a link
 * ("link:docs") or a script ("script:deploy"). */
export declare function named(name: string): Place;
/** A page's layout: three rows of five, as the deck shows them, of the key objects the page draws, Back, Title,
 * Blank, and null for a spot its other keys fill in order. */
export type PageLayout = (Key | Place | null)[][];
/** A lifecycle notification for one exact opening. The host already owns the transition. */
export interface PageEvent<A extends PageArgs = PageArgs> {
  page: string;
  id: string;
  args: Partial<A>;
  reason: string;
  deck: Deck;
}
export type PageCallback<A extends PageArgs = PageArgs> = (event: PageEvent<A>) => void | Promise<void>;
export interface PageOptions<A extends PageArgs = PageArgs> {
  layout?: PageLayout;
  /** Give controls to Meeting immediately. Only the user can reopen this page after the call. */
  onCall?: "yield";
  onShow?: PageCallback<A>;
  onHide?: PageCallback<A>;
  onSuspend?: PageCallback<A>;
  onResume?: PageCallback<A>;
}
/** Home's layout: three rows of five of deckd's home keys, this extension's tiles, named(...), and null for a key
 * left empty. */
export type HomeLayout = (Place | Tile | null)[][];
/** Puts a key on home, where deckd's settings grid names it "<extension>:<name>"; draw works it out each time.
 * options.more lists the tile on MORE too, after MORE's own keys; options.replaces puts it in the spot of one of
 * deckd's home keys (Plans, or Blank for the first empty spot) on the home deckd lays out, when your settings lay
 * out none. */
export declare function tile(name: string, draw: (deck: Deck) => Key, options?: { more?: boolean; replaces?: Place }): Tile;
/** Makes a page; what it returns is what a key's opens takes. draw gets the arguments it was opened with. */
export declare function page<A extends PageArgs = PageArgs>(name: string, draw: (deck: Deck, args: Partial<A>) => Page,
  options?: PageOptions<A>): Opening<A>;
/** Lays home out in code; deckd's settings win when they lay home out too. */
export declare function home(rows: HomeLayout): void;
/** Runs fn once deckd has started the extension and settings holds its settings, before any key is drawn. */
export declare function onStart(fn: () => void | Promise<void>): void;
/** Runs fn every ms milliseconds (1000 at least) from when deckd starts the extension, then draws the keys again. */
export declare function every(ms: number, fn: () => void | Promise<void>): void;
/** Runs the extension until deckd stops it. Standard output is deckd's: console.log writes to deckd's log. */
export declare function run(options?: { version?: string }): Promise<void>;
/** Draws every tile and every page on show again now: call it when your data changes. */
export declare function refresh(): void;
/** This extension's settings, from deckd's settings file. */
export declare let settings: Record<string, unknown>;
/** Writes a line to deckd's log. */
export declare function log(...parts: unknown[]): void;
/** PNG bytes of a picture width x height from its pixels, R, G, B, A row by row. */
export declare function png(width: number, height: number, pixels: ArrayLike<number>): Uint8Array;

/** The tiles and pages of one extension; the functions above use one made for you. */
export declare class Extension {
  readonly capabilities: ReadonlySet<string>;
  readonly easel: Easel;
  readonly settings: Record<string, unknown>;
  readonly name: string;
  tile(name: string, draw: (deck: Deck) => Key, options?: { more?: boolean; replaces?: Place }): Tile;
  page<A extends PageArgs = PageArgs>(name: string, draw: (deck: Deck, args: Partial<A>) => Page, options?: PageOptions<A>): Opening<A>;
  home(rows: HomeLayout): void;
  onStart(fn: () => void | Promise<void>): void;
  every(ms: number, fn: () => void | Promise<void>): void;
  /** input and output stand in for standard input and output, in tests: a readable and a writable stream. */
  run(options?: { version?: string; input?: object; output?: { write(text: string): unknown } | null }): Promise<void>;
  refresh(): void;
}

/** The same display-only drawing data is accepted by the CLI, MCP and SDKs. */
export type Scene = "auto" | "metro" | "orbit" | "spotlight" | "waterfall" | "compare" | "trend" | "skyline"
  | "plan" | "flow" | "system" | "list" | "sketch";
export type InkColor = "cyan" | "amber" | "violet" | "red" | "mint" | "white" | "blue" | "slate"
  | "black" | "orange" | `#${string}`;
export type StrokeWidth = 1 | 2 | 3 | 4 | 5 | 6;
export type Glyph = "code" | "db" | "cloud" | "web" | "agent" | "file" | "check" | "branch" | "user"
  | "server" | "queue" | "lock" | "test" | "deploy" | "api" | "mail" | "alert";
export interface Mark {
  op: "line" | "arrow" | "rect" | "box" | "circle" | "dot" | "text" | "path" | "glyph" | "badge"
    | "station" | "polygon" | "curve" | "arc" | "value";
  points: readonly number[];
  color?: InkColor;
  text?: string;
  width?: StrokeWidth;
}
export interface Sample {
  /** 1–30 observations, oldest first. */
  values: readonly number[];
  /** RFC 3339 timestamp for the latest observation. */
  at: string;
  unit?: string;
  label?: string;
}
export interface Metric {
  profile: string;
  region: string;
  namespace: string;
  name: string;
  stat: "Average" | "Sum" | "Minimum" | "Maximum" | "SampleCount";
  dimensions?: Readonly<Record<string, string>>;
}
/** Use at most one of value, sample and metric. */
export interface EaselNode {
  id?: string;
  label: string;
  state?: "idle" | "active" | "done" | "blocked" | "warning";
  icon?: Glyph;
  detail?: string;
  value?: string;
  sample?: Sample;
  metric?: Metric;
  child?: Panel;
  x?: number;
  y?: number;
}
export interface Edge {
  from: string;
  to: string;
  label?: string;
}
export interface Panel {
  title: string;
  kind?: Scene;
  nodes?: readonly EaselNode[];
  edges?: readonly Edge[];
  ink?: readonly Mark[];
  trace?: readonly string[];
}
export interface Board extends Panel {
  id: string;
  /** A stable question for automatic display. Omit to save only in the library. */
  purpose?: string;
}
/** A path names nested node IDs. For a trace edit use a path to the panel, [] for the root. */
export type Patch = { path: readonly string[]; revision?: number } & (
  | (Partial<Omit<EaselNode, "id" | "x" | "y">> & { trace?: never })
  | { trace: readonly string[] }
);
export interface EaselResponse {
  ok: boolean;
  error?: string;
  connected: boolean;
  ready: boolean;
  visible: boolean;
  id?: string;
  disposition?: "visible" | "waiting_for_home" | "library_only" | "dismissed" | "unavailable";
  queued?: boolean;
  revision?: number;
  reason?: string;
  scene?: string;
  advice?: string;
  cursor?: number;
  selection?: string[];
  changed?: boolean;
  mode?: "auto" | "manual" | "off";
  columns?: number;
  rows?: number;
}
export declare class EaselError extends Error {
  constructor(message: string, response?: EaselResponse);
  readonly response?: EaselResponse;
}
/** Ink coordinates run from 0–99 across and 0–39 down. Hotspots use whole key cells. */
export declare class Sketch {
  mark(op: Mark["op"], points: readonly number[], color?: InkColor, text?: string, width?: StrokeWidth): this;
  line(x1: number, y1: number, x2: number, y2: number, color?: InkColor, width?: StrokeWidth): this;
  arrow(x1: number, y1: number, x2: number, y2: number, color?: InkColor, width?: StrokeWidth): this;
  rect(x1: number, y1: number, x2: number, y2: number, color?: InkColor, width?: StrokeWidth): this;
  box(x1: number, y1: number, x2: number, y2: number, color?: InkColor): this;
  circle(x: number, y: number, r: number, color?: InkColor, width?: StrokeWidth): this;
  dot(x: number, y: number, r: number, color?: InkColor): this;
  path(points: readonly number[], color?: InkColor, width?: StrokeWidth): this;
  polygon(points: readonly number[], color?: InkColor): this;
  curve(x1: number, y1: number, ax: number, ay: number, bx: number, by: number, x2: number, y2: number,
    color?: InkColor, width?: StrokeWidth): this;
  /** Clockwise degrees from three o'clock. */
  arc(x: number, y: number, r: number, start: number, sweep: number, color?: InkColor, width?: StrokeWidth): this;
  badge(x: number, y: number, label: string, color?: InkColor): this;
  glyph(x: number, y: number, icon: Glyph, color?: InkColor): this;
  station(x: number, y: number, color?: InkColor): this;
  text(x: number, y: number, label: string, color?: InkColor): this;
  /** Draw the current value of a node on this panel. */
  value(x: number, y: number, nodeId: string, color?: InkColor): this;
  hotspot(x: number, y: number, node: Omit<EaselNode, "x" | "y">): this;
  build(): { kind: "sketch"; ink: Mark[]; nodes: EaselNode[] };
}
export declare function sketch(): Sketch;
export declare class Easel {
  constructor(executable?: string);
  status(id?: string): Promise<EaselResponse>;
  draw(board: Board): Promise<EaselResponse>;
  patch(id: string, patch: Patch): Promise<EaselResponse>;
  clear(id: string): Promise<EaselResponse>;
  /** Wait once for a selection change. Default 8 seconds, range 1–15. */
  follow(id: string, after: number, seconds?: number): Promise<EaselResponse>;
  /** Produce a PNG locally without displaying, querying any service or changing a board. */
  render(board: Board): Promise<Uint8Array>;
}
export declare let easel: Easel;
