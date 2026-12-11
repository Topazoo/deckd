//go:build !darwin || !cgo

package apps

// audioInputs cannot say who takes audio input without macOS's list of the processes using audio (macOS 14.2 and
// later, in a build with cgo): ok is false.
func audioInputs() (bundles []string, ok bool) { return nil, false }
