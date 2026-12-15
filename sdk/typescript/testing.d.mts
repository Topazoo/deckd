// Types for testing.mjs: test a deckd extension of your own without deckd.
import type { Status } from "./deckd.mjs";

/** An action on a key as deckd gets it. */
export interface DrawnAction {
  kind: string;
  id?: string;
  link?: string;
  text?: string;
  page?: string;
}

/** A key as your code drew it: its looks by the names a key takes, and what a tap, a hold and a double tap do. */
export interface Drawn {
  /** The face as deckd gets it. */
  face: Record<string, unknown>;
  id: string;
  title: string;
  subtitle: string;
  icon: string;
  image: string;
  style: string;
  status: Status;
  dim: boolean;
  spin: boolean;
  tap: DrawnAction | null;
  hold: DrawnAction | null;
  doubleTap: DrawnAction | null;
  /** Your code threw while drawing it: the error is in the log. */
  failed: boolean;
}

/** A page as your code drew it: its title, the line under it, and its keys in order. */
export interface DrawnPage {
  title: string;
  subtitle: string;
  keys: Drawn[];
  stay: boolean;
  failed: boolean;
  /** The page's key with this title. */
  key(title: string): Drawn;
}

/** Your extension, started as deckd starts it, with its keys drawn when you ask. */
export interface Harness {
  /** What the extension answered to initialize: its tiles, pages and the rest. */
  manifest: Record<string, unknown>;
  /** Every message the extension sent, in order, as deckd would get it. */
  sent: Record<string, unknown>[];
  /** The tile's key, drawn now for deck (the state as deckd sends it), or for the deck given last. */
  tile(name: string, deck?: Record<string, unknown>): Drawn;
  /** The page, opened and drawn now for deck; args are what a key's opens gives a page for one of many things. */
  page(name: string, deck?: Record<string, unknown>, args?: Record<string, string | number | boolean>): DrawnPage;
  /** Suspend, resume or close a page by its original name and arguments. */
  lifecycle(event: "suspend" | "resume" | "close", page: string, args?: Record<string, string | number | boolean>, reason?: string): void;
  /** Presses a key as deckd does and gives the word it answered; a press your code failed throws. */
  press(key: Drawn, how?: { hold?: boolean; double?: boolean }): Promise<string>;
  /** Runs each function given to every() once, then draws the keys again. */
  tick(): Promise<void>;
  /** Removes the folder pictures went to. */
  close(): void;
}

/** Runs your extension's file under a harness and starts it as deckd would, with its settings. */
export declare function load(path: string, options?: { settings?: Record<string, unknown> }): Promise<Harness>;
