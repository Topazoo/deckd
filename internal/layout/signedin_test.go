package layout

import (
	"strings"
	"testing"
	"time"

	"github.com/topazoo/deckd/internal/config"
)

// The AWS page's title says SIGNED IN without a time. The time it gave was the cached access token's end, which the
// AWS CLI renews each hour while the sign-in lasts, so SIGNED IN TILL 10:15AM moved on to 11:15AM and never named
// the sign-in's end (that is not in the cache: the session length is the organisation's setting).
func TestTheAWSPageNamesNoSignInEnd(t *testing.T) {
	awsConfig(t)
	x := inp(t, snapOf(), NewMemory())
	x.Cfg = testCfg(t, config.Config{SSOSession: "work", AWSPortal: "https://example.awsapps.com/start"})
	x.Snap.SSO = t0.Add(40 * time.Minute)
	x.View = View{Name: "aws"}
	title := Layout(x)[1]
	if title.Face.State != "SIGNED IN" || strings.Contains(strings.Join(title.Face.Lines, " "), "TILL") {
		t.Fatalf("the AWS page's title: %+v", title.Face)
	}
}
