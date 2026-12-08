package actions

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// The START line is read by a real shell, so the quoting is proven by running it: in sh, zsh and bash, the line
// must reach claude with exactly the prompt and in exactly the folder, whatever the folder and prompt hold.
// A shell function named claude stands in for Claude Code and prints what it was given.
func TestStartLineMeansTheSameInEveryShell(t *testing.T) {
	base := t.TempDir()
	dirs := []string{base, filepath.Join(base, "it's a dir"), filepath.Join(base, `$(touch pwned) "x" \ y`)}
	for _, d := range dirs[1:] {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	links := []string{"https://cases.example.com/c/7", "https://a.example.com/x?y=1&z=%20#frag~+:-_.", "https://b.example.com/" + strings.Repeat("a", 380)}
	prompts := []string{"/investigate {link}", "it's {link} 'quoted' \"double\" $(id) `id` ${HOME} \\ ; | & < > * ? [ ] ! # ~ %", "{link}{link}", "ünïcødé ✓ {link}"}
	shells := map[string][]string{"sh": {"/bin/sh", "-c"}, "zsh": {"/bin/zsh", "-f", "-c"}, "bash": {"/bin/bash", "--norc", "--noprofile", "-c"}}
	for name, argv := range shells {
		if _, err := os.Stat(argv[0]); err != nil {
			continue
		}
		for _, d := range dirs {
			for _, l := range links {
				for _, p := range prompts {
					line, ok := startLine(d, p, l)
					if !ok {
						t.Fatalf("refused %q %q", d, p)
					}
					script := `claude() { pwd -P; printf '%s' "$1"; }; ` + line
					out, err := exec.Command(argv[0], append(argv[1:], script)...).CombinedOutput()
					if err != nil {
						t.Fatalf("%s: %v\n%s\nline: %s", name, err, out, line)
					}
					wantDir, _ := filepath.EvalSymlinks(d)
					want := wantDir + "\n" + strings.ReplaceAll(p, "{link}", l)
					if string(out) != want {
						t.Fatalf("%s read the line differently:\n got %q\nwant %q\nline %s", name, out, want, line)
					}
				}
			}
		}
	}
	if _, err := os.Stat(filepath.Join(base, "pwned")); err == nil {
		t.Fatal("a folder name ran a command")
	}
}

// Random prompts through sh: any text without control characters comes back unchanged.
func TestShellQuoteHoldsForRandomText(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	alphabet := []rune("ab'\"\\$`!#&;|<>(){}[]*?~ %^=+,:@\t\nüé✓\u202e")
	for i := 0; i < 150; i++ {
		var b strings.Builder
		for n := rng.Intn(40); n > 0; n-- {
			b.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		s := b.String()
		out, err := exec.Command("/bin/sh", "-c", "printf '%s' "+shellQuote(s)).Output()
		if err != nil || string(out) != s || !utf8.ValidString(string(out)) {
			t.Fatalf("%q came back as %q (%v)", s, out, err)
		}
	}
}

// AppleScript reads the line back unchanged from the literal the deck writes.
func TestAppleStringReadsBackUnchanged(t *testing.T) {
	if _, err := os.Stat("/usr/bin/osascript"); err != nil {
		t.Skip("no osascript")
	}
	for _, s := range []string{`cd '/tmp' && claude '/investigate https://a.example.com/1'`, `back\slash "quote" \" \\ end\`, "ünïcødé ✓", `it'\''s`} {
		out, err := exec.Command("/usr/bin/osascript", "-e", "return "+appleString(s)).Output()
		if err != nil || strings.TrimSuffix(string(out), "\n") != s {
			t.Fatalf("%q came back as %q (%v)", s, out, err)
		}
	}
}

func TestControlCharactersInAPromptAreRefused(t *testing.T) {
	for _, p := range []string{"first\nsecond {link}", "a\r{link}", "{link}\x1b[2J", "tab\there {link}"} {
		if _, ok := startLine("/tmp", p, "https://a.example.com/1"); ok {
			t.Errorf("%q accepted", p)
		}
	}
}
