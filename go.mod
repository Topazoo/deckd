module github.com/topazoo/deckd

go 1.27

// Builds use at least this Go: earlier 1.27 releases carry standard-library vulnerabilities govulncheck reports.
toolchain go1.27.4

require (
	github.com/coder/websocket v1.8.16 // indirect
	github.com/fsnotify/fsnotify v1.10.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/image v0.48.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)
