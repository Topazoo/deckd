// deckd calls: the service worker. It keeps one WebSocket to deckd on this Mac (127.0.0.1 only) while a Meet or
// Teams tab is open, and relays between it and those tabs' content scripts: their reports go to deckd, deckd's
// presses go to the tab in the call. deckd accepts this connection only from this extension's id, which the key in
// manifest.json fixes.
//
// Any program can listen on the port, so the two pair first (internal/bridge/pair.go): this worker sends a fresh
// nonce, deckd answers with its own and an HMAC proof that it holds the pairing key, and only then does the worker
// prove the same, report the call, and take presses. The key is pairing.json, which deckd install writes beside these
// files; web pages cannot read it (it is not a web-accessible resource).

const DECKD = 'ws://127.0.0.1:47391/meet'
const CONTROLS = ['mic', 'cam', 'hand', 'leave']
const NONCE = /^[A-Za-z0-9_-]{22}$/

let ws = null // its .paired is set once deckd has proved the key
const tabs = new Map() // tab id -> { port, state, at }
let keyRead = null // the pairing key, once read

const text = s => new TextEncoder().encode(s)

function b64 (buf) {
  let s = ''
  for (const c of new Uint8Array(buf)) s += String.fromCharCode(c)
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

function unb64 (s) {
  if (typeof s !== 'string' || !/^[A-Za-z0-9_-]+$/.test(s)) throw new Error('not base64url')
  return Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0))
}

// pairingKey reads pairing.json once. A failed read is tried again at the next connection.
function pairingKey () {
  if (!keyRead) {
    keyRead = fetch(chrome.runtime.getURL('pairing.json'))
      .then(r => r.json())
      .then(j => {
        const raw = unb64(j && j.key)
        if (raw.length !== 32) throw new Error('no 32-byte key')
        return crypto.subtle.importKey('raw', raw, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign', 'verify'])
      })
    keyRead.catch(() => { keyRead = null })
  }
  return keyRead
}

function connect () {
  if (ws || tabs.size === 0) return
  let s
  try {
    s = new WebSocket(DECKD)
  } catch (e) {
    return
  }
  ws = s
  const mine = b64(crypto.getRandomValues(new Uint8Array(16)))
  let step = 'hello' // then 'checking', then 'paired'
  s.onopen = () => s.send(JSON.stringify({ type: 'hello', nonce: mine }))
  s.onmessage = ev => {
    let m
    try { m = JSON.parse(ev.data) } catch (e) { return }
    if (step === 'paired') {
      if (!m || m.type !== 'press' || !CONTROLS.includes(m.control)) return
      const t = tabs.get(pick())
      if (t) t.port.postMessage({ type: 'press', control: m.control })
      return
    }
    if (step !== 'hello' || !m || m.type !== 'hello' || !NONCE.test(m.nonce) || typeof m.proof !== 'string') {
      s.close() // anything before deckd's proof ends the connection
      return
    }
    step = 'checking'
    pairingKey()
      .then(async key => {
        if (!await crypto.subtle.verify('HMAC', key, unb64(m.proof), text('deckd server|' + mine + '|' + m.nonce))) {
          throw new Error('deckd did not prove the key')
        }
        const proof = b64(await crypto.subtle.sign('HMAC', key, text('deckd extension|' + m.nonce + '|' + mine)))
        if (ws !== s || s.readyState !== WebSocket.OPEN) return
        s.send(JSON.stringify({ type: 'auth', proof }))
        step = 'paired'
        s.paired = true
        report()
      })
      .catch(() => {
        keyRead = null // read the file again next time: deckd install may have written a new key
        s.close()
      })
  }
  s.onclose = () => { if (ws === s) ws = null }
  s.onerror = () => {}
}

// pick is the tab deckd sees: the latest to report among tabs in a call, else the latest to report.
function pick () {
  let best = null
  let bestAt = -1
  let joined = false
  for (const [id, t] of tabs) {
    const j = !!(t.state && t.state.joined)
    if ((j && !joined) || (j === joined && t.at > bestAt)) {
      best = id
      bestAt = t.at
      joined = j
    }
  }
  return best
}

function report () {
  const id = pick()
  const t = id === null ? null : tabs.get(id)
  const msg = t && t.state
    ? { type: 'state', ...t.state }
    : { type: 'state', app: '', url: '', joined: false, mic: '', cam: '', hand: '', leave: false }
  if (ws && ws.paired && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg))
}

const one = (v, ok) => (ok.includes(v) ? v : '')

function clean (m) {
  return {
    app: one(m.app, ['meet', 'teams']),
    url: typeof m.url === 'string' ? m.url.slice(0, 300) : '',
    joined: m.joined === true,
    mic: one(m.mic, ['on', 'off']),
    cam: one(m.cam, ['on', 'off']),
    hand: one(m.hand, ['up', 'down']),
    leave: m.leave === true
  }
}

chrome.runtime.onConnect.addListener(port => {
  if (port.name !== 'call' || !port.sender || !port.sender.tab) return
  const id = port.sender.tab.id
  tabs.set(id, { port, state: null, at: Date.now() })
  connect()
  port.onMessage.addListener(m => {
    if (!m || m.type !== 'state') return
    tabs.set(id, { port, state: clean(m), at: Date.now() })
    connect()
    report()
  })
  port.onDisconnect.addListener(() => {
    tabs.delete(id)
    report()
    if (tabs.size === 0 && ws) ws.close()
  })
})

// While a call tab is open: connect if deckd was not running, and report every 10 seconds. deckd drops reports older
// than 25 seconds, and the traffic keeps this worker awake.
setInterval(() => {
  connect()
  report()
}, 10000)
