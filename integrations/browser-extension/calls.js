// deckd calls: the content script in Meet and Teams tabs. It reads the call's mic, camera, hand, share and leave buttons
// and presses one when deckd asks.
//
// Each control is found by the site's own button id first, then by its label. The ids are the ones maintained
// open-source tools use: Meet's jsname values and mute attributes as in ChrisRegado/streamdeck-googlemeet (MIT),
// Teams's #hangup-button as in vivek-nexus/transcriptonic and screenpipe. Labels are English. Neither is a published
// interface: when a site changes, a control reads as unknown ("") and the deck says it cannot tell, never guesses.
// Teams's mic, camera and hand ids and labels have not been checked against a live Teams call yet.

const byMuted = el => (el.dataset.isMuted === 'true' ? 'off' : el.dataset.isMuted === 'false' ? 'on' : '')
const byPressed = el => {
  const p = el.getAttribute('aria-pressed')
  return p === 'true' ? 'on' : p === 'false' ? 'off' : ''
}

// A control: sel, selectors tried first; on and off, labels that say it is on (they offer to turn it off) or off;
// attr, a reading from an attribute, used before the label when it gives one.
const SITES = {
  'meet.google.com': {
    app: 'meet',
    callPage: /^\/[a-z]{3}-[a-z]{4}-[a-z]{3}$/, // a meeting's own page; the landing page is no call
    mic: { sel: ['[jsname="hw0c9"]'], attr: byMuted, on: /^Turn off microphone/, off: /^Turn on microphone/ },
    cam: { sel: ['[jsname="psRWwc"]'], attr: byMuted, on: /^Turn off camera/, off: /^Turn on camera/ },
    hand: { sel: ['button[jsname="FpSaz"]'], attr: byPressed, on: /^Lower hand/, off: /^Raise hand/ },
    share: { on: /^Stop presenting(?:\s*\([^()]*\))?$/i, off: /^Present now(?:\s*\([^()]*\))?$/i },
    leave: { sel: ['[jsname="CQylAd"]'], on: /^Leave call/ },
    // Meet may ask whether to leave or end the call for everyone; deckd only ever leaves.
    justLeave: '[data-mdc-dialog-action="Pd96ce"]'
  },
  'teams.microsoft.com': {
    app: 'teams',
    callPage: /^\//,
    mic: { sel: ['#microphone-button'], on: /^Mute(?: mic(?:rophone)?)?(?:\s*\([^()]*\))?$/i, off: /^Unmute(?: mic(?:rophone)?)?(?:\s*\([^()]*\))?$/i },
    cam: { sel: ['#video-button'], on: /^Turn camera off/i, off: /^Turn camera on/i },
    hand: { sel: ['#raisehands-button'], on: /^Lower(?:(?: your)? hand)?(?:\s*\([^()]*\))?$/i, off: /^Raise(?:(?: your)? hand)?(?:\s*\([^()]*\))?$/i },
    share: { on: /^Stop sharing(?:\s*\([^()]*\))?$/i, off: /^Share content(?:\s*\([^()]*\))?$/i },
    leave: { sel: ['#hangup-button'], on: /^(Leave|Hang up)(?:\s*\([^()]*\))?$/i }
  }
}
SITES['teams.live.com'] = SITES['teams.microsoft.com']
SITES['teams.cloud.microsoft'] = SITES['teams.microsoft.com'] // work and school accounts

const site = SITES[location.hostname]
const LABELLED = 'button[aria-label], [role="button"][aria-label], [role="checkbox"][aria-label], [role="switch"][aria-label]'

function find (c) {
  for (const s of c.sel) {
    const el = document.querySelector(s)
    if (el && !forEveryone(el)) return el
  }
  for (const el of document.querySelectorAll(LABELLED)) {
    const l = el.getAttribute('aria-label')
    if (!forEveryone(el) && ((c.on && c.on.test(l)) || (c.off && c.off.test(l)))) return el
  }
  return null
}

function forEveryone (el) {
  return /\b(all|everyone|everybody)\b/i.test(el.getAttribute('aria-label') || '')
}

// A generic Share button may belong to a file or chat. Use only a unique,
// visible meeting control, never an item in the screen/window picker.
function shareButton () {
  let button = null
  for (const el of document.querySelectorAll(LABELLED)) {
    if (!state(site.share, el) || forEveryone(el) || el.disabled ||
        el.getAttribute('aria-disabled') === 'true' || el.getAttribute('aria-hidden') === 'true' ||
        (el.checkVisibility && !el.checkVisibility({ visibilityProperty: true }))) continue
    if (button) return null
    button = el
  }
  return button
}

function state (c, el) {
  if (!el) return ''
  const a = c.attr ? c.attr(el) : ''
  if (a) return a
  const l = el.getAttribute('aria-label') || ''
  if (c.on && c.on.test(l)) return 'on'
  if (c.off && c.off.test(l)) return 'off'
  return ''
}

function read () {
  const callPage = site.callPage.test(location.pathname)
  const leave = callPage ? find(site.leave) : null
  const hand = callPage ? state(site.hand, find(site.hand)) : ''
  const share = leave ? state(site.share, shareButton()) : ''
  return {
    app: site.app,
    url: callPage ? location.origin + location.pathname : '',
    joined: !!leave,
    mic: callPage ? state(site.mic, find(site.mic)) : '',
    cam: callPage ? state(site.cam, find(site.cam)) : '',
    hand: hand === 'on' ? 'up' : hand === 'off' ? 'down' : '',
    ...(share ? { share } : {}),
    leave: !!leave
  }
}

function press ({ control, url, from }) {
  if (!site.callPage.test(location.pathname) || (url && url !== location.origin + location.pathname)) return
  if (control === 'leave') {
    const just = site.justLeave && document.querySelector(site.justLeave)
    if (just && !forEveryone(just)) {
      just.click()
      return
    }
    const b = find(site.leave)
    if (b) b.click()
    if (b && site.justLeave) {
      const source = port
      const path = location.pathname
      setTimeout(() => {
        if (source !== port || location.pathname !== path || find(site.leave) !== b) return
        const again = document.querySelector(site.justLeave)
        if (again && !forEveryone(again)) again.click()
      }, 500)
    }
    return
  }
  if (!find(site.leave)) return
  const b = control === 'share' ? shareButton() : find(site[control])
  const value = state(site[control], b)
  if (!value || (control === 'share' && (!url || !from))) return
  const current = control === 'hand' ? (value === 'on' ? 'up' : 'down') : value
  if (!from || from === current) b.click()
}

const CONTROLS = ['mic', 'cam', 'hand', 'share', 'leave']
let port = null
let last = ''

function send (force) {
  if (!port) return
  const s = read()
  const k = JSON.stringify(s)
  if (!force && k === last) return
  last = k
  port.postMessage({ type: 'state', ...s })
}

function connect () {
  try {
    port = chrome.runtime.connect({ name: 'call-v5' })
  } catch (e) {
    port = null // the extension was reloaded or removed: this page's script is orphaned
    return
  }
  port.onMessage.addListener(m => {
    if (!m || m.type !== 'press' || !CONTROLS.includes(m.control)) return
    press(m)
    setTimeout(() => send(true), 300)
  })
  port.onDisconnect.addListener(() => {
    port = null
    setTimeout(connect, 2000) // the worker restarted: connect again
  })
  send(true)
}

if (site) {
  let timer = null
  new MutationObserver(() => {
    if (!timer) timer = setTimeout(() => { timer = null; send(false) }, 250)
  }).observe(document.documentElement, {
    subtree: true,
    childList: true,
    attributes: true,
    attributeFilter: ['aria-label', 'aria-pressed', 'aria-checked', 'data-is-muted', 'disabled', 'aria-disabled', 'aria-hidden']
  })
  setInterval(() => send(true), 10000)
  connect()
}
