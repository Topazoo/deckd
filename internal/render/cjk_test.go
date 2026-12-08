package render

import (
	"strings"
	"testing"

	"github.com/topazoo/deckd/internal/face"
)

// A chat named in Chinese, Japanese or Korean draws whole: Hiragino Sans GB draws the simplified Chinese characters
// Hiragino Sans lacks, Apple SD Gothic Neo draws Korean, and a line breaks between Chinese and Japanese characters,
// which set no spaces between words (audit 2026-12-08, lifecycle 8: "修复登录错误" drew as "修登", Korean drew
// nothing, and a Japanese name too wide for one line was dropped).
func TestCJKNamesDraw(t *testing.T) {
	for _, name := range []string{"修复登录错误", "한국어 채팅 고치기", "日本語を直す"} {
		_, over := Draw(face.Key{Kind: face.Chat, Name: name, State: "WAITING", Age: "3M", Lane: face.Turn})
		for _, o := range over {
			t.Errorf("%q: %s %q", name, o.Where, o.Text)
		}
	}
}

// Pack breaks a Chinese or Japanese word between characters, with no space, and keeps the spaces between words. A
// line never starts with a small kana, the long vowel mark or closing punctuation.
func TestPackBreaksCJKBetweenCharacters(t *testing.T) {
	lines, _, used, ok := Pack([]string{"修复登录错误修复登录"}, []float64{22}, fontLabel, wordsW)
	if !ok || used != 1 || len(lines) != 2 || strings.Contains(strings.Join(lines, ""), " ") {
		t.Fatalf("a long Chinese word: %q used %d ok %v", lines, used, ok)
	}
	if strings.Join(lines, "") != "修复登录错误修复登录" {
		t.Fatalf("lines %q lost characters", lines)
	}
	korean := []string{"한국어", "채팅", "고치기", "테스트"}
	lines, _, used, ok = Pack(korean, []float64{22}, fontLabel, 118)
	if !ok || len(lines) != 2 || strings.Join(lines, " ") != strings.Join(korean[:used], " ") {
		t.Fatalf("Korean breaks between whole words only: %q used %d ok %v", lines, used, ok)
	}
	// each would start its second line with ッ, 。 or ー if it broke after the fifth character
	for _, w := range []string{"日本語チャット", "あいうえお。かきく", "コーヒーコーヒー"} {
		lines, _, _, ok := Pack([]string{w}, []float64{22}, fontLabel, wordsW)
		if !ok {
			t.Fatalf("%q did not fit: %q", w, lines)
		}
		for _, l := range lines[1:] {
			if r := []rune(l)[0]; strings.ContainsRune("ャュョッァィゥェォー。、」）", r) {
				t.Errorf("%q: a line starts with %q: %q", w, string(r), lines)
			}
		}
	}
	if lines, _, used, ok := Pack([]string{"FIX", "THE", "LOGIN"}, []float64{27}, fontLabel, wordsW); !ok || used != 3 || strings.Join(lines, " ") != "FIX THE LOGIN" {
		t.Fatalf("Latin words changed: %q", lines)
	}
}

// CanShow says whether the deck can show a name as it is: every script in it is one the renderer draws a character at
// a time (Arabic and Hebrew run right to left and Arabic joins its letters; Indic scripts and Thai combine theirs),
// and some of it draws. A chat whose name it cannot show is named by its folder.
func TestCanShow(t *testing.T) {
	for name, want := range map[string]bool{
		"Fix the login": true, "Café crème": true, "Ремонт входа": true, "修复登录错误": true, "日本語を直す": true,
		"한국어 채팅": true, "Fix 🐛 login": true,
		"إصلاح تسجيل الدخول": false, "תיקון התחברות": false, "लॉगिन ठीक करें": false, "แก้ไขการเข้าสู่ระบบ": false,
		"🐛🐛": false, "": false, "   ": false,
	} {
		if got := CanShow(name); got != want {
			t.Errorf("CanShow(%q) = %v, want %v", name, got, want)
		}
	}
}

// Two lines of a broken Chinese or Japanese word are balanced: a greedy fill left one character alone on the second
// line ("修复登录错" over "误"). Latin words still fill the first line first, as the JS does.
func TestPackBalancesABrokenCJKWord(t *testing.T) {
	for word, want := range map[string][2]string{"修复登录错误": {"修复登", "录错误"}, "日本語を直す": {"日本語", "を直す"}} {
		lines, _, _, ok := Pack([]string{word}, []float64{27}, fontLabel, wordsW)
		if !ok || len(lines) != 2 || lines[0] != want[0] || lines[1] != want[1] {
			t.Errorf("%q: %q, want %q", word, lines, want)
		}
	}
}
