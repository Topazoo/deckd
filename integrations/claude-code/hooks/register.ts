// deck-state: keeps ~/.deckd/live/<sessionId>.json up to date with what
// this Claude Code session is doing, for the Stream Deck program to read.
//
// The file holds only the fields of LiveState below. Prompt text, answers,
// tool inputs and outputs, file contents and anything else from the
// conversation are never written: hooks that receive such text (prompt.submit,
// turn.complete, classic.UserPromptSubmit) read only the fields named here.
//
// Every write is a new temporary file in the same folder, then a rename over
// <sessionId>.json, so a reader never sees a half-written file. $.fs creates
// the folders it makes as 0700 and new files as 0600 (seen on this build).
import type {
  EngineInterface,
  PromptOrigin,
  Register,
  SessionState,
  TurnCompleteReason,
} from 'claude-code'

type Status = SessionState['status']
type WaitingFor = NonNullable<SessionState['waitingFor']>
type OriginKind = PromptOrigin['kind']

/** The whole file: one JSON object, every key always present. */
export type LiveState = {
  sessionId: string
  /** The custom name (--name, /rename), from session_title; null when none. */
  name: string | null
  cwd: string | null
  /** Claude Code's own process id; null when it could not be read. */
  pid: number | null
  state: { status: Status; waitingFor: WaitingFor | null; since: string } | null
  /** The last main turn that started; origin is null when no prompt was seen for it. */
  turnStart: { origin: OriginKind | null; at: string } | null
  /** The last main turn that ended. */
  turnEnd: { reason: TurnCompleteReason; at: string } | null
  rateLimits: { kind: string; percentUsed: number; resetsAt: string | null }[] | null
}

type Seed = Pick<LiveState, 'name' | 'state' | 'turnStart' | 'turnEnd' | 'rateLimits'>

/**
 * One prompt as far as this mod keeps it, in memory only: its origin kind and a
 * fingerprint of its text (length and a 32-bit hash) to know the turn it
 * starts. The text itself is not kept.
 */
type Submitted = { kind: OriginKind; size: number; hash: number }

/**
 * What one load of the module knows. A reload starts it over; init() then reads
 * the file this session wrote before, so the fields and times carry over.
 */
type Memory = {
  ready: Promise<void> | undefined
  liveDir: string | undefined
  pid: number | null
  cwd: string | null
  state: LiveState['state']
  heardState: boolean
  rateLimits: LiveState['rateLimits']
  // the current conversation; a new session id starts these over
  sessionId: string | undefined
  name: string | null
  turnStart: LiveState['turnStart']
  turnEnd: LiveState['turnEnd']
  // A prompt sent while no turn runs starts the next main turn. One sent while
  // a turn runs is handed to that turn or starts a later one, and no event says
  // which: the turn whose text begins with it is the one it started.
  fromIdle: Submitted[]
  queued: Submitted[]
  // changes apply in event order on one chain; one loop at a time writes files
  chain: Promise<void>
  flushing: Promise<void> | undefined
  dirty: boolean
  written: string | undefined
  lastText: string | undefined
  ended: Set<string>
  toRemove: Set<string>
  reported: Set<string>
}

const LIVE_DIR = '.deckd/live'
const STATUSES: readonly string[] = ['busy', 'waiting', 'idle']
const WAITING_FOR: readonly string[] = [
  'permission prompt',
  'input needed',
  'dialog open',
  'goal proposal',
  'sandbox request',
  'worker request',
]
const REASONS: readonly string[] = ['answer', 'aborted', 'refusal', 'error']
const MAX_PENDING = 32

export const register: Register = on => {
  const m: Memory = {
    ready: undefined,
    liveDir: undefined,
    pid: null,
    cwd: null,
    state: null,
    heardState: false,
    rateLimits: null,
    sessionId: undefined,
    name: null,
    turnStart: null,
    turnEnd: null,
    fromIdle: [],
    queued: [],
    chain: Promise.resolve(),
    flushing: undefined,
    dirty: false,
    written: undefined,
    lastText: undefined,
    ended: new Set(),
    toRemove: new Set(),
    reported: new Set(),
  }

  on('session.start', ($, e, next) => {
    m.cwd = e.cwd
    observe($, m, () => undefined)
    return next(e)
  })

  on('session.state', ($, e, next) => {
    const status = e.status
    const waitingFor = e.waitingFor ?? null
    observe($, m, at => {
      // Raised only on a change. The first one after a load may repeat the
      // state the file already has; it then keeps that state's start time.
      const before = m.state
      const isRepeat =
        !m.heardState && before !== null && before.status === status && before.waitingFor === waitingFor
      m.state = { status, waitingFor, since: isRepeat ? before.since : iso(at) }
      m.heardState = true
    })
    return next(e)
  })

  on('prompt.submit', async ($, e, next) => {
    const mine: Submitted = { kind: e.origin.kind, ...fingerprint(e.text) }
    const list = e.turnId === undefined ? m.fromIdle : m.queued
    list.push(mine)
    if (list.length > MAX_PENDING) list.shift()
    const entered = await next(e)
    if (entered.drop !== undefined) {
      m.fromIdle = m.fromIdle.filter(one => one !== mine)
      m.queued = m.queued.filter(one => one !== mine)
    } else if (entered.text !== e.text) {
      // a hook beneath rewrote it: the turn begins with the text that entered
      Object.assign(mine, fingerprint(entered.text))
    }
    return entered
  })

  on('turn.start', ($, e, next) => {
    if (e.agentId === undefined) {
      const origin = takeOrigin(m, e.text)
      observe($, m, at => {
        m.turnStart = { origin, at: iso(at) }
      })
    }
    return next(e)
  })

  on('turn.complete', ($, e, next) => {
    if (e.agentId === undefined) {
      const reason = e.reason
      observe($, m, at => {
        m.turnEnd = { reason, at: iso(at) }
      })
    }
    return next(e)
  })

  on('session.measure', ($, e, next) => {
    const readings = e.rateLimits.map(one => ({
      kind: one.kind,
      percentUsed: one.percentUsed,
      resetsAt: one.resetsAt ?? null,
    }))
    observe($, m, () => {
      m.rateLimits = readings.length > 0 ? readings : null
    })
    return next(e)
  })

  on('classic.SessionStart', ($, e, next) => {
    if (e.agent_id === undefined) {
      const id = e.session_id
      const title = e.session_title ?? null
      // A session starting (again, as on a resume) may be written again. This
      // is decided as events arrive, so a later session.end wins.
      m.ended.delete(id)
      observe($, m, () => {
        adopt(m, id)
        m.name = title
      })
    }
    return next(e)
  })

  on('classic.UserPromptSubmit', ($, e, next) => {
    if (e.agent_id === undefined) {
      const id = e.session_id
      const title = e.session_title ?? null
      observe($, m, () => {
        adopt(m, id)
        m.name = title
      })
    }
    return next(e)
  })

  // The session ends (exit, /clear, resume, logout, a signal, a -p run done, or
  // this plugin turned off): its file is removed and is not written again.
  on('session.end', async ($, e, next) => {
    m.ended.add(e.sessionId)
    m.toRemove.add(e.sessionId)
    // the folder, where this load has not learned it yet
    await init($, m).catch(() => undefined)
    if (m.written === e.sessionId) {
      m.written = undefined
      m.lastText = undefined
    }
    if (m.sessionId === e.sessionId) {
      m.sessionId = undefined
      m.name = null
      m.turnStart = null
      m.turnEnd = null
      m.fromIdle = []
      m.queued = []
    }
    schedule($, m)
    await m.flushing
    return next(e)
  })
}

/**
 * Applies one event's change after init, in event order, then writes. The time
 * is read when the event arrives, not when the change is applied.
 */
function observe($: EngineInterface, m: Memory, apply: (at: number) => void): void {
  const at = $.clock.now().catch(() => Date.now())
  m.chain = m.chain
    .then(async () => {
      await init($, m)
      apply(await at)
      schedule($, m)
    })
    .catch(err => report($, m, 'observe', `state update failed: ${String(err)}`))
}

function schedule($: EngineInterface, m: Memory): void {
  m.dirty = true
  m.flushing ??= flush($, m)
}

async function flush($: EngineInterface, m: Memory): Promise<void> {
  try {
    while (m.dirty) {
      m.dirty = false
      for (const id of [...m.toRemove]) {
        const file = fileOf(m, id)
        if (file === undefined) continue
        m.toRemove.delete(id)
        await $.fs.remove(file).catch(() => undefined)
      }
      await writeNow($, m)
    }
  } finally {
    m.flushing = undefined
  }
}

async function writeNow($: EngineInterface, m: Memory): Promise<void> {
  if (m.liveDir === undefined) return
  const id = await $.session.id()
  if (m.ended.has(id) || !isSafeId(id)) return
  adopt(m, id)
  m.cwd = await $.session.cwd().catch(() => m.cwd)
  const record: LiveState = {
    sessionId: id,
    name: m.name,
    cwd: m.cwd,
    pid: m.pid,
    state: m.state,
    turnStart: m.turnStart,
    turnEnd: m.turnEnd,
    rateLimits: m.rateLimits,
  }
  const text = `${JSON.stringify(record, null, 2)}\n`
  if (m.written === id && text === m.lastText) return
  const file = `${m.liveDir}/${id}.json`
  const temporary = `${m.liveDir}/.${id}.${crypto.randomUUID()}.tmp`
  try {
    await $.fs.write(temporary, text)
    await $.fs.rename(temporary, file)
    m.written = id
    m.lastText = text
  } catch (err) {
    await $.fs.remove(temporary).catch(() => undefined)
    report($, m, 'write', `could not write ${file}: ${String(err)}`)
  }
}

/**
 * A new conversation in this process (/clear, a resume, a branch): it starts
 * with no turns, and the previous conversation's file is removed.
 */
function adopt(m: Memory, id: string): void {
  if (m.sessionId === id) return
  if (m.written !== undefined && m.written !== id) {
    m.ended.add(m.written)
    m.toRemove.add(m.written)
    m.written = undefined
    m.lastText = undefined
    m.dirty = true
  }
  m.sessionId = id
  m.name = null
  m.turnStart = null
  m.turnEnd = null
}

/**
 * The origin of the main turn starting with `text`. A prompt sent from idle
 * starts it, and then anything still queued joined an earlier turn. Otherwise
 * it is the first queued prompt the text begins with (queued prompts go out in
 * the order typed); with none, the turn began without a prompt this mod saw.
 */
function takeOrigin(m: Memory, text: string): OriginKind | null {
  const first = m.fromIdle.shift()
  if (first !== undefined) {
    m.queued = []
    return first.kind
  }
  const index = m.queued.findIndex(one => startsWith(text, one))
  if (index === -1) return null
  const found = m.queued[index]
  m.queued = m.queued.slice(index + 1)
  return found?.kind ?? null
}

function fingerprint(text: string): { size: number; hash: number } {
  // FNV-1a over UTF-16 code units: enough to tell a few queued prompts apart
  let hash = 0x811c9dc5
  for (let i = 0; i < text.length; i += 1) {
    hash ^= text.charCodeAt(i)
    hash = Math.imul(hash, 0x01000193) >>> 0
  }
  return { size: text.length, hash }
}

function startsWith(text: string, one: Submitted): boolean {
  if (one.size === 0 || text.length < one.size) return false
  return fingerprint(text.slice(0, one.size)).hash === one.hash
}

function init($: EngineInterface, m: Memory): Promise<void> {
  m.ready ??= start($, m)
  return m.ready
}

async function start($: EngineInterface, m: Memory): Promise<void> {
  const home = (await $.env.get('HOME')) ?? (await $.env.get('USERPROFILE'))
  if (home === undefined || home === '') {
    report($, m, 'home', 'no HOME or USERPROFILE, so no state file is written')
  } else {
    m.liveDir = `${trimEnd(home)}/${LIVE_DIR}`
  }
  m.pid = await findPid($)
  const id = await $.session.id()
  adopt(m, id)
  const seed = await readSeed($, m, id)
  if (seed !== undefined) {
    m.name = seed.name
    m.turnStart = seed.turnStart
    m.turnEnd = seed.turnEnd
    m.rateLimits = seed.rateLimits
  }
  const now = await $.clock.now()
  const info = await $.session.info().catch(() => undefined)
  const status = info?.state?.status ?? 'idle'
  const waitingFor = info?.state?.waitingFor ?? null
  const before = seed?.state ?? null
  const isSame = before !== null && before.status === status && before.waitingFor === waitingFor
  m.state = { status, waitingFor, since: isSame ? before.since : iso(now) }
}

async function readSeed($: EngineInterface, m: Memory, id: string): Promise<Seed | undefined> {
  const file = fileOf(m, id)
  if (file === undefined) return undefined
  try {
    return parseSeed(JSON.parse(await $.fs.read(file)), id)
  } catch {
    return undefined
  }
}

// Claude Code's own process id: the parent of a shell it starts, read once per
// load. ($.process.hookEnv() also names it, as CLAUDE_PID, but that call
// creates this plugin's data folder under ~/.claude, which this mod avoids.)
async function findPid($: EngineInterface): Promise<number | null> {
  try {
    const ran = await $.process.run(['/bin/sh', '-c', 'echo $PPID'], { timeoutMs: 5000 })
    const value = Number(ran.stdout.trim())
    return ran.exitCode === 0 && Number.isSafeInteger(value) && value > 1 ? value : null
  } catch {
    return null
  }
}

function report($: EngineInterface, m: Memory, key: string, text: string): void {
  if (m.reported.has(key)) return
  m.reported.add(key)
  try {
    $.ui.log(text, { to: 'debug' })
  } catch {
    // the debug line is best effort
  }
}

function fileOf(m: Memory, id: string): string | undefined {
  return m.liveDir !== undefined && isSafeId(id) ? `${m.liveDir}/${id}.json` : undefined
}

function iso(ms: number): string {
  return new Date(Number.isFinite(ms) ? ms : Date.now()).toISOString()
}

function isSafeId(id: string): boolean {
  if (id.length === 0 || id.length > 200) return false
  for (const ch of id) {
    const isLetter = (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
    const isDigit = ch >= '0' && ch <= '9'
    if (!isLetter && !isDigit && ch !== '-' && ch !== '_') return false
  }
  return true
}

function trimEnd(path: string): string {
  let end = path.length
  while (end > 1 && (path[end - 1] === '/' || path[end - 1] === '\\')) end -= 1
  return path.slice(0, end)
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function parseSeed(data: unknown, id: string): Seed | undefined {
  if (!isRecord(data) || data.sessionId !== id) return undefined
  return {
    name: typeof data.name === 'string' ? data.name : null,
    state: parseState(data.state),
    turnStart: parseTurnStart(data.turnStart),
    turnEnd: parseTurnEnd(data.turnEnd),
    rateLimits: parseRateLimits(data.rateLimits),
  }
}

function parseState(value: unknown): LiveState['state'] {
  if (!isRecord(value) || typeof value.since !== 'string') return null
  const { status, waitingFor } = value
  if (typeof status !== 'string' || !STATUSES.includes(status)) return null
  if (waitingFor !== null && (typeof waitingFor !== 'string' || !WAITING_FOR.includes(waitingFor))) {
    return null
  }
  return { status: status as Status, waitingFor: waitingFor as WaitingFor | null, since: value.since }
}

function parseTurnStart(value: unknown): LiveState['turnStart'] {
  if (!isRecord(value) || typeof value.at !== 'string') return null
  const { origin } = value
  if (origin !== null && typeof origin !== 'string') return null
  return { origin: origin as OriginKind | null, at: value.at }
}

function parseTurnEnd(value: unknown): LiveState['turnEnd'] {
  if (!isRecord(value) || typeof value.at !== 'string') return null
  const { reason } = value
  if (typeof reason !== 'string' || !REASONS.includes(reason)) return null
  return { reason: reason as TurnCompleteReason, at: value.at }
}

function parseRateLimits(value: unknown): LiveState['rateLimits'] {
  if (!Array.isArray(value) || value.length === 0) return null
  const out: NonNullable<LiveState['rateLimits']> = []
  for (const one of value) {
    if (!isRecord(one) || typeof one.kind !== 'string' || typeof one.percentUsed !== 'number') {
      return null
    }
    const resetsAt = typeof one.resetsAt === 'string' ? one.resetsAt : null
    out.push({ kind: one.kind, percentUsed: one.percentUsed, resetsAt })
  }
  return out
}
