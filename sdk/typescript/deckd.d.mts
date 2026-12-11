// Types for deckd.mjs: keys for deckd, the Stream Deck program, declared the way the deck shows them.

/** A key's layout. */
export type Style = "button" | "number" | "note" | "picture";

/** A key's colour, which always means a state. */
export type Status = "idle" | "your-turn" | "decide" | "busy" | "stuck" | "done" | "alert" | "warning";

/** A picture: a file path (~/ is your home), an https address, a data: address, or PNG, JPEG or GIF bytes. */
export type Picture = string | Uint8Array;

/** What a press runs: it may return a word the key shows for a moment, such as "ADDED". */
export type Handler = () => string | void | Promise<string | void>;

/** One key: what it shows, and what a press does. */
export interface Key {
  /** Its words: two lines at most; deckd picks the size and never cuts a word. */
  title?: string;
  /** The bottom line. */
  subtitle?: string;
  /** One of deckd's icons by name, such as "plus-circle" (the files in deckd's internal/render/icons). */
  icon?: string;
  /** A picture where the icon would go (across the key for style "picture"). An animated GIF plays at its own speed. */
  image?: Picture;
  /** Pictures shown in turn, fps a second (1 to 60; 10 when not given), looping: deckd plays them. */
  animation?: { frames: Picture[]; fps?: number };
  /** "button" (the default), "number" (the title set large), "note" (no box) or "picture" (across the whole key). */
  style?: Style;
  /** The key's colour: "idle" (the default), "your-turn", "decide", "busy", "stuck", "done", "alert" or "warning". */
  status?: Status;
  /** Drawn at about half brightness: seen, or not for now. */
  dim?: boolean;
  /** Its icon turns: something is running. */
  spin?: boolean;
  /** A tap opens one of your pages, with a chevron in the corner. */
  opens?: Opening;
  /** A tap opens an https address, with an arrow in the corner. */
  link?: string;
  /** A tap puts this text on the clipboard. */
  copy?: string;
  /** A tap runs this. */
  onPress?: Handler;
  /** A completed hold runs this: for anything that changes something. The key says HOLD 1 SECOND when it has no subtitle. */
  onHold?: Handler;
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
}

/** A page a key opens: what page(...) returns, or that .with({...}) for one of many things. */
export declare class Opening {
  readonly name: string;
  readonly args: Record<string, string | number | boolean>;
  with(args: Record<string, string | number | boolean>): Opening;
}

/** A Claude Code chat deckd sees. */
export interface Chat {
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

/** What a key may read of what deckd sees. */
export interface Deck {
  page: string;
  chats: Chat[];
  waitingChats: Chat[];
  pullRequests: PullRequest[];
}

/** Puts a key on home, where deckd's settings grid names it "<extension>:<name>"; draw works it out each time. */
export declare function tile(name: string, draw: (deck: Deck) => Key): void;
/** Makes a page; what it returns is what a key's opens takes. draw gets the arguments it was opened with. */
export declare function page(name: string, draw: (deck: Deck, args: Record<string, string | number | boolean>) => Page): Opening;
/** Runs fn once deckd has started the extension and settings holds its settings, before any key is drawn. */
export declare function onStart(fn: () => void): void;
/** Runs the extension until deckd stops it. Standard output is deckd's: console.log writes to deckd's log. */
export declare function run(options?: { version?: string }): Promise<void>;
/** Draws every tile and every page on show again now: call it when your data changes. */
export declare function refresh(): void;
/** This extension's settings, from deckd's settings file. */
export declare const settings: Record<string, unknown>;
/** Writes a line to deckd's log. */
export declare function log(...parts: unknown[]): void;
/** PNG bytes of a picture width x height from its pixels, R, G, B, A row by row. */
export declare function png(width: number, height: number, pixels: ArrayLike<number>): Uint8Array;

/** The tiles and pages of one extension; the functions above use one made for you. */
export declare class Extension {
  readonly settings: Record<string, unknown>;
  readonly name: string;
  tile(name: string, draw: (deck: Deck) => Key): void;
  page(name: string, draw: (deck: Deck, args: Record<string, string | number | boolean>) => Page): Opening;
  onStart(fn: () => void): void;
  /** input and output stand in for standard input and output, in tests: a readable and a writable stream. */
  run(options?: { version?: string; input?: object; output?: { write(text: string): unknown } | null }): Promise<void>;
  refresh(): void;
}
