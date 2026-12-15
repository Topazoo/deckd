//go:build !darwin || !cgo

package spectrum

type unsupported struct{}

func newInput() input                         { return unsupported{} }
func (unsupported) permission(bool) string    { return "Unsupported" }
func (unsupported) open(<-chan struct{}) bool { return false }
func (unsupported) device() string            { return "" }
func (unsupported) read(*[size]float32) bool  { return false }
func (unsupported) close()                    {}
