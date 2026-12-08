package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Whatever a pattern says, a link START would type into a shell holds only letters, digits and ./_?=&%:+~#-.
func FuzzLauncherNeverTakesShellCharacters(f *testing.F) {
	for _, s := range []string{"https://a.example.com/1", "https://a.example.com/1;id", "https://a.example.com/$(id)", "https://a.example.com/'x'", "https://a.example.com/`id`", "https://a.example.com/a b", "javascript:alert(1)", "https://a.example.com/\\x"} {
		f.Add(s)
	}
	l := Launcher{Match: ".*"}
	l.re = regexp.MustCompile("^(?:.*)$")
	f.Fuzz(func(t *testing.T, link string) {
		if !l.Matches(link) {
			return
		}
		if !strings.HasPrefix(link, "https://") {
			t.Fatalf("took %q", link)
		}
		for _, r := range link {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("./_?=&%:+~#-", r)) {
				t.Fatalf("took %q with %q", link, r)
			}
		}
	})
}

// Any settings file loads without a panic and reports its problems.
func FuzzLoad(f *testing.F) {
	f.Add([]byte(`{"gates":["merge"],"launchers":[{"name":"x","match":"(","dir":"~/nope","prompt":"p"}]}`))
	f.Add([]byte(`{"grid":[["a"]],"scripts":{"s":{"command":[],"every":"-5s","hold":{"run":[]}}}}`))
	f.Add([]byte(`not json`))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		p := filepath.Join(dir, "config.json")
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Skip()
		}
		c, _ := Load(p)
		c.Check()
		c.Launcher("https://a.example.com/1")
		c.SSO()
		for _, s := range c.Scripts {
			s.Interval()
		}
	})
}
