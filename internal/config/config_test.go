package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, dir, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, "config.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chmod(p, mode)
	return p
}

const withCommands = `{"gates":["merge","apply"],"launchers":[{"name":"x","match":"https://a\\.example\\.com/\\d+","dir":"/tmp","prompt":"/go {link}"}]}`

// The settings name commands the deck runs, so a file or folder other users can write is refused whole.
func TestSettingsOthersCanWriteAreRefused(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(write(t, dir, withCommands, 0o600))
	if err != nil || !c.GateOn("merge") || len(c.Launchers) != 1 {
		t.Fatalf("private file refused: %v %+v", err, c)
	}
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		c, err = Load(write(t, dir, withCommands, mode))
		if err == nil || c.GateOn("merge") || len(c.Launchers) != 0 {
			t.Fatalf("mode %o: err %v, gates %v, launchers %d", mode, err, c.Gates, len(c.Launchers))
		}
	}
	open := t.TempDir()
	os.Chmod(open, 0o777)
	if c, err = Load(write(t, open, withCommands, 0o600)); err == nil || c.GateOn("merge") {
		t.Fatalf("file in a folder anyone can write was used: %v", err)
	}
	// A symlinked file is judged where it really lives.
	link := filepath.Join(dir, "link.json")
	os.Symlink(filepath.Join(open, "config.json"), link)
	if _, err = Load(link); err == nil {
		t.Fatal("a link to a file in an open folder was used")
	}
}

func TestNamesThatCouldBeOptionsAreRefused(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(write(t, dir, `{"browser":"-n","apps":["1Password","--args"],"ssoSession":"-x","gates":["merge","release","deploy"]}`, 0o600))
	if c.Browser != "" || len(c.Apps) != 1 || c.SSO() != "" {
		t.Fatalf("browser %q apps %v sso %q", c.Browser, c.Apps, c.SSO())
	}
	p := strings.Join(c.Check(), "\n")
	for _, want := range []string{`browser "-n"`, `"--args"`, `ssoSession "-x"`, `"release" is not a kind of gate`} {
		if !strings.Contains(p, want) {
			t.Errorf("Check misses %s in:\n%s", want, p)
		}
	}
	if !c.GateOn("merge") || c.GateOn("release") || c.GateOn("apply") || !c.GateOn("deploy") { // deploy is a gate too
		t.Fatalf("gates %v", c.Gates)
	}
	var none *Config
	if none.GateOn("merge") {
		t.Fatal("no settings turned a gate on")
	}
}

// browsers lists the browsers whose tabs the deck shows, each once; a name that could be an option is left out and
// said. Without it, the one browser is read; links open in browser either way.
func TestBrowsersSetting(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(write(t, dir, `{"browser":"Dia","browsers":["Dia","Google Chrome","Dia","-n"]}`, 0o600))
	if !slices.Equal(c.TabBrowsers(), []string{"Dia", "Google Chrome"}) || c.Browser != "Dia" || !c.ToolOn("browser") {
		t.Fatalf("browsers %v browser %q", c.TabBrowsers(), c.Browser)
	}
	if p := strings.Join(c.Check(), "\n"); !strings.Contains(p, `browsers: "-n"`) {
		t.Fatalf("problems: %s", p)
	}
	c, _ = Load(write(t, dir, `{"browser":"Safari"}`, 0o600))
	if !slices.Equal(c.TabBrowsers(), []string{"Safari"}) {
		t.Fatalf("one browser: %v", c.TabBrowsers())
	}
	c, _ = Load(write(t, dir, `{"browsers":["Google Chrome"]}`, 0o600))
	if !c.ToolOn("browser") || c.OpensInBrowser("https://example.com/") {
		t.Fatal("browsers alone: tabs on, links in the system default")
	}
}

// Settings built in code read as the file's do: the same defaults and the same checks of each value.
func TestParseReadsSettingsAsLoadDoes(t *testing.T) {
	c, err := Parse([]byte(`{"gates":["merge","release"],"tools":["aws"]}`))
	if err != nil || !c.GateOn("merge") || c.GateOn("release") || c.MergeMethod != "squash" {
		t.Fatalf("%v %+v", err, c)
	}
	if p := strings.Join(c.Check(), "\n"); !strings.Contains(p, `"release" is not a kind of gate`) {
		t.Fatalf("problems: %s", p)
	}
	if c, err := Parse([]byte(`{"gates":`)); err == nil || c == nil || c.GateOn("merge") || c.MergeMethod != "squash" {
		t.Fatalf("bad JSON: %v %+v", err, c)
	}
}

// frameRate: 60 frames a second unless set; 10 to 60 kept; anything else said and 60 used.
func TestFrameRate(t *testing.T) {
	for _, c := range []struct {
		settings string
		want     int
		problem  bool
	}{
		{`{}`, 60, false},
		{`{"frameRate": 10}`, 10, false},
		{`{"frameRate": 30}`, 30, false},
		{`{"frameRate": 60}`, 60, false},
		{`{"frameRate": 120}`, 120, false},
		{`{"frameRate": 5}`, 60, true},
		{`{"frameRate": 121}`, 60, true},
	} {
		cfg, err := Parse([]byte(c.settings))
		if err != nil {
			t.Fatalf("%s: %v", c.settings, err)
		}
		if got := cfg.Frames(); got != c.want {
			t.Errorf("%s: %d frames a second, want %d", c.settings, got, c.want)
		}
		said := false
		for _, p := range cfg.Check() {
			said = said || strings.Contains(p, "frameRate")
		}
		if said != c.problem {
			t.Errorf("%s: problems %q", c.settings, cfg.Check())
		}
	}
	var none *Config
	if none.Frames() != DefaultFrameRate {
		t.Errorf("no settings: %d frames a second", none.Frames())
	}
}

// gallery: https addresses and file paths are kept, anything else is said and left out; a folder adds its pictures in
// name order, nothing else; the name is the title, GALLERY when unset.
func TestGallerySettings(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b.gif", "a.png", "c.txt", ".hidden.gif"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub.gif"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]any{"gallery": map[string]any{"name": "Fun", "dir": dir, "items": []map[string]string{
		{"name": "Comet", "image": "https://pictures.example.com/c.gif"},
		{"name": "Plain", "image": "http://pictures.example.com/p.gif"},
		{"name": "Here", "image": "~/x.gif"},
		{"name": "Relative", "image": "pics/x.gif"},
		{"name": strings.Repeat("x", 41), "image": "/tmp/y.gif"},
	}}})
	cfg, err := Parse(settings)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range cfg.Gallery.Items {
		names = append(names, it.Name)
	}
	if got := strings.Join(names, " "); got != "Comet Here a b" {
		t.Fatalf("gallery items %q", got)
	}
	if cfg.Gallery.Items[2].Image != filepath.Join(dir, "a.png") {
		t.Fatalf("a folder picture's address %q", cfg.Gallery.Items[2].Image)
	}
	problems := strings.Join(cfg.Check(), "\n")
	for _, want := range []string{`"Plain"`, `"Relative"`, "over 40 letters"} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q lack %s", problems, want)
		}
	}
	if !cfg.GalleryOn() || cfg.GalleryName() != "FUN" {
		t.Fatalf("on %v name %q", cfg.GalleryOn(), cfg.GalleryName())
	}
	none, _ := Parse([]byte(`{}`))
	if none.GalleryOn() || none.GalleryName() != "GALLERY" {
		t.Fatalf("no gallery: on %v name %q", none.GalleryOn(), none.GalleryName())
	}
}

// Program finds a program named with no folder where the Stream Deck app's short PATH would not: the first folder
// that has it as a file wins; a name with a slash, or one found nowhere, is as it is.
func TestProgramIsFoundWhereThePathWouldNot(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	for _, f := range []string{filepath.Join(first, "both"), filepath.Join(second, "both"), filepath.Join(second, "tool")} {
		if err := os.WriteFile(f, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(first, "tool"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := programDirs
	programDirs = []string{first, second}
	t.Cleanup(func() { programDirs = old })
	if p := Program("both"); p != filepath.Join(first, "both") {
		t.Fatalf("the first folder wins: %q", p)
	}
	if p := Program("tool"); p != filepath.Join(second, "tool") {
		t.Fatalf("a folder is no program: %q", p)
	}
	if p := Program("no-such-program-here"); p != "no-such-program-here" {
		t.Fatalf("a missing program: %q", p)
	}
	c := &Config{Extensions: map[string]Extension{"hello": {Command: []string{"both", "~/deck/hello.mjs"}}}}
	if got := strings.Join(c.Check(), "\n"); strings.Contains(got, `extension "hello"`) {
		t.Fatalf("a bare program deckd finds is not a problem:\n%s", got)
	}
}
