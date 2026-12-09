// deckd calls: the content script in Meet and Teams tabs. It reads the call's mic, camera, hand and leave buttons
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
    leave: { sel: ['[jsname="CQylAd"]'], on: /^Leave call/ },
    // Meet may ask whether to leave or end the call for everyone; deckd only ever leaves.
    justLeave: '[data-mdc-dialog-action="Pd96ce"]'
  },
  'teams.microsoft.com': {
    app: 'teams',
    callPage: /^\//,
    mic: { sel: ['#microphone-button'], on: /^Mute\b/i, off: /^Unmute\b/i },
    cam: { sel: ['#video-button'], on: /^Turn camera off/i, off: /^Turn camera on/i },
    hand: { sel: ['#raisehands-button'], on: /^Lower\b/i, off: /^Raise\b/i },
    leave: { sel: ['#hangup-button'], on: /^(Leave|Hang up)\b/i }
  }
}
SITES['teams.live.com'] = SITES['teams.microsoft.com']
SITES['teams.cloud.microsoft'] = SITES['teams.microsoft.com'] // work and school accounts

const site = SITES[location.hostname]
const LABELLED = 'button[aria-label], [role="button"][aria-label], [role="checkbox"][aria-label], [role="switch"][aria-label]'

function find (c) {
  for (const s of c.sel) {
    const el = document.querySelector(s)
    if (el) return el
  }
  for (const el of document.querySelectorAll(LABELLED)) {
    const l = el.getAttribute('aria-label')
    if ((c.on && c.on.test(l)) || (c.off && c.off.test(l))) return el
  }
  return null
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
  return {
    app: site.app,
    url: callPage ? location.origin + location.pathname : '',
    joined: !!leave,
    mic: callPage ? state(site.mic, find(site.mic)) : '',
    cam: callPage ? state(site.cam, find(site.cam)) : '',
    hand: hand === 'on' ? 'up' : hand === 'off' ? 'down' : '',
    leave: !!leave
  }
}

function press (control) {
  if (control === 'leave') {
    const just = site.justLeave && document.querySelector(site.justLeave)
    if (just) {
      just.click()
      return
    }
    const b = find(site.leave)
    if (b) b.click()
    if (site.justLeave) {
      setTimeout(() => {
        const again = document.querySelector(site.justLeave)
        if (again) again.click()
      }, 500)
    }
    return
  }
  const b = find(site[control])
  if (b) b.click()
}

const CONTROLS = ['mic', 'cam', 'hand', 'leave']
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
    port = chrome.runtime.connect({ name: 'call' })
  } catch (e) {
    port = null // the extension was reloaded or removed: this page's script is orphaned
    return
  }
  port.onMessage.addListener(m => {
    if (!m || m.type !== 'press' || !CONTROLS.includes(m.control)) return
    press(m.control)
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
    attributeFilter: ['aria-label', 'aria-pressed', 'aria-checked', 'data-is-muted']
  })
  setInterval(() => send(true), 10000)
  connect()
}
