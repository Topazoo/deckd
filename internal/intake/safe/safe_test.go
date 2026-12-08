package safe

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// A panic costs only its unit: Do reports it, counts it for its stage, and
// logs its stack without its value, which may quote what was being read.
func TestAPanicCostsOnlyItsUnit(t *testing.T) {
	Lenient(t)
	var log bytes.Buffer
	SetLog(&log)
	t.Cleanup(func() { SetLog(nil) })
	before := Counts()["test-stage"]
	secret := "Bearer do-not-print-me"
	if Do("test-stage", func() { panic(errors.New(secret)) }) {
		t.Fatal("a unit that panicked reported done")
	}
	if !Do("test-stage", func() {}) {
		t.Fatal("a unit that finished reported a panic")
	}
	if got := Counts()["test-stage"]; got != before+1 {
		t.Errorf("counted %d, want %d", got, before+1)
	}
	if strings.Contains(log.String(), secret) {
		t.Errorf("the log quotes the panic's value:\n%s", log.String())
	}
	if !strings.Contains(log.String(), "test-stage panicked") || !strings.Contains(log.String(), "goroutine") {
		t.Errorf("the log lacks the stage or the stack:\n%s", log.String())
	}
}

// Under go test a panic goes on unless the test asked for leniency.
func TestAPanicGoesOnUnderTest(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("the panic stopped at Do under go test")
		}
	}()
	SetLog(&bytes.Buffer{})
	t.Cleanup(func() { SetLog(nil) })
	Do("test-strict", func() { panic("a bug") })
}
