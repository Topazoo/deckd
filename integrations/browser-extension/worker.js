// deckd calls: the service worker. It keeps one WebSocket to deckd on this Mac (127.0.0.1 only) while a Meet or
// Teams tab is open, and relays between it and those tabs' content scripts: their reports go to deckd, deckd's
// presses go to the tab in the call. deckd accepts this connection only from this extension's id, which the key in
// manifest.json fixes.

const DECKD = 'ws://127.0.0.1:47391/meet'
const CONTROLS = ['mic', 'cam', 'hand', 'leave']

let ws = null
const tabs = new Map() // tab id -> { port, state, at }

function connect () {
  if (ws || tabs.size === 0) return
  try {
    ws = new WebSocket(DECKD)
  } catch (e) {
    ws = null
    return
  }
  ws.onopen = report
  ws.onmessage = ev => {
    let m
    try { m = JSON.parse(ev.data) } catch (e) { return }
    if (!m || m.type !== 'press' || !CONTROLS.includes(m.control)) return
    const t = tabs.get(pick())
    if (t) t.port.postMessage({ type: 'press', control: m.control })
  }
  ws.onclose = () => { ws = null }
  ws.onerror = () => {}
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
  if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(msg))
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
