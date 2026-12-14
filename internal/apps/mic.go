package apps

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// The Mac's microphone level, for a mute key that works with any call app (a Slack huddle, the Teams app, a call the
// deck does not know): the input volume through AppleScript's standard additions, which need no permission because
// no app is asked anything.

// MacMic is the Mac's input level at the last read.
type MacMic struct {
	DeviceID                   string `json:"-"`
	MuteWritable, GainWritable bool
	InputMute, OutputMute      string
	InputName, OutputName      string
	OutputKnown                bool
	OutputVolume               int
	Observed                   time.Time `json:"-"`
	Volume                     int       `json:"volume"` // 0 to 100; 0 is muted
	Known                      bool      `json:"known"`  // false: no input device, or the read failed
}

const micEvery = 10 * time.Second

const micRead = "input volume of (get volume settings)"

// readMic reads the input level; it reports whether it changed.
func (p *Poller) readMic(ctx context.Context) bool {
	var m MacMic
	if p.cfg.Console {
		m, _ = SystemAudio("", "", 0)
		m.Observed = p.now()
	} else {
		m, _ = ReadMic(ctx, p.run)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.st.MacMic
	p.st.MacMic = m
	prev.Observed = m.Observed
	return prev != m
}

// ReadMic reads the Mac's input level.
func ReadMic(ctx context.Context, run Runner) (MacMic, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := run(ctx, osascript, "-e", micRead)
	if err != nil {
		return MacMic{}, err
	}
	return micOf(out)
}

// SetMic sets the input level (0 mutes) and reads it back: a mute must read 0, any other level more than 0.
func SetMic(ctx context.Context, run Runner, v int) (MacMic, error) {
	if v < 0 || v > 100 {
		return MacMic{}, errors.New("a level is 0 to 100")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := run(ctx, osascript, "-e", "set volume input volume "+strconv.Itoa(v), "-e", micRead)
	if err != nil {
		return MacMic{}, err
	}
	m, err := micOf(out)
	if err == nil && (v == 0) != (m.Volume == 0) { // some inputs round a level: muted or not is what counts
		err = errors.New("the level did not change")
	}
	return m, err
}

// micOf reads osascript's answer: a number, or "missing value" when there is no input device.
func micOf(out []byte) (MacMic, error) {
	v, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || v < 0 || v > 100 {
		return MacMic{}, errors.New("no input level")
	}
	return MacMic{Volume: v, Known: true}, nil
}
