// Package extensions is where a new key, page, data source or action goes when it is not part of deckd's core: a file
// here registers what it adds from its init function, and package app (the program) links this package in, so no other file changes.
//
// EXTENDING.md walks through a whole extension (example_test.go here): a data source, a home key that shows it, the
// page that key opens, and an action that runs only from a hold.
package extensions
