//go:build !darwin || !cgo

package apps

import "errors"

func SystemAudio(string, string, int) (MacMic, error) { return MacMic{}, errors.New("NO CORE AUDIO") }
