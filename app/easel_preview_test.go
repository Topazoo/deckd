package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/topazoo/deckd/internal/easel"
	"image/png"
	"strings"
	"testing"
)

func TestEaselPreviewFromMCP(t *testing.T) {
	for _, source := range []string{"Claude", "ChatGPT"} {
		in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"deck_draw","arguments":{"id":"demo","title":"Demo","preview":true,"purpose":"Which stage dominates?","kind":"waterfall","nodes":[{"label":"Read","value":"2 s"},{"label":"Write","value":"5 s"}]}}}
`
		var out bytes.Buffer
		if err := easel.ServeWithPreview(strings.NewReader(in), &out, source, func(easel.Request) easel.Response { t.Fatal("unexpected device access"); return easel.Response{} }, easelPreview); err != nil {
			t.Fatal(err)
		}
		out.ReadString('\n')
		var r struct {
			Result struct {
				Content []struct{ Text, Data, MimeType string }
			}
		}
		if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Result.Content) != 2 {
			t.Fatal("missing preview", err)
		}
		c := r.Result.Content
		data, err := base64.StdEncoding.DecodeString(c[1].Data)
		if err != nil || c[1].MimeType != "image/png" || !strings.Contains(c[0].Text, "waterfall") {
			t.Fatal("wrong preview")
		}
		pic, err := png.Decode(bytes.NewReader(data))
		if err != nil || pic.Bounds().Dx() != 414 || pic.Bounds().Dy() != 171 {
			t.Fatal("wrong size", err)
		}
	}
}
