package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSSOProfileIsOneOnTheSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".aws"), 0o700)
	os.WriteFile(filepath.Join(home, ".aws", "config"), []byte(`[profile static]
region = eu-west-1

[profile -bad]
sso_session = work

[profile Dev-Read_1]
sso_session = work
sso_account_id = 111111111111

[sso-session work]
sso_start_url = https://example.awsapps.com/start
`), 0o600)
	c := &Config{SSOSession: "work"}
	if got := c.SSOProfile(); got != "Dev-Read_1" {
		t.Fatalf("want the first plainly named profile on the session, got %q", got)
	}
	c = &Config{SSOSession: "other"}
	if got := c.SSOProfile(); got != "" {
		t.Fatalf("a profile on another session was used: %q", got)
	}
}
