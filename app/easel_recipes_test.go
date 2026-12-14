package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/easel"
)

// Keep what the assistants actually read executable. Every published recipe
// must remain usable by both provider identities, including the device-size preview.
func TestEaselSkillRecipes(t *testing.T) {
	dir := filepath.Join("..", "integrations", "deck-easel")
	for _, doc := range []string{"SKILL.md", "references/scenes.md", "references/draw.md"} {
		t.Run(filepath.Base(doc), func(t *testing.T) {
			text, err := os.ReadFile(filepath.Join(dir, doc))
			if err != nil {
				t.Fatal(err)
			}
			recipes := regexp.MustCompile("(?s)```json\\s+(.*?)\\n```").FindAllSubmatch(text, -1)
			if len(recipes) == 0 {
				t.Fatal("missing executable example")
			}
			for i, match := range recipes {
				var args map[string]any
				if err = json.Unmarshal(match[1], &args); err != nil {
					t.Fatal(err)
				}
				if _, ok := args["path"]; ok {
					continue
				}
				args["preview"] = true
				call, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "deck_draw", "arguments": args}})
				if err != nil {
					t.Fatal(err)
				}
				var reference []byte
				for _, source := range []string{"Claude", "ChatGPT"} {
					in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
` + string(call) + "\n"
					var out bytes.Buffer
					if err := easel.ServeWithPreview(strings.NewReader(in), &out, source, func(easel.Request) easel.Response { t.Fatal("preview published"); return easel.Response{} }, easelPreview); err != nil {
						t.Fatal(err)
					}
					out.ReadString('\n')
					if !bytes.Contains(out.Bytes(), []byte("image/png")) || bytes.Contains(out.Bytes(), []byte("shorten")) || bytes.Contains(out.Bytes(), []byte("Library only")) {
						t.Fatalf("%s recipe %d requires correction", source, i)
					}
					if reference != nil && !slices.Equal(reference, out.Bytes()) {
						t.Fatalf("recipe %d differed across providers", i)
					}
					reference = bytes.Clone(out.Bytes())
				}
			}
		})
	}
}
