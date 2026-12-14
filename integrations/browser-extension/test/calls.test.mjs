// Checks calls.js against fake Meet and Teams pages: what it reads and what it presses. Run: node --test
// integrations/browser-extension/test/calls.test.mjs. The fake pages hold only what calls.js looks at; they say
// nothing about whether Meet or Teams still use these ids, which only a real call shows.
import assert from 'node:assert/strict'
import fs from 'node:fs'
import { test } from 'node:test'
import vm from 'node:vm'

const src = fs.readFileSync(new URL('../calls.js', import.meta.url), 'utf8')

// page runs calls.js on a fake page with the given buttons. A button: sel (the selectors that find it), attrs,
// dataset, and onClick.
function page (host, path, buttons) {
  const els = buttons.map(b => ({
    sel: b.sel || [],
    attrs: { ...b.attrs },
    dataset: b.dataset || {},
    hidden: !!b.hidden,
    clicks: 0,
    getAttribute (k) { return this.attrs[k] ?? null },
    click () { this.clicks++; if (b.onClick) b.onClick(els) }
  }))
  const shown = () => els.filter(e => !e.hidden)
  const document = {
    documentElement: {},
    querySelector: s => shown().find(e => e.sel.includes(s)) || null,
    querySelectorAll: () => shown().filter(e => e.attrs['aria-label'] != null)
  }
  const sent = []
  const port = {
    postMessage: m => sent.push(m),
    onMessage: { addListener: f => { port.press = (control, extra) => f({ type: 'press', control, ...extra }) } },
    onDisconnect: { addListener () {} }
  }
  const ctx = {
    location: { hostname: host, pathname: path, origin: 'https://' + host },
    document,
    chrome: { runtime: { connect: () => port } },
    MutationObserver: class { observe () {} },
    setInterval () {},
    setTimeout: f => f()
  }
  vm.createContext(ctx)
  vm.runInContext(src, ctx)
  return { sent, port, els, last: () => sent.at(-1) }
}

const meetCall = () => [
  { sel: ['[jsname="hw0c9"]'], attrs: { 'aria-label': 'Turn on microphone' }, dataset: { isMuted: 'true' } },
  { sel: ['[jsname="psRWwc"]'], attrs: { 'aria-label': 'Turn off camera' }, dataset: { isMuted: 'false' } },
  { sel: ['button[jsname="FpSaz"]'], attrs: { 'aria-label': 'Raise hand', 'aria-pressed': 'false' } },
  { sel: ['[jsname="CQylAd"]'], attrs: { 'aria-label': 'Leave call' } }
]

test('Meet: reads the call from its button ids and mute attributes', () => {
  const p = page('meet.google.com', '/abc-defg-hij', meetCall())
  assert.deepEqual({ ...p.last() }, {
    type: 'state', app: 'meet', url: 'https://meet.google.com/abc-defg-hij', joined: true, mic: 'off', cam: 'on', hand: 'down', leave: true
  })
})

test('Meet: a press clicks that button and nothing else; an unknown control is ignored', () => {
  const p = page('meet.google.com', '/abc-defg-hij', meetCall())
  p.port.press('mic')
  p.port.press('hand')
  p.port.press('quit')
  assert.deepEqual(p.els.map(e => e.clicks), [1, 0, 1, 0])
})

test('Meet: the attribute wins over a stale label', () => {
  const b = meetCall()
  b[0].attrs['aria-label'] = 'Turn off microphone' // label says on, attribute says muted
  const p = page('meet.google.com', '/abc-defg-hij', b)
  assert.equal(p.last().mic, 'off')
})

test('Meet: falls back to labels when the ids change', () => {
  const p = page('meet.google.com', '/abc-defg-hij', [
    { attrs: { 'aria-label': 'Turn off microphone (⌘ + d)' } },
    { attrs: { 'aria-label': 'Turn on camera (⌘ + e)' } },
    { attrs: { 'aria-label': 'Lower hand (ctrl + ⌘ + h)' } },
    { attrs: { 'aria-label': 'Leave call' } }
  ])
  const s = p.last()
  assert.equal(s.joined, true)
  assert.equal(s.mic, 'on')
  assert.equal(s.cam, 'off')
  assert.equal(s.hand, 'up')
})

test('Meet: the landing page and the waiting room are no call', () => {
  let p = page('meet.google.com', '/landing', [{ sel: ['[jsname="CQylAd"]'], attrs: { 'aria-label': 'Leave call' } }])
  assert.equal(p.last().url, '')
  assert.equal(p.last().joined, false)
  p = page('meet.google.com', '/abc-defg-hij', [
    { sel: ['[jsname="hw0c9"]'], attrs: { 'aria-label': 'Turn off microphone' }, dataset: { isMuted: 'false' } }
  ])
  assert.equal(p.last().joined, false)
  assert.equal(p.last().url, 'https://meet.google.com/abc-defg-hij')
})

test('Meet: leave picks "just leave the call" when Meet asks, never "end for everyone"', () => {
  const b = meetCall()
  b.push({ sel: ['[data-mdc-dialog-action="Pd96ce"]'], attrs: {}, hidden: true })
  b.push({ sel: ['[data-mdc-dialog-action="end"]'], attrs: { 'aria-label': 'End the call for everyone' }, hidden: true })
  b[3].onClick = els => { els[4].hidden = false; els[5].hidden = false } // Meet asks
  const p = page('meet.google.com', '/abc-defg-hij', b)
  p.port.press('leave')
  assert.equal(p.els[3].clicks, 1)
  assert.equal(p.els[4].clicks, 1)
  assert.equal(p.els[5].clicks, 0)
})

test('Teams: reads the call; the hang-up button means joined', () => {
  const p = page('teams.microsoft.com', '/v2/', [
    { sel: ['#microphone-button'], attrs: { 'aria-label': 'Unmute mic (⇧ ⌘ M)' } },
    { sel: ['#video-button'], attrs: { 'aria-label': 'Turn camera off (⇧ ⌘ O)' } },
    { sel: ['#hangup-button'], attrs: { 'aria-label': 'Leave (⇧ ⌘ H)' } }
  ])
  const s = p.last()
  assert.equal(s.app, 'teams')
  assert.equal(s.url, 'https://teams.microsoft.com/v2/')
  assert.equal(s.joined, true)
  assert.equal(s.mic, 'off')
  assert.equal(s.cam, 'on')
  assert.equal(s.hand, '')
  p.port.press('leave')
  assert.equal(p.els[2].clicks, 1)
})

test('Teams for work at teams.cloud.microsoft reads the call as Teams', () => {
  const p = page('teams.cloud.microsoft', '/v2/', [
    { sel: ['#microphone-button'], attrs: { 'aria-label': 'Mute mic (⇧ ⌘ M)' } },
    { sel: ['#hangup-button'], attrs: { 'aria-label': 'Leave (⇧ ⌘ H)' } }
  ])
  const s = p.last()
  assert.equal(s.app, 'teams')
  assert.equal(s.url, 'https://teams.cloud.microsoft/v2/')
  assert.equal(s.joined, true)
  assert.equal(s.mic, 'on')
})

test('Teams: without the hang-up button it is not a call', () => {
  const p = page('teams.live.com', '/v2/', [{ sel: ['#microphone-button'], attrs: { 'aria-label': 'Mute mic' } }])
  assert.equal(p.last().joined, false)
})

test('Other sites: the script does nothing', () => {
  const p = page('example.com', '/abc-defg-hij', meetCall())
  assert.equal(p.sent.length, 0)
})

test('share reads one meeting button and requires the same page and state at click time', () => {
  for (const [host, path, leave, start, stop] of [
    ['meet.google.com', '/abc-defg-hij', 'Leave call', 'Present now', 'Stop presenting'],
    ['teams.cloud.microsoft', '/v2/', 'Hang up', 'Share content (Ctrl+Shift+E)', 'Stop sharing']
  ]) {
    const url = 'https://' + host + path
    const p = page(host, path, [
      { attrs: { 'aria-label': leave } },
      { attrs: { 'aria-label': 'Share' } },
      { attrs: { 'aria-label': start }, onClick: els => { els[2].attrs['aria-label'] = stop } },
      { attrs: { 'aria-label': 'Entire screen' } },
      { attrs: { 'aria-label': 'Stop sharing for everyone' } }
    ])
    assert.equal(p.last().share, 'off')
    p.port.press('share')
    p.port.press('share', { url: url + 'different', from: 'off' })
    p.port.press('share', { url, from: 'on' })
    assert.equal(p.els[2].clicks, 0)
    p.port.press('share', { url, from: 'off' })
    assert.equal(p.last().share, 'on')
    p.port.press('share', { url, from: 'off' })
    assert.equal(p.els[2].clicks, 1)
    p.port.press('share', { url, from: 'on' })
    assert.deepEqual(p.els.map(el => el.clicks), [0, 0, 2, 0, 0])
  }
})

test('no sharing in a lobby or with missing, disabled, hidden or ambiguous buttons', () => {
  const leave = { attrs: { 'aria-label': 'Leave call' } }
  const present = { attrs: { 'aria-label': 'Present now' } }
  for (const buttons of [
    [present], [leave], [leave, present, present],
    [leave, present, { attrs: { 'aria-label': 'Stop presenting' } }],
    [leave, { attrs: { 'aria-label': 'Present now', 'aria-disabled': 'true' } }],
    [leave, { attrs: { 'aria-label': 'Present now', 'aria-hidden': 'true' } }]
  ]) {
    const p = page('meet.google.com', '/abc-defg-hij', buttons)
    assert.equal(p.last().share, undefined)
    p.port.press('share', { url: p.last().url, from: 'off' })
    assert.ok(p.els.every(el => !el.clicks))
  }
})

test('Teams labels skip participant and organizer controls', () => {
  const p = page('teams.microsoft.com', '/v2/', [
    { attrs: { 'aria-label': 'Mute all' } },
    { attrs: { 'aria-label': 'Mute Jordan' } },
    { attrs: { 'aria-label': 'Lower all hands' } },
    { attrs: { 'aria-label': 'Leave and end meeting' } },
    { attrs: { 'aria-label': 'Unmute' } },
    { attrs: { 'aria-label': 'Raise your hand' } },
    { attrs: { 'aria-label': 'Leave' } }
  ])
  assert.equal(p.last().mic, 'off')
  assert.equal(p.last().hand, 'down')
  p.port.press('mic', { from: 'on' })
  p.port.press('mic', { from: 'off' })
  p.port.press('hand', { from: 'down' })
  p.port.press('leave')
  assert.deepEqual(p.els.map(el => el.clicks), [0, 0, 0, 0, 1, 1, 1])
})
