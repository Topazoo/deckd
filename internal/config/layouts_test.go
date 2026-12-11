package config

import (
	"strings"
	"testing"
)

// Home is laid out by layouts' "home", else by grid; the two at once is a problem the settings say, layouts' winning.
func TestHomeFromTheSettings(t *testing.T) {
	c, err := Parse([]byte(`{"grid": [["chats"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	if g := c.HomeGrid(); len(g) != 1 || g[0][0] != "chats" || len(c.Check()) != 0 {
		t.Fatalf("grid alone: %v %q", g, c.Check())
	}
	c, err = Parse([]byte(`{"grid": [["chats"]], "layouts": {"home": [["more"]], "counter:counter": [["back"]]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if g := c.HomeGrid(); len(g) != 1 || g[0][0] != "more" {
		t.Fatalf("layouts' home wins: %v", g)
	}
	if !strings.Contains(strings.Join(c.Check(), "; "), `both lay out home`) {
		t.Fatalf("problems: %q", c.Check())
	}
	var none *Config
	if none.HomeGrid() != nil {
		t.Fatal("no settings: no grid")
	}
}
