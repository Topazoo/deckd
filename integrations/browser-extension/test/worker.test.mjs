// Checks worker.js's pairing with deckd: it says nothing about a call to, and takes no press from, a program on port
// 47391 that has not proved it holds this browser's key; it gets that key only by pairing on the deck, where its code
// and key are the ones deckd works out. Run: node --test integrations/browser-extension/test/*.test.mjs.
// The proofs and the pairing vector are the ones internal/bridge/pair_test.go and internal/pairing/store_test.go
// check, worked out with Python's hmac.
import assert from 'node:assert/strict'
import { createHmac, webcrypto } from 'node:crypto'
import fs from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const src = fs.readFileSync(new URL('../worker.js', import.meta.url), 'utf8')
const KEY = 'AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8' // the bytes 0 to 31
const ID = 'I'.repeat(22)
const mac = (says, a, b, key = KEY) => createHmac('sha256', Buffer.from(key, 'base64url')).update(says + a + '|' + b).digest('base64url')
const CALL = { app: 'meet', url: 'https://meet.google.com/abc-defg-hij', joined: true, mic: 'on', cam: 'off', hand: 'down', leave: true }
const settle = () => new Promise(resolve => setTimeout(resolve, 30))
// until waits for get() to give something, up to 2 s: the worker makes its pairing keys with WebCrypto first, which a
// busy machine (CI) took longer than one settle for, and the test read a socket that was not there yet.
const until = async (get, ms = 2000) => {
  for (const end = Date.now() + ms; ; await new Promise(resolve => setTimeout(resolve, 5))) {
    const v = get()
    if (v) return v
    if (Date.now() > end) throw new Error('timed out waiting for ' + get)
  }
}
const BASE = 'chrome-extension://mfmmeepamehpdbhebaonjpgcnfgmabmf/'

// worker runs worker.js in a fake browser. Each WebSocket it opens is kept, so the test can play deckd. stored is the
// pairing this browser keeps (null: none); zeros makes its random nonces all zero bytes.
function worker ({ stored = { id: ID, key: KEY }, zeros = false } = {}) {
  const sockets = []
  const badges = []
  const opened = []
  const warnings = []
  const store = stored ? { pairing: { ...stored } } : {}
  class FakeSocket {
    constructor (url) { this.url = url; this.sent = []; this.readyState = 0; this.closed = false; sockets.push(this) }
    send (s) { this.sent.push(JSON.parse(s)) }
    close () { if (this.closed) return; this.closed = true; this.readyState = 3; if (this.onclose) this.onclose() }
    open () { this.readyState = 1; this.onopen() }
    hear (m) { return this.onmessage({ data: JSON.stringify(m) }) }
  }
  FakeSocket.OPEN = 1
  let onConnect, onInstalled
  const ctx = {
    chrome: {
      runtime: {
        getURL: p => BASE + p,
        onConnect: { addListener: f => { onConnect = f } },
        onInstalled: { addListener: f => { onInstalled = f } }
      },
      storage: {
        local: {
          get: async k => (k in store ? { [k]: store[k] } : {}),
          set: async o => { Object.assign(store, JSON.parse(JSON.stringify(o))) },
          remove: async k => { delete store[k] }
        }
      },
      action: { setBadgeText: b => badges.push(b.text), onClicked: { addListener () {} } },
      tabs: { create: o => opened.push(o.url) }
    },
    navigator: { userAgentData: { brands: [{ brand: 'Not_A Brand' }, { brand: 'Chromium' }, { brand: 'Google Chrome' }] } },
    WebSocket: FakeSocket,
    crypto: { subtle: webcrypto.subtle, getRandomValues: a => (zeros ? a.fill(0) : webcrypto.getRandomValues(a)) },
    console: { warn: (...a) => warnings.push(a.join(' ')) },
    TextEncoder,
    btoa,
    atob,
    setInterval () {}
  }
  ctx.self = ctx
  vm.runInNewContext(src, ctx)
  // tab is a call tab's content script: it connects, then reports the call.
  function tab (id, name = 'call-v5') {
    const pressed = []
    let onMsg
    onConnect({
      name,
      sender: { tab: { id } },
      postMessage: m => pressed.push(m),
      onMessage: { addListener: f => { onMsg = f } },
      onDisconnect: { addListener () {} }
    })
    const say = state => onMsg({ type: 'state', ...state })
    say(CALL)
    return { pressed, say }
  }
  // page is a port from a page: the extension's pairing page unless from says otherwise.
  function page (from = BASE + 'pair.html') {
    const heard = []
    let onMsg, onGone
    onConnect({
      name: 'pair',
      sender: { url: from },
      postMessage: m => heard.push(m),
      onMessage: { addListener: f => { onMsg = f } },
      onDisconnect: { addListener: f => { onGone = f } }
    })
    return { heard, say: m => onMsg && onMsg(m), close: () => onGone && onGone(), listened: () => !!onMsg }
  }
  return { sockets, tab, page, store, badges, opened, warnings, ctx, installed: () => onInstalled({ reason: 'install' }) }
}

test('says hello with its id and nothing else until deckd proves the key', async () => {
  const w = worker()
  const t = w.tab(1)
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  assert.equal(s.sent.length, 1)
  assert.equal(s.sent[0].type, 'hello')
  assert.equal(s.sent[0].id, ID)
  assert.match(s.sent[0].nonce, /^[A-Za-z0-9_-]{22}$/)
  t.say(CALL)
  s.hear({ type: 'press', control: 'mic' }) // a program that does not pair
  await settle()
  assert.equal(s.closed, true)
  assert.deepEqual(t.pressed, [])
  assert.equal(s.sent.length, 1, 'it said more than hello')
  assert.ok(w.warnings.length > 0, 'it did not say why it closed')
})

test('drops a deckd whose proof is not the key', async () => {
  const w = worker()
  const t = w.tab(1)
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  const theirs = 'B'.repeat(22)
  s.hear({ type: 'hello', nonce: theirs, proof: mac('deckd server|', 'X'.repeat(22), theirs) }) // a proof for another nonce
  await settle()
  assert.equal(s.closed, true)
  assert.equal(s.sent.length, 1, 'it answered a wrong proof')
  t.say(CALL) // connects again
  await settle()
  const s2 = await until(() => w.sockets[1])
  s2.open()
  s2.hear({ type: 'hello', nonce: theirs, proof: 'not base64 at all!' })
  await settle()
  assert.equal(s2.closed, true)
  assert.equal(s2.sent.length, 1)
  assert.deepEqual(t.pressed, [])
  assert.ok(!w.warnings.join(' ').includes(KEY), 'a warning showed the key')
})

test('with the shared vector it pairs, then reports and takes presses', async () => {
  const w = worker({ zeros: true })
  const t = w.tab(1)
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  assert.equal(s.sent[0].nonce, 'A'.repeat(22))
  s.hear({ type: 'hello', nonce: 'B'.repeat(22), proof: 'FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4' })
  await settle()
  assert.equal(s.closed, false)
  assert.deepEqual(s.sent[1], { type: 'auth', proof: 'HcUNxV3KQ1b9fCKeE_xsemsZAfOMoCk96HpVDE5uBKc' })
  assert.equal(s.sent[2].type, 'state')
  assert.equal(s.sent[2].url, CALL.url)
  s.hear({ type: 'press', control: 'mic', session: s.sent[2].session, url: CALL.url, from: CALL.mic })
  assert.equal(JSON.stringify(t.pressed), '[{"type":"press","control":"mic","url":"https://meet.google.com/abc-defg-hij","from":"on"}]') // made in the worker's realm
  assert.deepEqual(w.badges.at(-1), '')
})

test('a deckd that does not keep its id makes it forget the pairing and ask for one', async () => {
  const w = worker()
  w.tab(1)
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  s.hear({ type: 'unpaired' })
  await settle()
  assert.equal(s.closed, true)
  assert.equal(w.store.pairing, undefined)
  assert.equal(w.badges.at(-1), 'PAIR')
})

test('paired share and focus commands are bound to the reporting call', async () => {
  const w = worker({ zeros: true })
  const focused = []
  w.ctx.chrome.tabs.update = async id => { focused.push(id); return { windowId: 24 } }
  w.ctx.chrome.windows = { update: async id => focused.push(id) }
  const t = w.tab(5)
  const s = await until(() => w.sockets[0])
  s.open()
  s.hear({ type: 'hello', nonce: 'B'.repeat(22), proof: 'FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4' })
  await until(() => s.sent[2])
  t.say({ ...CALL, share: 'off' })
  assert.equal(s.sent.at(-1).focus, true)
  assert.equal(s.sent.at(-1).share, 'off')
  const start = { type: 'press', control: 'share', url: CALL.url, from: 'off' }
  s.hear({ ...start, session: s.sent.at(-1).session, url: CALL.url + 'x' })
  s.hear({ ...start, session: s.sent.at(-1).session, from: 'on' })
  s.hear({ type: 'press', control: 'share' })
  s.hear({ type: 'press', control: 'focus', url: CALL.url + 'x' })
  assert.deepEqual(t.pressed, [])
  assert.deepEqual(focused, [])
  s.hear({ ...start, session: s.sent.at(-1).session })
  await until(() => t.pressed[0])
  assert.deepEqual({ ...t.pressed[0] }, start)
  assert.deepEqual(focused, [5, 24])
  s.hear({ type: 'press', control: 'focus', url: CALL.url, session: s.sent.at(-1).session, id: 999 })
  await settle()
  assert.deepEqual(focused, [5, 24, 5, 24])
  t.say({ ...CALL, joined: false, leave: false, share: 'on' })
  assert.equal(s.sent.at(-1).share, '')
  s.hear({ type: 'press', control: 'mic' })
  assert.equal(t.pressed.length, 1)
})

test('with no pairing it opens no connection, shows PAIR, and its install opens the pairing page', async () => {
  const w = worker({ stored: null })
  w.tab(1)
  await settle()
  assert.equal(w.sockets.length, 0)
  assert.equal(w.badges.at(-1), 'PAIR')
  w.installed()
  await settle()
  assert.deepEqual(w.opened, [BASE + 'pair.html'])
})

// deckd's side of a pairing, as internal/bridge/pair.go does it, with node's own crypto: its key pair, the code and
// the key from the worker's public key and nonce.
async function deckSide (workerPub, workerNonce) {
  const ours = await webcrypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits'])
  const pub = Buffer.from(await webcrypto.subtle.exportKey('raw', ours.publicKey)).toString('base64url')
  const theirs = await webcrypto.subtle.importKey('raw', Buffer.from(workerPub, 'base64url'), { name: 'ECDH', namedCurve: 'P-256' }, false, [])
  const z = Buffer.from(await webcrypto.subtle.deriveBits({ name: 'ECDH', public: theirs }, ours.privateKey, 256))
  const nonce = 'D'.repeat(22)
  const t = 'deckd pair|' + workerPub + '|' + pub + '|' + workerNonce + '|' + nonce
  const sum = createHmac('sha256', z).update('code|' + t).digest()
  const code = String(sum.readUInt32BE(0) % 1000000).padStart(6, '0')
  const key = createHmac('sha256', z).update('key|' + t).digest('base64url')
  return { pub, nonce, code: code.slice(0, 3) + ' ' + code.slice(3), key }
}

test('pairing on the deck: the page shows deckd\'s code, and the hold leaves both with the same key', async () => {
  const w = worker({ stored: null })
  const p = w.page()
  p.say({ type: 'start' })
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  const ask = s.sent[0]
  assert.equal(ask.type, 'pair')
  assert.equal(ask.browser, 'Google Chrome')
  assert.equal(Buffer.from(ask.pub, 'base64url').length, 65)
  const deck = await deckSide(ask.pub, ask.nonce)
  await s.hear({ type: 'pair', nonce: deck.nonce, pub: deck.pub })
  await until(() => p.heard.at(-1)?.type === 'code')
  assert.equal(p.heard.at(-1).type, 'code') // made in the worker's realm: compare its fields
  assert.equal(p.heard.at(-1).code, deck.code)
  const id = 'J'.repeat(22)
  await s.hear({ type: 'paired', id, proof: mac('deckd paired|', id, ask.nonce + '|' + deck.nonce, deck.key) })
  await until(() => w.store.pairing)
  assert.deepEqual(w.store.pairing, { id, key: deck.key })
  assert.equal(p.heard.at(-1).type, 'paired')
  assert.equal(w.badges.at(-1), '')
  assert.equal(s.closed, true)
})

test('a pairing whose proof is wrong keeps nothing; busy and refused reach the page', async () => {
  const w = worker({ stored: null })
  const p = w.page()
  p.say({ type: 'start' })
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  const deck = await deckSide(s.sent[0].pub, s.sent[0].nonce)
  await s.hear({ type: 'pair', nonce: deck.nonce, pub: deck.pub })
  await settle()
  await s.hear({ type: 'paired', id: 'J'.repeat(22), proof: mac('deckd paired|', 'J'.repeat(22), 'x|y', deck.key) })
  await settle()
  assert.equal(w.store.pairing, undefined)
  assert.equal(p.heard.at(-1).type, 'failed')
  for (const word of ['busy', 'refused']) {
    p.say({ type: 'start' })
    await settle()
    const s2 = w.sockets.at(-1)
    s2.open()
    await s2.hear({ type: word })
    await settle()
    assert.equal(p.heard.at(-1).type, word)
    assert.equal(s2.closed, true)
  }
})

test('only the extension\'s own pairing page starts a pairing, and closing it ends one', async () => {
  const w = worker({ stored: null })
  const stranger = w.page('https://meet.google.com/abc-defg-hij')
  stranger.say({ type: 'start' })
  await settle()
  assert.equal(stranger.listened(), false, 'the worker listened to a page that is not its own')
  assert.equal(w.sockets.length, 0)
  const p = w.page()
  p.say({ type: 'start' })
  await settle()
  ;(await until(() => w.sockets[0])).open()
  p.close()
  assert.equal(w.sockets[0].closed, true)
})

test('the code and key are the pairing vector\'s', async () => {
  const w = worker()
  const z = Uint8Array.from({ length: 32 }, (_, i) => i)
  const t = 'deckd pair|PUB-E|PUB-D|' + 'A'.repeat(22) + '|' + 'B'.repeat(22)
  assert.equal(await w.ctx.codeOf(z, t), '762 217')
  assert.equal(Buffer.from(await w.ctx.keyOf(z, t)).toString('base64url'), 'geOpt6iwtVTLGnx5R6YIu8EZN3yPiuW4nsQsy7wrGok')
})

test('deckd closing right after paired still leaves the page saying paired, never closed', async () => {
  const w = worker({ stored: null })
  const p = w.page()
  p.say({ type: 'start' })
  await settle()
  const s = await until(() => w.sockets[0])
  s.open()
  const deck = await deckSide(s.sent[0].pub, s.sent[0].nonce)
  await s.hear({ type: 'pair', nonce: deck.nonce, pub: deck.pub })
  await settle()
  const id = 'K'.repeat(22)
  const handled = s.hear({ type: 'paired', id, proof: mac('deckd paired|', id, s.sent[0].nonce + '|' + deck.nonce, deck.key) })
  s.close() // deckd closes as soon as it has sent paired, while the worker is still checking the proof
  await handled
  await settle()
  const words = p.heard.map(m => m.type)
  assert.deepEqual(words.filter(x => x !== 'code'), ['paired'])
  assert.deepEqual(w.store.pairing, { id, key: deck.key })
})


test('two joined tabs block dispatch, and a recycled tab cannot inherit an earlier press', async () => {
  const w = worker({ zeros: true })
  const a = w.tab(1)
  const s = await until(() => w.sockets[0])
  s.open()
  s.hear({ type: 'hello', nonce: 'B'.repeat(22), proof: 'FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4' })
  await until(() => s.sent[2])
  const request = { type: 'press', control: 'mic', url: CALL.url, from: 'on', session: s.sent.at(-1).session }
  const b = w.tab(2)
  assert.equal(s.sent.at(-1).ambiguous, true)
  s.hear(request)
  assert.deepEqual(a.pressed, [])
  assert.deepEqual(b.pressed, [])
  b.say({ ...CALL, joined: false, leave: false })
  assert.equal(s.sent.at(-1).session, request.session)
  s.hear(request)
  assert.equal(a.pressed.length, 1)
  const replacement = w.tab(1)
  assert.notEqual(s.sent.at(-1).session, request.session)
  a.say(CALL)
  s.hear(request)
  s.hear({ ...request, session: undefined })
  assert.deepEqual(replacement.pressed, [])
  s.hear({ ...request, session: s.sent.at(-1).session })
  assert.equal(replacement.pressed.length, 1)
})


test('a reloaded worker only observes a 0.4.1 content script until the page refreshes', async () => {
  const w = worker({ zeros: true })
  const old = w.tab(1, 'call')
  const s = await until(() => w.sockets[0])
  s.open()
  s.hear({ type: 'hello', nonce: 'B'.repeat(22), proof: 'FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4' })
  await until(() => s.sent[2])
  const report = s.sent.at(-1)
  assert.equal(report.reloadTab, true)
  assert.equal(report.joined, true)
  for (const control of ['mic', 'cam', 'hand', 'leave', 'focus', 'share']) {
    s.hear({ type: 'press', control, session: report.session, url: CALL.url, from: CALL[control] })
  }
  assert.deepEqual(old.pressed, [])
  const current = w.tab(1)
  const session = s.sent.at(-1).session
  assert.equal(s.sent.at(-1).reloadTab, false)
  assert.notEqual(session, report.session)
  s.hear({ type: 'press', control: 'mic', session, url: CALL.url })
  s.hear({ type: 'press', control: 'mic', session, from: 'on' })
  assert.deepEqual(current.pressed, [])
  s.hear({ type: 'press', control: 'mic', session, url: CALL.url, from: 'on' })
  assert.equal(current.pressed.length, 1)
})
