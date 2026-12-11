// Package extensions is where an extension can live inside this repository: a file here registers what it adds from
// its init function (with package deck, as any extension does), and package app links this package in, so no other
// file changes. An extension can also live in a module of its own, which builds its own deckd: examples/unread is
// one, and EXTENDING.md walks through it.
package extensions
