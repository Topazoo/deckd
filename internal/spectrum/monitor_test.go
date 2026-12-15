package spectrum

import (
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// Isolated test oscillations are never saved or sent to an audio device.
func testSignal(bin int, amplitude float64) [size]float32 {
	var samples [size]float32
	for i := range samples {
		samples[i] = float32(amplitude * math.Sin(float64(i*bin)*2*math.Pi/size))
	}
	return samples
}

func TestEveryBandAndDigitalLevels(t *testing.T) {
	for b := 0; b < Bands; b++ {
		center := LowHz * math.Pow(float64(HighHz)/LowHz, (float64(b)+.5)/Bands)
		bin := int(math.Round(center * size / sampleRate))
		samples := testSignal(bin, .5)
		levels, db, peak := analyze(&samples)
		if len(levels) != Bands || levels[b] != slices.Max(levels) || levels[b] < .8 {
			t.Fatalf("bin %d should peak in band %d: %v", bin, b, levels)
		}
		if math.Abs(db+9.0309) > .001 || math.Abs(peak+6.0206) > .001 {
			t.Errorf("wanted −9.03 RMS / −6.02 peak dBFS, got %.3f / %.3f", db, peak)
		}
	}
}

func TestSilenceInvalidSamplesAndClipping(t *testing.T) {
	var samples [size]float32
	samples[0], samples[1] = float32(math.NaN()), float32(math.Inf(-1))
	levels, db, peak := analyze(&samples)
	if db != FloorDB || peak != FloorDB || slices.Max(levels) != 0 || slices.Min(levels) != 0 {
		t.Fatalf("silence had energy %g %g %v", db, peak, levels)
	}
	samples = testSignal(256, 2)
	levels, _, peak = analyze(&samples)
	if peak <= 0 || slices.Max(levels) != 1 || slices.Min(levels) < 0 {
		t.Fatalf("out-of-range signal: peak %g levels %v", peak, levels)
	}
}

type fakeInput struct {
	status                 string
	prompts, opens, closes atomic.Int32
}

func (f *fakeInput) permission(prompt bool) string {
	if prompt {
		f.prompts.Add(1)
	}
	return f.status
}
func (f *fakeInput) open(<-chan struct{}) bool { f.opens.Add(1); return true }
func (*fakeInput) device() string              { return "Test source" }
func (*fakeInput) read(samples *[size]float32) bool {
	*samples = testSignal(64, 1)
	return true
}
func (f *fakeInput) close() { f.closes.Add(1) }

func waitFor(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatal("monitor update timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestConsentIsRequiredAndCancellable(t *testing.T) {
	for _, reason := range []string{"Allow mic", "Mic denied", "Missing usage", "Unsupported"} {
		t.Run(reason, func(t *testing.T) {
			f := &fakeInput{status: reason}
			m := New()
			m.makeInput = func() input { return f }
			if s := m.Snapshot(); s.Active || s.Starting || s.Status != "Off" || f.prompts.Load() != 0 {
				t.Fatal("constructing or inspecting monitor started a session")
			}
			m.Start()
			waitFor(t, func() bool { return m.Snapshot().Status == reason })
			if s := m.Snapshot(); s.Active || s.Starting != (reason == "Allow mic") {
				t.Fatalf("bad permission state %+v", s)
			}
			m.Stop()
			m.serial.Lock()
			defer m.serial.Unlock()
			if f.opens.Load() != 0 || f.prompts.Load() != 1 || m.Snapshot().Status != "Off" {
				t.Fatal("unauthorized input or a late permission callback")
			}
		})
	}
}

func TestLiveSnapshotAndStopUseOnlyFakeInput(t *testing.T) {
	f := &fakeInput{}
	m := New()
	m.makeInput = func() input { return f }
	defer m.Stop()
	m.Start()
	m.Start()
	waitFor(t, func() bool { return m.Snapshot().Active })
	s := m.Snapshot()
	if s.Status != "Live" || s.Device != "Test source" || s.Starting || len(s.Levels) != Bands {
		t.Fatalf("bad reading %+v", s)
	}
	s.Levels[0] = -1
	if m.Snapshot().Levels[0] < 0 {
		t.Fatal("snapshot returned a shared spectrum")
	}
	m.Stop()
	waitFor(t, func() bool { return f.closes.Load() == 1 })
	if s := m.Snapshot(); s.Active || s.Starting || s.Levels != nil || s.Device != "" || s.Status != "Off" || f.opens.Load() != 1 {
		t.Fatalf("session leaked after stopping: %+v", s)
	}
}
