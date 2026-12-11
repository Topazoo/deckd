// Checks pair.js, the pairing page, on a fake page: what it shows at each step, and that a paired browser is offered
// no second pairing. Run: node --test integrations/browser-extension/test/pair.test.mjs.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const src = fs.readFileSync(new URL('../pair.js', import.meta.url), 'utf8')

// open runs pair.js on a fake page. It returns what the page sent the worker, a way to answer as the worker does,
// the page's elements, and a way to change the extension's storage.
function open () {
  const el = id => ({ id, textContent: '', hidden: id === 'code' || id === 'how', disabled: false, click: null,
    addEventListener (kind, f) { if (kind === 'click') this.click = f } })
  const els = { status: el('status'), code: el('code'), how: el('how'), start: el('start') }
  const sent = []
  let answer = null
  let storage = null
  const port = {
    postMessage: m => sent.push(m),
    onMessage: { addListener: f => { answer = f } }
  }
  const ctx = {
    document: { getElementById: id => els[id] },
    chrome: {
      runtime: { connect: ({ name }) => { assert.equal(name, 'pair'); return port } },
      storage: { onChanged: { addListener: f => { storage = f } } }
    }
  }
  vm.createContext(ctx)
  vm.runInContext(src, ctx)
  return { sent, els, worker: m => answer(m), stored: (changes, area) => storage(changes, area) }
}

test('a browser not paired: the page asks, shows the code, then says paired and offers nothing more', () => {
  const p = open()
  assert.deepEqual(p.sent.map(m => m.type), ['status'])
  p.worker({ type: 'status', paired: false })
  assert.match(p.els.status.textContent, /not paired/)
  assert.equal(p.els.start.hidden, false)
  assert.equal(p.els.start.disabled, false)

  p.els.start.click()
  assert.deepEqual(p.sent.map(m => m.type), ['status', 'start'])
  p.worker({ type: 'code', code: '123 456' })
  assert.equal(p.els.code.textContent, '123 456')
  assert.equal(p.els.code.hidden, false)
  assert.equal(p.els.how.hidden, false)
  assert.equal(p.els.start.disabled, true, 'no second pairing while deckd waits for the hold')

  p.worker({ type: 'paired' })
  assert.match(p.els.status.textContent, /^Paired\./)
  assert.equal(p.els.code.hidden, true)
  assert.equal(p.els.start.hidden, true, 'a paired browser is offered no second pairing: the deck would ask for another hold')
})

test('a browser already paired gets no button; one that fails or is refused can try again', () => {
  const p = open()
  p.worker({ type: 'status', paired: true })
  assert.match(p.els.status.textContent, /is paired/)
  assert.equal(p.els.start.hidden, true)
  for (const why of ['busy', 'refused', 'closed', 'failed']) {
    const q = open()
    q.worker({ type: 'status', paired: false })
    q.els.start.click()
    q.worker({ type: why })
    assert.equal(q.els.start.hidden, false, why)
    assert.equal(q.els.start.disabled, false, why)
    assert.equal(q.els.code.hidden, true, why)
  }
})

test('a page left open asks again when the pairing changes, as in a second tab of it', () => {
  const p = open()
  p.worker({ type: 'status', paired: false })
  p.stored({ other: {} }, 'local')
  p.stored({ pairing: {} }, 'sync')
  assert.deepEqual(p.sent.map(m => m.type), ['status'], 'only a change to the pairing in local storage')
  p.stored({ pairing: { newValue: {} } }, 'local')
  assert.deepEqual(p.sent.map(m => m.type), ['status', 'status'])
  p.worker({ type: 'status', paired: true })
  assert.equal(p.els.start.hidden, true)
})
