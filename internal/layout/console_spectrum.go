package layout

import (
	"fmt"

	"github.com/topazoo/deckd/internal/face"
	"github.com/topazoo/deckd/internal/spectrum"
)

func spectrumKey() Key {
	return hubKey("consolespectrum", "waveform", "Spectrum", "Mic · 20 bands", face.Work)
}

func spectrumPage(in Input) [N]Key {
	var k [N]Key
	s, present := in.Ext["spectrum"].(spectrum.Snapshot)
	k[0] = backKey()
	name := audioDevice(firstNonEmpty(s.Device, in.Apps.MacMic.InputName, "Mac input"))
	k[1] = flatKey("mac-input", "Input", name, face.Quiet, "spectrum:device")
	k[2] = flatKey("waveform", "Spectrum", firstNonEmpty(s.Status, "Off"), face.Work, "spectrum:status")
	k[3] = flatKey("gauge", "Peak", "— dBFS", face.Quiet, "spectrum:peak")
	if s.Active {
		k[2].Face.Name = "RMS"
		k[2].Face.State = fmt.Sprintf("%.0f dBFS", s.DB)
		k[3].Face.State = fmt.Sprintf("%.0f dBFS", s.Peak)
		if s.Peak >= -1 {
			k[3].Face.Lane = face.Stall
		}
	}
	k[4] = Key{Face: face.Key{Kind: face.Tile, Icon: "microphone", Name: "Start mic", State: "Hold 1s", Lane: face.Turn}, Tap: &Action{Kind: "say", Lines: []string{"LOCAL ONLY", "HOLD TO START", "EXIT STOPS"}}, Hold: &Action{Kind: "spectrum", Text: "start", Label: "start local input meter"}, HoldMs: 1000, Ident: "spectrum:start"}
	if !present || s.Status == "Preview" || s.Status == "In call" {
		k[4] = flatKey("lock", "Mic off", firstNonEmpty(s.Status, "Preview"), face.Quiet, "spectrum:unavailable")
	}
	if s.Starting || s.Active {
		k[4] = Key{Face: face.Key{Kind: face.Tile, Icon: "x-circle", Name: "Stop mic", State: "Tap to end", Lane: face.Turn}, Tap: &Action{Kind: "spectrum", Text: "stop", Label: "stop input meter"}, Ident: "spectrum:stop"}
	}
	if !s.Active {
		for i, row := range [5][3]string{{"broadcast", "Source", "Mac input"}, {"sliders", "Bands", "60 Hz – 16 kHz"}, {"gauge", "Analysis", "In memory"}, {"lock", "Recording", "None"}, {"arrow-left", "Exit", "Stops mic"}} {
			k[5:10][i] = flatKey(row[0], row[1], row[2], face.Quiet, "meter:"+itoa(i))
		}
	}
	levels := s.Levels
	if !s.Active || len(levels) != 20 {
		levels = make([]float64, 20)
	}
	rows := 1
	if s.Active {
		rows = 2
	}
	for i := 0; i < 5*rows; i++ {
		f := face.Key{Kind: face.Levels, Console: true, Levels: levels, Wide: 5, Tall: rows, Col: i % 5, Row: i / 5, HoldPeaks: true, Segments: true, Colors: []string{"#1857bf", "#00ddfc", "#65fcce", "#fff154", "#ff4a63"}}
		if s.Active {
			f.Anim = "spectrum"
			f.Fps = min(in.Cfg.Frames(), 20)
		}
		if i/5 == rows-1 {
			f.State = []string{"Bass", "Low mids", "Mids", "Presence", "Highs"}[i%5]
		}
		k[15-5*rows+i] = Key{Face: f, Ident: "spectrum:band:" + itoa(i)}
	}
	return k
}
