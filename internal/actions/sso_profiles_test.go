package actions

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/topazoo/deckd/internal/config"
)

// The sign-in check asks AWS through the deck's own roles only. Asking through every profile on the SSO session
// started role sessions for roles the deck never shows, an administrator role among them (audit 2026-12-08). With
// AWS off the deck asks nothing.
func TestTheSignInCheckUsesOnlyTheDecksRoles(t *testing.T) {
	dir := t.TempDir()
	aws := filepath.Join(dir, "config")
	body := "[sso-session work]\nsso_start_url = https://example.awsapps.com/start\n\n" +
		"[profile dev-read]\nsso_session = work\nsso_account_id = 111111111111\nsso_role_name = ReadOnly\n\n" +
		"[profile admin]\nsso_session = work\nsso_account_id = 111111111111\nsso_role_name = AdministratorAccess\n\n" +
		"[profile prod-read]\nsso_session = work\nsso_account_id = 222222222222\nsso_role_name = ReadOnly\n"
	if err := os.WriteFile(aws, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", aws)
	cfg := &config.Config{SSOSession: "work", AWS: config.AWS{Roles: []string{"prod-read", "dev-read"}}}
	if got := ssoCheckProfiles(cfg); !slices.Equal(got, []string{"prod-read", "dev-read"}) {
		t.Fatalf("profiles asked: %v, want only the deck's roles", got)
	}
	if got := ssoCheckProfiles(&config.Config{}); len(got) != 0 {
		t.Fatalf("with AWS off: %v, want none", got)
	}
}
