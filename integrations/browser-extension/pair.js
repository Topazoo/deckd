// The pairing page: it asks the worker to pair this browser with deckd and shows the code, which the deck shows too.
const port = chrome.runtime.connect({ name: 'pair' })
const $ = id => document.getElementById(id)

function show (status, code) {
  $('status').textContent = status
  $('code').hidden = !code
  $('how').hidden = !code
  $('code').textContent = code || ''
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
    show(m.paired ? 'This browser is paired with deckd. Pair again only if deckd forgot it.' : 'This browser is not paired with deckd yet.')
  } else if (m.type === 'code') {
    show('deckd is waiting for your hold on the deck.', m.code)
  } else if (words[m.type]) {
    show(words[m.type])
  }
})

port.postMessage({ type: 'status' })
$('start').addEventListener('click', () => {
  show('Asking deckd...')
  port.postMessage({ type: 'start' })
})
