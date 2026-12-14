package app

import (
	"github.com/topazoo/deckd/internal/easel"
	"strings"
	"testing"
)

func TestScriptRequestIsolation(t *testing.T) {
	for _, bad := range []string{
		`{"op":"status","source":"Claude"}`, `{"op":"clear"}`, `{"op":"follow","id":"x","seconds":60}`,
		`{"op":"patch","id":"ok"}`, `{"op":"status","id":"../x"}`, `{"op":"draw","board":{"source":"ChatGPT"}}`,
		`{"op":"clear","op":"draw","id":"id"}`, `{"op":"status","action":"command"}`, `{"op":"draw","patch":{}}`,
	} {
		if _, err := parseScriptRequest(strings.NewReader(bad), "Local"); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	for _, name := range []string{"beta", "delta", ""} {
		q, err := parseScriptRequest(strings.NewReader(`{"op":"status","id":"chart"}`), scriptSource(name))
		if err != nil || q.Op != "status" || q.ID != "chart" || q.Source != scriptSource(name) {
			t.Fatal(q, err)
		}
	}
	if scriptSource("one") == scriptSource("two") || scriptSource("") != "Local" || easel.SourceOK(scriptSource("invalid:name")) {
		t.Fatal("bad client namespace")
	}
}
