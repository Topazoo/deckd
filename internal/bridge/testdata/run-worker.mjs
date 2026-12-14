// Runs the extension's real worker.js against a deckd bridge, as one Meet tab would:
//
//	node run-worker.mjs <ws url> <worker.js> stored <id> <key>   with a pairing this browser keeps
//	node run-worker.mjs <ws url> <worker.js> pair                 pairs on the deck first, from the pairing page
//
// It prints CODE <code> when the pairing page shows one, PAIRED once paired, and each press the tab receives; it
// ends after the first press or after 8 seconds.
import fs from 'node:fs'
import vm from 'node:vm'
import { webcrypto } from 'node:crypto'

const [url, workerPath, mode, id, key] = process.argv.slice(2)
const src = fs.readFileSync(workerPath, 'utf8').replace('ws://127.0.0.1:47391/meet', url)
const store = mode === 'stored' ? { pairing: { id, key } } : {}
const base = 'chrome-extension://test/'
let onConnect
const ctx = {
  chrome: {
    runtime: { getURL: p => base + p, onConnect: { addListener: f => { onConnect = f } } },
    storage: {
      local: {
        get: async k => (k in store ? { [k]: store[k] } : {}),
        set: async o => { Object.assign(store, o) },
        remove: async k => { delete store[k] }
      }
    }
  },
  navigator: { userAgentData: { brands: [{ brand: 'Test Browser' }] } },
  WebSocket,
  crypto: webcrypto,
  console: { warn: (...a) => process.stderr.write(a.join(' ') + '\n') },
  TextEncoder,
  btoa,
  atob,
  setInterval () {}
}
ctx.self = ctx
vm.runInNewContext(src, ctx)

function callTab () {
  let onMsg
  onConnect({
    name: 'call-v5',
    sender: { tab: { id: 1 } },
    postMessage: m => { console.log('PRESSED ' + JSON.stringify(m)); setTimeout(() => process.exit(0), 50) },
    onMessage: { addListener: f => { onMsg = f } },
    onDisconnect: { addListener () {} }
  })
  onMsg({ type: 'state', app: 'meet', url: 'https://meet.google.com/abc-defg-hij', joined: true, mic: 'on', cam: 'off', hand: 'down', leave: true })
}

if (mode === 'pair') {
  let onMsg
  onConnect({
    name: 'pair',
    sender: { url: base + 'pair.html' },
    postMessage: m => {
      if (m.type === 'code') console.log('CODE ' + m.code)
      if (m.type === 'paired') { console.log('PAIRED'); callTab() }
      if (m.type !== 'code' && m.type !== 'paired') console.log('PAGE ' + m.type)
    },
    onMessage: { addListener: f => { onMsg = f } },
    onDisconnect: { addListener () {} }
  })
  onMsg({ type: 'start' })
} else {
  callTab()
}
setTimeout(() => process.exit(0), 8000)
