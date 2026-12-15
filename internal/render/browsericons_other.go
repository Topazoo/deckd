//go:build !darwin || !cgo

package render

func browserPNG(string) []byte { return nil }
