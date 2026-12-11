// Package browserextension holds the deckd calls browser extension's own files, so deckd install can write them where
// the browser loads the extension from (internal/bundle.Extension). Each browser pairs with deckd on the deck.
package browserextension

import "embed"

// Names are the files the extension is made of.
var Names = []string{"manifest.json", "worker.js", "calls.js", "pair.html", "pair.js"}

// Files holds them.
//
//go:embed manifest.json worker.js calls.js pair.html pair.js
var Files embed.FS
