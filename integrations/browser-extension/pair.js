// The pairing page: it asks the worker to pair this browser with deckd and shows the code, which the deck shows too.
// Once the browser is paired the page says so and offers nothing more: a second pairing only made the deck ask for
// another hold. If deckd forgets the browser (deckd unpair), the toolbar button says PAIR again and so does this page.
const port = chrome.runtime.connect({ name: 'pair' })
const $ = id => document.getElementById(id)

// show puts status on the page, with the code while deckd waits for the deck's hold; a paired browser has no button.
function show (status, code, paired) {
  $('status').textContent = status
  $('code').hidden = !code
  $('how').hidden = !code
  $('code').textContent = code || ''
  $('start').hidden = !!paired
  $('start').disabled = !!code
}

const words = {
  paired: 'Paired. Meet and Teams calls in this browser now show on the deck. You can close this tab.',
  refused: 'Not paired: nobody held the key within two minutes. Pair again to try once more.',
  busy: 'Another browser is pairing, or one just tried. Wait a few seconds and pair again.',
  closed: 'deckd did not answer. Check that the Stream Deck app is open with deckd running (deckd doctor says), then pair again.',
  failed: 'Pairing failed. The service worker\'s console on the extensions page says which step.'
}

port.onMessage.addListener(m => {
  if (!m) return
  if (m.type === 'status') {
    if (m.paired) show('This browser is paired with deckd: Meet and Teams calls in it show on the deck. You can close this tab.', '', true)
    else show('This browser is not paired with deckd yet.')
  } else if (m.type === 'code') {
    show('deckd is waiting for your hold on the deck.', m.code)
  } else if (m.type === 'paired') {
    show(words.paired, '', true)
  } else if (words[m.type]) {
    show(words[m.type])
  }
})

// This browser may be paired, or forgotten, while the page is open (in another tab of it, say): ask again.
chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && changes.pairing) port.postMessage({ type: 'status' })
})

port.postMessage({ type: 'status' })
$('start').addEventListener('click', () => {
  show('Asking deckd...')
  port.postMessage({ type: 'start' })
})
