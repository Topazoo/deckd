import type { On, PromptSubmitInput, SessionState } from 'claude-code'
import { expect, mock, test } from 'claude-code/testing'

// Nothing sits beneath the plugin in a test: the hooks below stand for the
// engine. A call on `$` is answered `{ value }`, an event by its own result.

const T0 = Date.UTC(2026, 11, 8, 4, 0, 0)
const HOME = '/home/tester'
const LIVE = `${HOME}/.deckd/live`
// Words that must never reach the file: they only appear in a prompt or answer.
const PROMPT = 'refactor the payments module, codeword tangerine-77'
const ANSWER = 'Done, and the codeword is zucchini-42.'
const at = (ms: number): string => new Date(T0 + ms).toISOString()

type Options = {
  sid: string
  state?: SessionState
  files?: Record<string, string>
}

function world(on: On, options: Options) {
  const clock = mock.clock(on, { now: T0 })
  mock.env(on, { HOME })
  const files = new Map<string, string>(Object.entries(options.files ?? {}))
  const writes: string[] = []
  const ops: string[] = []
  const logs: string[] = []
  let sid = options.sid
  let isDropNext = false
  let rewriteTo: string | undefined
  let insideSubmit: ((e: PromptSubmitInput) => Promise<void>) | undefined

  on('session.id', () => ({ value: sid }))
  on('session.cwd', () => ({ value: '/work/app' }))
  on('session.info', () => ({
    value: options.state ? { transcriptPath: '', state: options.state } : { transcriptPath: '' },
  }))
  on('process.run', () => ({
    value: { exitCode: 0, stdout: '4242\n', stderr: '', isStdoutTruncated: false, isStderrTruncated: false },
  }))
  on('ui.log', (_, e) => {
    logs.push(e.text)
    return { value: undefined }
  })
  on('fs.write', (_, e) => {
    files.set(e.path, e.text)
    writes.push(e.text)
    ops.push(`write ${e.path}`)
    return { value: undefined }
  })
  on('fs.rename', (_, e) => {
    const text = files.get(e.from)
    if (text === undefined) return { deny: 'ENOENT' }
    files.delete(e.from)
    files.set(e.to, text)
    ops.push(`rename ${e.from} -> ${e.to}`)
    return { value: undefined }
  })
  on('fs.remove', (_, e) => {
    if (!files.delete(e.path)) return { deny: 'ENOENT' }
    ops.push(`remove ${e.path}`)
    return { value: undefined }
  })
  on('fs.read', (_, e) => {
    const text = files.get(e.path)
    return text === undefined ? { deny: 'ENOENT' } : { value: text }
  })

  on('session.start', (_, e) => ({ cwd: e.cwd }))
  on('session.state', (_, e) => ({ status: e.status }))
  on('prompt.submit', async (_, e) => {
    if (isDropNext) {
      isDropNext = false
      return { drop: 'refused by a test hook' }
    }
    if (insideSubmit) await insideSubmit(e)
    const text = rewriteTo ?? e.text
    rewriteTo = undefined
    return { text, origin: e.origin }
  })
  on('turn.start', (_, e) => ({ turnId: e.turnId }))
  on('turn.complete', (_, e) => ({ text: e.answer }))
  on('session.measure', (_, e) => ({ changed: e.changed }))
  on('session.end', (_, e) => ({ sessionId: e.sessionId }))
  on('classic.SessionStart', () => ({}))
  on('classic.UserPromptSubmit', () => ({}))

  return {
    clock,
    files,
    writes,
    ops,
    logs,
    setSid(next: string) {
      sid = next
    },
    dropNext() {
      isDropNext = true
    },
    rewriteNext(text: string) {
      rewriteTo = text
    },
    onSubmit(fn: (e: PromptSubmitInput) => Promise<void>) {
      insideSubmit = fn
    },
    json(id: string): unknown {
      const text = files.get(`${LIVE}/${id}.json`)
      return text === undefined ? undefined : JSON.parse(text)
    },
    async settle() {
      for (let i = 0; i < 5; i += 1) await clock.settle()
    },
  }
}

const CONTEXT = { window: 200000 }

test('a turn writes state, origin, end and rate limits, and no conversation text', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })

  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.classic.SessionStart({ source: 'startup', session_id: 'sess-1', session_title: 'deck work' })
  await w.settle()
  expect(w.json('sess-1')).toEqual({
    sessionId: 'sess-1',
    name: 'deck work',
    cwd: '/work/app',
    pid: 4242,
    state: { status: 'idle', waitingFor: null, since: at(0) },
    turnStart: null,
    turnEnd: null,
    rateLimits: null,
  })

  // The engine raises turn.start while the prompt's hooks wait on next(e).
  w.onSubmit(async () => {
    await $.turn.start({ text: PROMPT, turnId: 't1' })
  })
  await w.clock.advance(1000)
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.classic.UserPromptSubmit({ prompt: PROMPT, session_id: 'sess-1', session_title: 'deck work' })
  await $.session.state({ status: 'busy' })
  await w.clock.advance(2000)
  await $.session.state({ status: 'waiting', waitingFor: 'permission prompt' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({
    state: { status: 'waiting', waitingFor: 'permission prompt', since: at(3000) },
    turnStart: { origin: 'composer', at: at(1000) },
    turnEnd: null,
  })

  await w.clock.advance(4000)
  await $.session.state({ status: 'busy' })
  await $.session.measure({
    context: CONTEXT,
    rateLimits: [
      { kind: 'five_hour', percentUsed: 41.5, resetsAt: '2026-12-08T07:00:00.000Z' },
      { kind: 'seven_day', percentUsed: 29 },
    ],
    changed: ['context', 'rateLimits'],
  })
  await w.clock.advance(500)
  await $.turn.complete({ answer: ANSWER, durationMs: 6500, isAborted: false, turnId: 't1', reason: 'answer' })
  await $.session.state({ status: 'idle' })
  await w.settle()

  expect(w.json('sess-1')).toEqual({
    sessionId: 'sess-1',
    name: 'deck work',
    cwd: '/work/app',
    pid: 4242,
    state: { status: 'idle', waitingFor: null, since: at(7500) },
    turnStart: { origin: 'composer', at: at(1000) },
    turnEnd: { reason: 'answer', at: at(7500) },
    rateLimits: [
      { kind: 'five_hour', percentUsed: 41.5, resetsAt: '2026-12-08T07:00:00.000Z' },
      { kind: 'seven_day', percentUsed: 29, resetsAt: null },
    ],
  })

  // Nothing of the prompt or the answer was ever written, temporary files included.
  for (const text of w.writes) {
    expect(text).not.toContain('tangerine')
    expect(text).not.toContain('zucchini')
  }
  // Each write goes to a temporary file in the folder, then is renamed over the file.
  const final = `${LIVE}/sess-1.json`
  expect(w.ops.filter(op => op === `write ${final}`)).toHaveLength(0)
  for (const op of w.ops.filter(one => one.startsWith('write '))) {
    expect(op).toStartWith(`write ${LIVE}/.sess-1.`)
    expect(op).toEndWith('.tmp')
  }
  expect(w.ops.filter(op => op.startsWith('rename ')).every(op => op.endsWith(`-> ${final}`))).toBe(true)
  expect([...w.files.keys()]).toEqual([final])
  expect(w.logs).toEqual([])
})

test('subagent turns leave the main turn alone', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.turn.start({ text: PROMPT, turnId: 't1' })
  await w.clock.advance(1000)
  await $.turn.start({ text: 'sub task', turnId: 'a1', agentId: 'agent-1' })
  await $.turn.complete({
    answer: 'sub done',
    durationMs: 10,
    isAborted: false,
    turnId: 'a1',
    agentId: 'agent-1',
    reason: 'error',
  })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({
    turnStart: { origin: 'composer', at: at(0) },
    turnEnd: null,
  })
})

test('a message typed during a turn gives the turn it starts its origin', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'loop prompt', wait: false, origin: { kind: 'scheduled-trigger' } })
  await $.turn.start({ text: 'loop prompt', turnId: 't1' })
  // delivered into t1 and answered there
  await $.prompt.submit({ text: 'task done', wait: false, origin: { kind: 'task-notification' }, turnId: 't1' })
  // typed while t1 runs: still queued when t1 ends, so it starts t2 with no new submit
  await $.prompt.submit({ text: 'and then this', wait: true, origin: { kind: 'composer' }, turnId: 't1' })
  await w.clock.advance(1000)
  await $.turn.complete({ answer: ANSWER, durationMs: 1000, isAborted: false, turnId: 't1', reason: 'answer' })
  await w.clock.advance(10)
  await $.turn.start({ text: 'and then this', turnId: 't2' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({
    turnStart: { origin: 'composer', at: at(1010) },
    turnEnd: { reason: 'answer', at: at(1000) },
  })
})

test('a turn that begins without a prompt it can match has no origin', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.turn.start({ text: PROMPT, turnId: 't1' })
  await $.prompt.submit({ text: 'peer says hi', wait: false, origin: { kind: 'peer' }, turnId: 't1' })
  await $.turn.complete({ answer: ANSWER, durationMs: 5, isAborted: false, turnId: 't1', reason: 'answer' })
  await w.clock.advance(1000)
  // a continuation: no typed prompt, so its text is empty
  await $.turn.start({ text: '', turnId: 't2' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ turnStart: { origin: null, at: at(1000) } })
})

test('a prompt a hook rewrites still matches the turn it starts', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.turn.start({ text: PROMPT, turnId: 't1' })
  w.rewriteNext('expanded by a hook')
  await $.prompt.submit({ text: '/short', wait: false, origin: { kind: 'plugin', name: 'helper' }, turnId: 't1' })
  await $.turn.complete({ answer: ANSWER, durationMs: 5, isAborted: false, turnId: 't1', reason: 'answer' })
  await $.turn.start({ text: 'expanded by a hook', turnId: 't2' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ turnStart: { origin: 'plugin' } })
})

test('a delivery into a running turn does not change who started it', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.prompt.submit({ text: 'loop prompt', wait: false, origin: { kind: 'scheduled-trigger' } })
  await $.turn.start({ text: 'loop prompt', turnId: 't1' })
  await $.prompt.submit({ text: 'task done', wait: false, origin: { kind: 'task-notification' }, turnId: 't1' })
  await w.clock.advance(1000)
  await $.turn.complete({ answer: ANSWER, durationMs: 1000, isAborted: true, turnId: 't1', reason: 'aborted' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({
    turnStart: { origin: 'scheduled-trigger', at: at(0) },
    turnEnd: { reason: 'aborted', at: at(1000) },
  })

  // The next prompt from an idle session starts the next turn, whatever was delivered before.
  await w.clock.advance(1000)
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.turn.start({ text: PROMPT, turnId: 't2' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ turnStart: { origin: 'composer', at: at(2000) } })
})

test('a dropped prompt starts nothing', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  w.dropNext()
  const entered = await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  expect(entered.drop).toBe('refused by a test hook')
  await w.clock.advance(1000)
  await $.turn.start({ text: '', turnId: 't1' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ turnStart: { origin: null, at: at(1000) } })
})

test('the end of a session removes its file, and nothing writes it again', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await w.settle()
  expect(w.json('sess-1')).toBeDefined()

  await $.session.end({ reason: 'prompt_input_exit', sessionId: 'sess-1', resume: { id: 'sess-1' } })
  expect(w.json('sess-1')).toBeUndefined()
  await $.session.state({ status: 'busy' })
  await w.settle()
  expect(w.json('sess-1')).toBeUndefined()
  expect([...w.files.keys()]).toEqual([])
})

test('an end that comes first after a load still removes the file for good', async ($, on) => {
  const before = {
    sessionId: 'sess-1',
    name: null,
    cwd: '/work/app',
    pid: 1111,
    state: { status: 'idle', waitingFor: null, since: at(-5000) },
    turnStart: null,
    turnEnd: null,
    rateLimits: null,
  }
  const w = world(on, { sid: 'sess-1', files: { [`${LIVE}/sess-1.json`]: JSON.stringify(before) } })
  await $.session.end({ reason: 'other', sessionId: 'sess-1', resume: { id: 'sess-1' } })
  expect(w.json('sess-1')).toBeUndefined()
  await $.classic.UserPromptSubmit({ prompt: PROMPT, session_id: 'sess-1' })
  await $.session.state({ status: 'busy' })
  await w.settle()
  expect([...w.files.keys()]).toEqual([])
})

test('/clear moves to a new file for the new session id', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  await $.classic.SessionStart({ source: 'startup', session_id: 'sess-1', session_title: 'first' })
  await $.prompt.submit({ text: PROMPT, wait: false, origin: { kind: 'composer' } })
  await $.turn.start({ text: PROMPT, turnId: 't1' })
  await $.turn.complete({ answer: ANSWER, durationMs: 5, isAborted: false, turnId: 't1', reason: 'answer' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ name: 'first', turnEnd: { reason: 'answer' } })

  await w.clock.advance(1000)
  await $.session.end({ reason: 'clear', sessionId: 'sess-1', resume: { id: 'sess-1' } })
  w.setSid('sess-2')
  await $.classic.SessionStart({ source: 'clear', session_id: 'sess-2' })
  await w.settle()
  expect(w.json('sess-1')).toBeUndefined()
  expect(w.json('sess-2')).toEqual({
    sessionId: 'sess-2',
    name: null,
    cwd: '/work/app',
    pid: 4242,
    state: { status: 'idle', waitingFor: null, since: at(0) },
    turnStart: null,
    turnEnd: null,
    rateLimits: null,
  })
})

test('a reload keeps what the file already holds, waiting time included', async ($, on) => {
  const before = {
    sessionId: 'sess-1',
    name: 'kept name',
    cwd: '/old/place',
    pid: 1111,
    state: { status: 'waiting', waitingFor: 'input needed', since: at(-60000) },
    turnStart: { origin: 'composer', at: at(-90000) },
    turnEnd: null,
    rateLimits: [{ kind: 'seven_day', percentUsed: 12, resetsAt: null }],
  }
  const w = world(on, {
    sid: 'sess-1',
    state: { status: 'waiting', waitingFor: 'input needed' },
    files: { [`${LIVE}/sess-1.json`]: JSON.stringify(before) },
  })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  // a load while the session waits raises that state again
  await $.session.state({ status: 'waiting', waitingFor: 'input needed' })
  await w.settle()
  expect(w.json('sess-1')).toEqual({ ...before, cwd: '/work/app', pid: 4242 })

  await w.clock.advance(5000)
  await $.session.state({ status: 'busy' })
  await w.settle()
  expect(w.json('sess-1')).toMatchObject({ state: { status: 'busy', waitingFor: null, since: at(5000) } })
})

test('nothing is rewritten when nothing changed', async ($, on) => {
  const w = world(on, { sid: 'sess-1' })
  await $.session.start({ cwd: '/work/app', surface: 'terminal', isInteractive: true })
  const reading = { context: CONTEXT, rateLimits: [{ kind: 'seven_day', percentUsed: 29 }] }
  await $.session.measure({ ...reading, changed: ['rateLimits'] })
  await w.settle()
  const renames = w.ops.filter(op => op.startsWith('rename ')).length
  await $.session.measure({ ...reading, changed: ['promptCache'] })
  await $.session.measure({ ...reading, changed: ['context', 'cost'] })
  await w.settle()
  expect(w.ops.filter(op => op.startsWith('rename ')).length).toBe(renames)
})
