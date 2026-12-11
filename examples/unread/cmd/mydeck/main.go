// Command mydeck is deckd with the unread extension in it: import the extensions you want and call app.Main. Build it,
// then put it on the Stream Deck with "mydeck install -yes".
package main

import (
	"github.com/topazoo/deckd/app"

	_ "github.com/topazoo/deckd/examples/unread"
)

func main() { app.Main() }
