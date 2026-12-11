// Command deckd is the deck engine and Stream Deck plugin (package app). A module of your own builds a deckd with
// your extensions in it the same way: a main that imports them and calls app.Main (EXTENDING.md).
package main

import "github.com/topazoo/deckd/app"

func main() { app.Main() }
