// Package browserextension holds the deckd calls browser extension's own files, so deckd install can write them, with
// the pairing key beside them, where the browser loads the extension from (internal/bundle.Extension).
package browserextension

import "embed"

// Names are the files the extension is made of.
var Names = []string{"manifest.json", "worker.js", "calls.js"}

// Files holds them.
//
//go:embed manifest.json worker.js calls.js
var Files embed.FS
