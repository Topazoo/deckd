module github.com/topazoo/deckd

go 1.27

// Builds use at least this Go: earlier 1.27 releases carry standard-library vulnerabilities govulncheck reports.
toolchain go1.27.5

require (
	github.com/coder/websocket v1.8.16
	github.com/fsnotify/fsnotify v1.10.1
	github.com/go-text/typesetting v0.3.5
	golang.org/x/image v0.48.0
	golang.org/x/sys v0.50.0
)
