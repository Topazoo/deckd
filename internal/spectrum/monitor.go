// Package spectrum measures the default microphone in memory during an explicit
// monitoring session. Constructing a monitor or reading it never opens a device.
package spectrum

import (
	"slices"
	"sync"
	"time"
)

type Snapshot struct {
	Active, Starting bool
	Status, Device   string
	Levels           []float64 // 20 logarithmic bands, low to high, scaled to [0,1]
	DB, Peak         float64   // RMS and sample peak in dBFS, bottoming at FloorDB
}

type input interface {
	permission(prompt bool) string // empty if authorized
	open(stop <-chan struct{}) bool
	device() string
	read(*[size]float32) bool
	close()
}

type Monitor struct {
	mu        sync.Mutex
	serial    sync.Mutex // close the previous input before opening another
	stop      chan struct{}
	snap      Snapshot
	makeInput func() input
}

func idle(status string) Snapshot {
	return Snapshot{Status: status, DB: FloorDB, Peak: FloorDB}
}

func New() *Monitor {
	return &Monitor{snap: idle("Off"), makeInput: newInput}
}

func (m *Monitor) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.snap
	v.Levels = slices.Clone(v.Levels)
	return v
}

// Start is only for the user's Start key. It may ask macOS for consent.
func (m *Monitor) Start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop != nil {
		return
	}
	m.snap = idle("Starting")
	m.snap.Starting = true
	m.stop = make(chan struct{})
	go m.run(m.stop)
}

// Stop cancels even a pending permission request. The input worker owns native
// teardown, so the device and drawing loops never wait for Core Audio.
func (m *Monitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stop != nil {
		close(m.stop)
		m.stop = nil
	}
	m.snap = idle("Off")
}

func (m *Monitor) run(stop chan struct{}) {
	m.serial.Lock()
	defer m.serial.Unlock()
	publish := func(s Snapshot) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.stop == stop {
			m.snap = s
			if !s.Starting && !s.Active {
				m.stop = nil
			}
		}
	}
	in := m.makeInput()
	for prompt := true; ; prompt = false {
		select {
		case <-stop:
			return
		default:
		}
		status := in.permission(prompt)
		if status == "" {
			break
		}
		if status != "Allow mic" {
			publish(idle(status))
			return
		}
		waiting := idle(status)
		waiting.Starting = true
		publish(waiting)
		select {
		case <-stop:
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	select {
	case <-stop:
		return
	default:
	}
	if !in.open(stop) {
		publish(idle("No input"))
		return
	}
	defer in.close()
	var samples [size]float32
	defer clear(samples[:])
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	device := in.device()
	last, checked := time.Now(), time.Now()
	for {
		select {
		case <-stop:
			return
		case now := <-tick.C:
			if now.Sub(checked) >= time.Second {
				if reason := in.permission(false); reason != "" {
					publish(idle(reason))
					return
				}
				device, checked = in.device(), now
			}
			if !in.read(&samples) {
				if now.Sub(last) > 2*time.Second {
					publish(idle("Input stopped"))
					return
				}
				continue
			}
			last = now
			levels, db, peak := analyze(&samples)
			publish(Snapshot{Active: true, Status: "Live", Device: device, Levels: levels, DB: db, Peak: peak})
		}
	}
}
