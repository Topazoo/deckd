//go:build !darwin || !cgo

package apps

import "errors"

// errNoAX is a build that cannot use Accessibility: no Mac, or cgo off. Safari's calls are then not read.
var errNoAX = errors.New("no accessibility in this build")

func axLabels(int, string) ([]string, error) { return nil, errNoAX }

func axPress(int, string, string) error { return errNoAX }
