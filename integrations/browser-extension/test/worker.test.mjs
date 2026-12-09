// Checks worker.js's pairing with deckd: it says nothing about a call to, and takes no press from, a program on port
// 47391 that has not proved it holds the pairing key. Run: node --test integrations/browser-extension/test/*.test.mjs.
// The proofs are checked against the vector internal/bridge/pair_test.go checks, worked out with Python's hmac.
import assert from 'node:assert/strict'
import { createHmac, webcrypto } from 'node:crypto'
import fs from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const src = fs.readFileSync(new URL('../worker.js', import.meta.url), 'utf8')
const KEY = 'AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8' // the bytes 0 to 31
const mac = (says, a, b) => createHmac('sha256', Buffer.from(KEY, 'base64url')).update(says + a + '|' + b).digest('base64url')
const CALL = { app: 'meet', url: 'https://meet.google.com/abc-defg-hij', joined: true, mic: 'on', cam: 'off', hand: 'down', leave: true }
const settle = () => new Promise(resolve => setTimeout(resolve, 30))

// worker runs worker.js in a fake browser. Each WebSocket it opens is kept, so the test can play deckd; key is what
// pairing.json holds (null: no such file); zeros makes its random nonces all zero bytes.
function worker ({ key = KEY, zeros = false } = {}) {
  const sockets = []
  class FakeSocket {
    constructor (url) { this.url = url; this.sent = []; this.readyState = 0; this.closed = false; sockets.push(this) }
    send (s) { this.sent.push(JSON.parse(s)) }
    close () { if (this.closed) return; this.closed = true; this.readyState = 3; if (this.onclose) this.onclose() }
    open () { this.readyState = 1; this.onopen() }
    hear (m) { this.onmessage({ data: JSON.stringify(m) }) }
  }
  FakeSocket.OPEN = 1
  let onConnect
  vm.runInNewContext(src, {
    chrome: {
      runtime: {
        getURL: p => 'chrome-extension://mfmmeepamehpdbhebaonjpgcnfgmabmf/' + p,
        onConnect: { addListener: f => { onConnect = f } }
      }
    },
    WebSocket: FakeSocket,
    fetch: async url => {
      if (!url.endsWith('/pairing.json') || key === null) throw new Error('not found')
      return { json: async () => ({ key }) }
    },
    crypto: { subtle: webcrypto.subtle, getRandomValues: a => (zeros ? a.fill(0) : webcrypto.getRandomValues(a)) },
    TextEncoder,
    btoa,
    atob,
    setInterval () {}
  })
  // tab is a call tab's content script: it connects, then reports the call.
  function tab (id) {
    const pressed = []
    let onMsg
    onConnect({
      name: 'call',
      sender: { tab: { id } },
      postMessage: m => pressed.push(m),
      onMessage: { addListener: f => { onMsg = f } },
      onDisconnect: { addListener () {} }
    })
    const say = state => onMsg({ type: 'state', ...state })
    say(CALL)
    return { pressed, say }
  }
  return { sockets, tab }
}

test('says hello and nothing else until deckd proves the key', async () => {
  const w = worker()
  const t = w.tab(1)
  const s = w.sockets[0]
  s.open()
  assert.equal(s.sent.length, 1)
  assert.equal(s.sent[0].type, 'hello')
  assert.match(s.sent[0].nonce, /^[A-Za-z0-9_-]{22}$/)
  t.say(CALL)
  s.hear({ type: 'press', control: 'mic' }) // a program that does not pair
  await settle()
  assert.equal(s.closed, true)
  assert.deepEqual(t.pressed, [])
  assert.equal(s.sent.length, 1, 'it said more than hello')
})

test('drops a deckd whose proof is not the key', async () => {
  const w = worker()
  const t = w.tab(1)
  const s = w.sockets[0]
  s.open()
  const theirs = 'B'.repeat(22)
  s.hear({ type: 'hello', nonce: theirs, proof: mac('deckd server|', 'X'.repeat(22), theirs) }) // a proof for another nonce
  await settle()
  assert.equal(s.closed, true)
  assert.equal(s.sent.length, 1, 'it answered a wrong proof')
  t.say(CALL) // connects again
  const s2 = w.sockets[1]
  s2.open()
  s2.hear({ type: 'hello', nonce: theirs, proof: 'not base64 at all!' })
  await settle()
  assert.equal(s2.closed, true)
  assert.equal(s2.sent.length, 1)
  assert.deepEqual(t.pressed, [])
})

test('with the shared vector it pairs, then reports and takes presses', async () => {
  const w = worker({ zeros: true })
  const t = w.tab(1)
  const s = w.sockets[0]
  s.open()
  assert.equal(s.sent[0].nonce, 'A'.repeat(22))
  s.hear({ type: 'hello', nonce: 'B'.repeat(22), proof: 'FhvKFHdTsP_N6UkqhOuaM09Ld0jR6E9RL7-0b6yD-C4' })
  await settle()
  assert.equal(s.closed, false)
  assert.deepEqual(s.sent[1], { type: 'auth', proof: 'HcUNxV3KQ1b9fCKeE_xsemsZAfOMoCk96HpVDE5uBKc' })
  assert.equal(s.sent[2].type, 'state')
  assert.equal(s.sent[2].url, CALL.url)
  s.hear({ type: 'press', control: 'mic' })
  assert.equal(JSON.stringify(t.pressed), '[{"type":"press","control":"mic"}]') // made in the worker's realm
})

test('without its key file it pairs with nothing', async () => {
  const w = worker({ key: null })
  const t = w.tab(1)
  const s = w.sockets[0]
  s.open()
  const theirs = 'B'.repeat(22)
  s.hear({ type: 'hello', nonce: theirs, proof: mac('deckd server|', s.sent[0].nonce, theirs) })
  await settle()
  assert.equal(s.closed, true)
  assert.equal(s.sent.length, 1)
  assert.deepEqual(t.pressed, [])
})
