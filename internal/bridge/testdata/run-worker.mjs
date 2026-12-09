// Runs the extension's real worker.js against a deckd bridge, as one Meet tab would: node run-worker.mjs <ws url>
// <pairing key> <worker.js>. It prints each press the tab receives, and ends after the first or after 3 seconds.
import fs from 'node:fs'
import vm from 'node:vm'
import { webcrypto } from 'node:crypto'

const [url, key, workerPath] = process.argv.slice(2)
const src = fs.readFileSync(workerPath, 'utf8').replace('ws://127.0.0.1:47391/meet', url)
let onConnect
vm.runInNewContext(src, {
  chrome: { runtime: { getURL: p => 'chrome-extension://test/' + p, onConnect: { addListener: f => { onConnect = f } } } },
  WebSocket,
  fetch: async () => ({ json: async () => ({ key }) }),
  crypto: webcrypto,
  TextEncoder,
  btoa,
  atob,
  setInterval () {}
})
let onMsg
onConnect({
  name: 'call',
  sender: { tab: { id: 1 } },
  postMessage: m => { console.log('PRESSED ' + JSON.stringify(m)); setTimeout(() => process.exit(0), 50) },
  onMessage: { addListener: f => { onMsg = f } },
  onDisconnect: { addListener () {} }
})
onMsg({ type: 'state', app: 'meet', url: 'https://meet.google.com/abc-defg-hij', joined: true, mic: 'on', cam: 'off', hand: 'down', leave: true })
setTimeout(() => process.exit(0), 3000)
