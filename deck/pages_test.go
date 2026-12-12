package deck

import (
	"fmt"
	"strings"
	"testing"
)

// Only the pages drawn most lately keep their keys' presses: a page for one of many things left an entry for each one
// ever opened.
func TestOnlyThePagesDrawnLatelyKeepTheirPresses(t *testing.T) {
	press := func() string { return "" }
	for i := 0; i < maxPageOwners+8; i++ {
		own(fmt.Sprintf("page:test-many:%d", i), []Key{{Title: "X", OnPress: press}}, []string{"x"})
	}
	handlers.Lock()
	defer handlers.Unlock()
	pages := 0
	for o := range handlers.drawn {
		if strings.HasPrefix(o, "page:") {
			pages++
		}
	}
	last := fmt.Sprintf("page:test-many:%d", maxPageOwners+7)
	_, firstKept := handlers.drawn["page:test-many:0"]
	_, firstPress := handlers.by["page:test-many:0\x00x"]
	_, lastKept := handlers.drawn[last]
	_, lastPress := handlers.by[last+"\x00x"]
	if pages > maxPageOwners || firstKept || firstPress || !lastKept || !lastPress {
		t.Fatalf("%d pages kept; the first kept %v (press %v), the last kept %v (press %v)", pages, firstKept, firstPress,
			lastKept, lastPress)
	}
}
