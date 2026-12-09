package layout

import (
	"testing"

	"github.com/topazoo/deckd/internal/engine/live"
	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/render"
)

// A chat named in any script shows a name the deck draws whole: its own name in Chinese, Japanese or Korean (a long
// one shortened, as long names in other scripts are), and its folder for a name in a script the deck would draw
// wrong, right to left or joined (audit 2026-12-08, lifecycle 8: these drew nothing, or a few characters).
func TestAChatKeyShowsANameInAnyScript(t *testing.T) {
	for title, want := range map[string]string{
		"修复登录错误":             "修复登录错误",
		"한국어 채팅 고치기":         "한국어 채팅 고치기",
		"日本語を直す":             "日本語を直す",
		"日本語のチャットを直す":        "日本語のチャットを",
		"إصلاح تسجيل الدخول": "app",
		"תיקון התחברות":      "app",
	} {
		name := DisplayName(live.SessionSnap{ID: "abcd1234", Title: title, Repo: "/Users/x/repos/app"})
		if name != want {
			t.Errorf("%q shows as %q, want %q", title, name, want)
		}
		_, over := render.Draw(face.Key{Kind: face.Chat, Name: name, State: "WAITING", Age: "3M", Lane: face.Turn})
		for _, o := range over {
			t.Errorf("%q: the key leaves out %s %q", title, o.Where, o.Text)
		}
	}
	names := distinctNames([]live.SessionSnap{
		{ID: "abcd1234", Title: "إصلاح تسجيل الدخول", Repo: "/Users/x/repos/app"},
		{ID: "efgh5678", Title: "修复登录错误", Repo: "/Users/x/repos/web"},
	})
	if names["abcd1234"] != "app" || names["efgh5678"] != "修复登录错误" {
		t.Errorf("names side by side: %q", names)
	}
}
