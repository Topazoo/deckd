module github.com/topazoo/deckd/examples/unread

go 1.27

toolchain go1.27.5

require github.com/topazoo/deckd v0.0.0

require (
	github.com/coder/websocket v1.8.16 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

// Built against this checkout. Outside this repository, drop the replace and require a release of deckd instead.
replace github.com/topazoo/deckd => ../..
