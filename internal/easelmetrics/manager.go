package easelmetrics

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

const (
	maxSubscriptions = 3
	subscriptionLife = 15 * time.Minute
	refreshEvery     = time.Minute
)

type subscription struct {
	cancel  context.CancelFunc
	reading easel.Reading
}

// Manager has no work until a physical hold starts a subscription. A key
// includes the metric definition, so a new agent revision cannot retarget
// an existing subscription by reusing a node ID.
type Manager struct {
	ctx      context.Context
	kick     func()
	read     func(context.Context, easel.Metric, time.Time) (easel.Series, error)
	slots    chan struct{}
	mu       sync.Mutex
	active   map[string]*subscription
	rejected string
}

func New(ctx context.Context, kick func()) *Manager {
	return &Manager{ctx: ctx, kick: kick, read: Read, slots: make(chan struct{}, maxSubscriptions), active: make(map[string]*subscription)}
}

// Start is idempotent. Redrawing a node must never extend the consent period.
func (m *Manager) Start(key string, metric easel.Metric) {
	if key == "" || Validate(metric) != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	if m.ctx.Err() != nil || m.active[key] != nil {
		return
	}
	if len(m.active) >= maxSubscriptions {
		m.rejected = key
		return
	}
	metric.Dimensions = maps.Clone(metric.Dimensions)
	// Keep a wall-time deadline as well as the context timer so a sleeping
	// Mac cannot resume a subscription beyond its approved interval.
	until := time.Now().Round(0).Add(subscriptionLife)
	ctx, cancel := context.WithDeadline(m.ctx, until)
	s := &subscription{cancel: cancel, reading: easel.Reading{Series: easel.Series{Status: "Reading"}, Until: until}}
	m.active[key] = s
	go m.poll(ctx, key, metric, s, until)
}

func (m *Manager) poll(ctx context.Context, key string, metric easel.Metric, s *subscription, until time.Time) {
	tick := time.NewTicker(refreshEvery)
	defer tick.Stop()
	defer func() {
		m.mu.Lock()
		current := m.active[key] == s
		if current {
			m.remove(key)
		}
		m.mu.Unlock()
		if current && m.kick != nil && m.ctx.Err() == nil {
			m.kick()
		}
	}()
	for {
		// Canceled children may still be winding down. Never start more
		// than three CLIs, even during rapid stop/restart sequences.
		select {
		case <-ctx.Done():
			return
		case m.slots <- struct{}{}:
		}
		now := time.Now()
		if ctx.Err() != nil || !now.Before(until) {
			<-m.slots
			return
		}
		data, err := m.read(ctx, metric, now)
		<-m.slots
		if err != nil && data.Status == "" {
			data = easel.Series{Status: "Read failed"}
		}
		m.mu.Lock()
		if ctx.Err() != nil || m.active[key] != s || !time.Now().Before(until) {
			m.mu.Unlock()
			return
		}
		s.reading.Series = data
		m.mu.Unlock()
		if m.kick != nil {
			m.kick()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// All removal paths invalidate the subscription identity and cancel the
// context before releasing the mutex. None wait on I/O.
func (m *Manager) remove(key string) {
	if s := m.active[key]; s != nil {
		delete(m.active, key)
		s.cancel()
		m.rejected = ""
	}
	if key == m.rejected {
		m.rejected = ""
	}
}
func (m *Manager) prune() {
	now := time.Now()
	for key, s := range m.active {
		if m.ctx.Err() != nil || !now.Before(s.reading.Until) {
			m.remove(key)
		}
	}
}
func (m *Manager) Stop(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.remove(key)
}
func (m *Manager) Retain(allowed map[string]bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.active {
		if !allowed[key] {
			m.remove(key)
		}
	}
	if !allowed[m.rejected] {
		m.rejected = ""
	}
}

func (m *Manager) Snapshot() map[string]easel.Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune()
	if len(m.active) == 0 {
		return nil
	}
	out := make(map[string]easel.Reading, len(m.active))
	for key, s := range m.active {
		r := s.reading
		r.Series.Values = slices.Clone(r.Series.Values)
		if r.Series.Status == "" && time.Since(r.Series.At) > maxAge {
			r.Series.Status = "Stale"
		}
		out[key] = r
	}
	if m.rejected != "" {
		out[m.rejected] = easel.Reading{Series: easel.Series{Status: "Limit 3"}}
	}
	return out
}
