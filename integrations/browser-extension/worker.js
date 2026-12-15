// deckd calls: the service worker. It keeps one WebSocket to deckd on this Mac (127.0.0.1 only) while a Meet or
// Teams tab is open, and relays between it and those tabs' content scripts: their reports go to deckd, deckd's
// presses go to the tab in the call. deckd accepts this connection only from this extension's id.
//
// Any program can listen on the port, so the two share a key, and each proves it holds the key before the other says
// anything (internal/bridge/pair.go): this worker sends a fresh nonce and its pairing's id, deckd answers with its own
// nonce and an HMAC proof, and only then does the worker prove the same, report the call, and take presses.
//
// The key comes from pairing on the deck, once per browser: the pairing page (pair.html) asks, this worker and deckd
// trade P-256 public keys, and both show the same six digits, the page here and a key on the deck. A hold on that key
// keeps the key on both sides; the worker keeps it in this browser's extension storage, which web pages cannot read.

const DECKD = 'ws://127.0.0.1:47391/meet'
const CONTROLS = ['mic', 'cam', 'hand', 'share', 'leave', 'focus']
const NONCE = /^[A-Za-z0-9_-]{22}$/
const ID = /^[A-Za-z0-9_-]{22}$/

let ws = null // the connection that carries the call; its .paired is set once deckd has proved the key
const tabs = new Map() // tab id -> { port, state, at, session }
let nextSession = 0 // local to this worker, never a meeting URL or browser tab ID
let pairingRead = null // the pairing ({ id, key }) this browser keeps, once read; null when it has none
let pairer = null // the pairing under way: { socket, page }

const text = s => new TextEncoder().encode(s)
const warn = (...a) => console.warn('deckd calls:', ...a) // which step failed, never a key or a proof

function b64 (buf) {
  let s = ''
  for (const c of new Uint8Array(buf)) s += String.fromCharCode(c)
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

function unb64 (s) {
  if (typeof s !== 'string' || !/^[A-Za-z0-9_-]+$/.test(s)) throw new Error('not base64url')
  return Uint8Array.from(atob(s.replace(/-/g, '+').replace(/_/g, '/')), c => c.charCodeAt(0))
}

const hmacKey = raw => crypto.subtle.importKey('raw', raw, { name: 'HMAC', hash: 'SHA-256' }, false, ['sign', 'verify'])

// pairing is the pairing this browser keeps, { id, key } with the key ready for HMAC, or null.
function pairing () {
  if (!pairingRead) {
    pairingRead = chrome.storage.local.get('pairing').then(async got => {
      const p = got && got.pairing
      if (!p || !ID.test(p.id)) return null
      const raw = unb64(p.key)
      if (raw.length !== 32) return null
      return { id: p.id, key: await hmacKey(raw) }
    }).catch(e => {
      warn('could not read the pairing:', e && e.message)
      return null
    })
  }
  return pairingRead
}

// forget drops this browser's pairing: deckd no longer keeps it.
async function forget () {
  pairingRead = Promise.resolve(null)
  await chrome.storage.local.remove('pairing')
  badge(false)
}

function badge (paired) {
  if (chrome.action) chrome.action.setBadgeText({ text: paired ? '' : 'PAIR' })
}

function connect () {
  if (ws || tabs.size === 0) return
  pairing().then(p => {
    badge(!!p)
    if (!p || ws || tabs.size === 0) return
    hello(p)
  })
}

// hello connects with this browser's pairing and proves it.
function hello (p) {
  let s
  try {
    s = new WebSocket(DECKD)
  } catch (e) {
    return
  }
  ws = s
  const mine = b64(crypto.getRandomValues(new Uint8Array(16)))
  let step = 'hello' // then 'checking', then 'paired'
  s.onopen = () => s.send(JSON.stringify({ type: 'hello', nonce: mine, id: p.id }))
  s.onmessage = ev => {
    let m
    try { m = JSON.parse(ev.data) } catch (e) { return }
    if (step === 'paired') {
      if (ws !== s || !m || m.type !== 'press' || !CONTROLS.includes(m.control)) return
      const id = pick()
      const t = tabs.get(id)
      if (!t || !t.state || t.legacy || t.session !== m.session || !t.state.url || t.state.url !== m.url) return
      if (m.control === 'focus') {
        if (m.url && t.state.focus) focusTab(id)
        return
      }
      if (!t.state.joined) return
      if (m.control === 'leave' ? !t.state.leave : (!m.from || t.state[m.control] !== m.from)) return
      if (m.control === 'share' && (!m.url || !m.from)) return
      const msg = { type: 'press', control: m.control }
      if (m.url) msg.url = t.state.url
      if (m.from) msg.from = t.state[m.control]
      if (m.control === 'share' && m.from === 'off' && t.state.focus) {
        // The picker may need a real user gesture in the foreground. Give
        // the user the right window even if the site declines the click.
        focusTab(id).then(ok => {
          const current = tabs.get(id)
          if (ok && ws === s && pick() === id && current?.port === t.port && current.session === m.session && current.state?.joined &&
              current.state.url === msg.url && current.state.share === msg.from) current.port.postMessage(msg)
        })
        return
      }
      t.port.postMessage(msg)
      return
    }
    if (step === 'hello' && m && m.type === 'unpaired') {
      warn('deckd does not keep this browser\'s pairing: pair it again (the toolbar button)')
      forget()
      s.close()
      return
    }
    if (step !== 'hello' || !m || m.type !== 'hello' || !NONCE.test(m.nonce) || typeof m.proof !== 'string') {
      warn('deckd answered something other than its proof:', m && m.type)
      s.close() // anything before deckd's proof ends the connection
      return
    }
    step = 'checking'
    Promise.resolve()
      .then(async () => {
        if (!await crypto.subtle.verify('HMAC', p.key, unb64(m.proof), text('deckd server|' + mine + '|' + m.nonce))) {
          throw new Error('deckd did not prove the key')
        }
        const proof = b64(await crypto.subtle.sign('HMAC', p.key, text('deckd extension|' + m.nonce + '|' + mine)))
        if (ws !== s || s.readyState !== WebSocket.OPEN) return
        s.send(JSON.stringify({ type: 'auth', proof }))
        step = 'paired'
        s.paired = true
        report()
      })
      .catch(e => {
        warn('pairing check failed:', e && e.message)
        s.close()
      })
  }
  s.onclose = () => { if (ws === s) ws = null }
  s.onerror = () => {}
}

// browserName is what this browser calls itself, for deckd's key and deckd doctor.
function browserName () {
  const brands = (self.navigator && navigator.userAgentData && navigator.userAgentData.brands) || []
  const b = brands.map(x => x.brand).find(n => typeof n === 'string' && !/not.?a.?brand|chromium/i.test(n))
  return (b || 'Chromium').slice(0, 32)
}

// codeOf is the six digits both sides show while pairing: "123 456"; keyOf the key both keep (package pairing).
async function codeOf (z, transcript) {
  const sum = new Uint8Array(await crypto.subtle.sign('HMAC', await hmacKey(z), text('code|' + transcript)))
  const n = ((sum[0] << 24) | (sum[1] << 16) | (sum[2] << 8) | sum[3]) >>> 0
  const s = String(n % 1000000).padStart(6, '0')
  return s.slice(0, 3) + ' ' + s.slice(3)
}

async function keyOf (z, transcript) {
  return new Uint8Array(await crypto.subtle.sign('HMAC', await hmacKey(z), text('key|' + transcript)))
}

// pair asks deckd to pair this browser, for the pairing page on port page: it shows the code there, and keeps the key
// once deckd says the deck's hold paired it. The page closing ends the pairing.
async function pair (page) {
  if (pairer) pairer.socket.close()
  const say = m => { try { page.postMessage(m) } catch (e) {} }
  let ours, pub
  try {
    ours = await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits'])
    pub = b64(await crypto.subtle.exportKey('raw', ours.publicKey))
  } catch (e) {
    warn('could not make a pairing key:', e && e.message)
    say({ type: 'failed' })
    return
  }
  let s
  try {
    s = new WebSocket(DECKD)
  } catch (e) {
    say({ type: 'closed' })
    return
  }
  const me = { socket: s, page }
  pairer = me
  const mine = b64(crypto.getRandomValues(new Uint8Array(16)))
  let key = null
  let theirNonce = ''
  let done = false
  s.onopen = () => s.send(JSON.stringify({ type: 'pair', nonce: mine, pub, browser: browserName() }))
  s.onmessage = async ev => {
    let m
    try { m = JSON.parse(ev.data) } catch (e) { return }
    if (!m) return
    try {
      if (m.type === 'pair' && !key && NONCE.test(m.nonce)) {
        const theirs = await crypto.subtle.importKey('raw', unb64(m.pub), { name: 'ECDH', namedCurve: 'P-256' }, false, [])
        const z = new Uint8Array(await crypto.subtle.deriveBits({ name: 'ECDH', public: theirs }, ours.privateKey, 256))
        const t = 'deckd pair|' + pub + '|' + m.pub + '|' + mine + '|' + m.nonce
        key = await keyOf(z, t)
        theirNonce = m.nonce
        say({ type: 'code', code: await codeOf(z, t) })
      } else if (m.type === 'paired' && key && ID.test(m.id)) {
        done = true // the page gets its last word below, even if deckd closes the socket while this runs
        const k = await hmacKey(key)
        if (!await crypto.subtle.verify('HMAC', k, unb64(m.proof), text('deckd paired|' + m.id + '|' + mine + '|' + theirNonce))) {
          throw new Error('deckd did not prove the new key')
        }
        await chrome.storage.local.set({ pairing: { id: m.id, key: b64(key) } })
        pairingRead = Promise.resolve({ id: m.id, key: k })
        done = true
        badge(true)
        say({ type: 'paired' })
        s.close()
        connect()
      } else if (m.type === 'busy' || m.type === 'refused') {
        done = true
        say({ type: m.type })
        s.close()
      }
    } catch (e) {
      warn('pairing failed:', e && e.message)
      done = true
      say({ type: 'failed' })
      s.close()
    }
  }
  s.onclose = () => {
    if (pairer === me) pairer = null
    if (!done) say({ type: 'closed' })
  }
  s.onerror = () => {}
}

// Focus only a tab that connected this call script. Its id comes from the
// browser, never from a page or from a message on the local socket.
async function focusTab (id) {
  try {
    const tab = await chrome.tabs.update(id, { active: true })
    await chrome.windows.update(tab.windowId, { focused: true })
    return true
  } catch (e) {
    warn('the call tab could not be focused')
    return false
  }
}

// Never route a press by heartbeat order among joined tabs. Browser tab IDs are non-negative.
function pick () {
  let best = null
  let bestAt = -1
  let joined = false
  for (const [id, t] of tabs) {
    if (!t.state || !t.state.url || Date.now() - t.at > 25000) continue
    const j = !!(t.state && t.state.joined)
    if (j && joined) return -1
    if (j || (!joined && t.at > bestAt)) {
      best = id
      bestAt = t.at
      joined = j
    }
  }
  return best
}

function report () {
  const id = pick()
  const t = tabs.get(id)
  let msg = { type: 'state', protocol: 5, app: '', url: '', joined: false, mic: '', cam: '', hand: '', leave: false }
  if (id === -1) msg.ambiguous = true
  else if (t?.state) msg = { type: 'state', protocol: 5, session: t.session, ...t.state, reloadTab: t.legacy }
  else msg.reloadTab = [...tabs.values()].some(v => v.legacy)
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
    share: m.joined === true ? one(m.share, ['on', 'off']) : '',
    focus: !!(chrome.tabs?.update && chrome.windows?.update),
    leave: m.leave === true
  }
}

// pairPage is whether a port comes from this extension's own pairing page.
function pairPage (port) {
  const from = port.sender && port.sender.url
  return port.name === 'pair' && typeof from === 'string' && from.startsWith(chrome.runtime.getURL('pair.html'))
}

chrome.runtime.onConnect.addListener(port => {
  if (pairPage(port)) {
    port.onMessage.addListener(m => {
      if (m && m.type === 'start') pair(port)
      if (m && m.type === 'status') pairing().then(p => port.postMessage({ type: 'status', paired: !!p }))
    })
    port.onDisconnect.addListener(() => {
      if (pairer && pairer.page === port) pairer.socket.close() // the page closed: the deck's key goes
    })
    return
  }
  if (!['call', 'call-v5'].includes(port.name) || !port.sender || !port.sender.tab) return
  const legacy = port.name !== 'call-v5'
  const id = port.sender.tab.id
  tabs.set(id, { port, legacy, state: null, at: Date.now() })
  connect()
  port.onMessage.addListener(m => {
    const prev = tabs.get(id)
    if (!m || m.type !== 'state' || prev?.port !== port) return
    const state = clean(m)
    const at = Date.now()
    const same = prev.state && prev.state.app === state.app && prev.state.url === state.url &&
      prev.state.joined === state.joined && at - prev.at <= 25000
    const session = same ? prev.session : String(++nextSession)
    tabs.set(id, { port, legacy, state, at, session })
    connect()
    report()
  })
  port.onDisconnect.addListener(() => {
    if (tabs.get(id)?.port !== port) return
    tabs.delete(id)
    report()
    if (tabs.size === 0 && ws) ws.close()
  })
})

// A new or updated copy with no pairing opens its pairing page once; the toolbar button opens it any time.
if (chrome.runtime.onInstalled) {
  chrome.runtime.onInstalled.addListener(() => {
    pairing().then(p => {
      badge(!!p)
      if (!p) chrome.tabs.create({ url: chrome.runtime.getURL('pair.html') })
    })
  })
}
if (chrome.action && chrome.action.onClicked) {
  chrome.action.onClicked.addListener(() => chrome.tabs.create({ url: chrome.runtime.getURL('pair.html') }))
}

// While a call tab is open: connect if deckd was not running, and report every 10 seconds. deckd drops reports older
// than 25 seconds, and the traffic keeps this worker awake.
setInterval(() => {
  connect()
  report()
}, 10000)
