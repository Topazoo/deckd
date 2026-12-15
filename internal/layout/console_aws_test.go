package layout

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/apps"
	"github.com/topazoo/deckd/internal/config"
	"github.com/topazoo/deckd/internal/face"
)

func TestConsoleAWSGroupsByConfiguredProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "awsconfig")
	var profiles strings.Builder
	in := inp(t, snapOf(), NewMemory())
	in.Cfg.Console = true
	in.Cfg.SSOSession = "work"
	in.Cfg.AWSPortal = "https://example.awsapps.com/start"
	in.Cfg.AWS.Links = []config.Link{{Name: "Request", URL: "https://forms.example.com/access"}}
	in.Apps.AWS.At = in.Now
	for i := 0; i < 11; i++ {
		p := fmt.Sprintf("env%d", i)
		fmt.Fprintf(&profiles, "[profile %s]\nsso_session = work\nsso_account_id = %012d\nsso_role_name = ReadOnly\n", p, i+1)
		r := apps.Role{Profile: p, At: in.Now}
		switch {
		case i < 5:
			r.OK = true
		case i < 8:
			r.Err = "NO ACCESS"
		case i == 8:
			r.Err = "CAN'T CHECK"
		case i == 9:
			r.OK = true
			r.At = in.Now.Add(-time.Hour)
		default:
			continue
		}
		in.Apps.AWS.Roles = append([]apps.Role{r}, in.Apps.AWS.Roles...)
	}
	in.Apps.AWS.Roles = append(in.Apps.AWS.Roles, apps.Role{Profile: "removed", OK: true, At: in.Now})
	if err := os.WriteFile(path, []byte(profiles.String()), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", path)
	h := consoleAWS(in)
	if h.Face.State != "5/11 active" || h.Tap.View != "consoleaws" || h.Hold != nil {
		t.Fatalf("home %+v", h)
	}
	in.View = View{Name: "consoleaws"}
	p := Layout(in)
	if p[5].Tap.Kind != "refresh" || p[5].Tap.Text != "aws" || p[6].Tap.URL != in.Cfg.AWSPortal || p[7].Tap.Kind != "sso" || p[8].Tap.URL != in.Cfg.AWS.Links[0].URL {
		t.Fatalf("AWS destinations: %+v", p[5:9])
	}
	for i, tc := range []struct{ id, n, first string }{
		{"active", "5", "000000000001"}, {"denied", "3", "000000000006"}, {"unknown", "3", "000000000009"},
	} {
		k := p[2+i]
		if k.Face.Name != tc.n || k.Tap.ID != tc.id || k.Tap.View != "consoleaws" {
			t.Fatalf("%s: %+v", tc.id, k)
		}
		in.View.ID = k.Tap.ID
		role := Layout(in)[2]
		if role.Tap == nil || role.Tap.URL != in.Cfg.AWSPortal+"/#/console?account_id="+tc.first+"&role_name=ReadOnly" {
			t.Errorf("bad role link for %s: %+v", tc.id, role)
		}
	}
	in.Snap.SSO = in.Now.Add(-time.Minute)
	if k := consoleAWS(in); k.Ident != h.Ident || k.Face.State != "Expired" || k.Face.Lane != face.Stall || k.Tap.View != "consoleaws" {
		t.Fatalf("expired: %+v", k)
	}
	in.Snap.SSOUnsure = true
	in.Apps.AWS.At = in.Now.Add(-time.Hour)
	if k := consoleAWS(in); k.Face.State != "Stale checks" || k.Face.Lane == face.Stall {
		t.Errorf("uncertain %+v", k)
	}
}

func TestConsoleAWSMissingInfo(t *testing.T) {
	in := inp(t, snapOf(), NewMemory())
	in.Cfg.Console = true
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "empty"))
	if k := consoleAWS(in); k.Face.State != "Not set up" || k.Tap.View != "consoleaws" {
		t.Fatal(k)
	}
	in.View = View{Name: "consoleaws"}
	p := Layout(in)
	for _, k := range p[5:8] {
		if k.Tap != nil || k.Face.State == "" {
			t.Errorf("false action %+v", k)
		}
	}
	awsConfig(t)
	in.Cfg.SSOSession = "work"
	if k := consoleAWS(in); k.Face.State != "Unverified" {
		t.Fatalf("unchecked profiles: %+v", k)
	}
	in.View.ID = "unknown"
	if k := Layout(in)[2]; k.Tap != nil || k.Face.State != "No role link" {
		t.Errorf("no portal configured: %+v", k)
	}
}
