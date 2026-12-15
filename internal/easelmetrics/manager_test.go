package easelmetrics

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/topazoo/deckd/internal/easel"
)

func TestManagerLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var reads, kicks atomic.Int32
		m := New(ctx, func() { kicks.Add(1) })
		m.read = func(_ context.Context, metric easel.Metric, now time.Time) (easel.Series, error) {
			id := reads.Add(1)
			if metric.Dimensions["ApiName"] != "service" {
				t.Error("subscription retained a caller-owned map")
			}
			return easel.Series{Values: []float64{float64(id)}, At: now, Unit: "Count"}, nil
		}
		bad := testMetric()
		bad.Profile = ""
		m.Start("unapproved", bad)
		synctest.Wait()
		if reads.Load() != 0 || kicks.Load() != 0 || len(m.Snapshot()) > 0 {
			t.Fatal("started without valid subscription")
		}
		metric := testMetric()
		m.Start("one", metric)
		metric.Dimensions["ApiName"] = "changed"
		synctest.Wait()
		s := m.Snapshot()["one"]
		if time.Until(s.Until) != 15*time.Minute || reads.Load() != 1 || kicks.Load() != 1 || s.Series.Values[0] != 1 {
			t.Fatal("initial read", s, reads.Load(), kicks.Load())
		}
		s.Series.Values[0] = 1234
		if m.Snapshot()["one"].Series.Values[0] != 1 {
			t.Fatal("mutable snapshot")
		}
		time.Sleep(59 * time.Second)
		synctest.Wait()
		if reads.Load() != 1 {
			t.Fatal("read early")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		m.Start("one", testMetric())
		if reads.Load() != 2 || !m.Snapshot()["one"].Until.Equal(s.Until) {
			t.Fatal("redraw extended consent")
		}
		time.Sleep(14 * time.Minute)
		synctest.Wait()
		if len(m.Snapshot()) != 0 || reads.Load() != 15 {
			t.Fatal("subscription did not expire", reads.Load())
		}
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if reads.Load() != 15 {
			t.Fatal("read after expiry", reads.Load())
		}
	})
}

func TestManagerRetainAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var starts, canceled atomic.Int32
		m := New(ctx, nil)
		m.read = func(ctx context.Context, _ easel.Metric, _ time.Time) (easel.Series, error) {
			starts.Add(1)
			<-ctx.Done()
			canceled.Add(1)
			return easel.Series{}, ctx.Err()
		}
		for _, key := range []string{"A", "B", "C", "D"} {
			m.Start(key, testMetric())
		}
		synctest.Wait()
		if starts.Load() != 3 || m.Snapshot()["D"].Series.Status != "Limit 3" || !m.Snapshot()["D"].Until.IsZero() {
			t.Fatal("subscription cap")
		}
		m.Stop("B")
		if len(m.Snapshot()) != 2 {
			t.Fatal("stop did not remove immediately")
		}
		m.Retain(map[string]bool{"A": true, "C": false})
		if len(m.Snapshot()) != 1 || m.Snapshot()["A"].Series.Status != "Reading" {
			t.Fatal("retained wrong keys")
		}
		synctest.Wait()
		if canceled.Load() != 2 {
			t.Fatal("readers still active after cancellation")
		}
		m.Retain(nil)
		if len(m.Snapshot()) != 0 {
			t.Fatal("nil retain must clear all")
		}
		synctest.Wait()
		if canceled.Load() != 3 {
			t.Fatal("nil retain did not cancel CLI")
		}
		m.Start("A", testMetric())
		synctest.Wait()
		cancel()
		synctest.Wait()
		m.Start("B", testMetric())
		synctest.Wait()
		if canceled.Load() != 4 || starts.Load() != 4 || len(m.Snapshot()) != 0 {
			t.Fatal("parent canceled")
		}
	})
}

func TestManagerLateResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := New(t.Context(), nil)
		defer m.Retain(nil)
		old := make(chan struct{})
		var count atomic.Int32
		m.read = func(_ context.Context, _ easel.Metric, now time.Time) (easel.Series, error) {
			id := count.Add(1)
			if id == 1 {
				<-old
			}
			if id == 3 {
				return easel.Series{}, errors.New("sensitive diagnostic")
			}
			return easel.Series{At: now, Values: []float64{float64(id)}}, nil
		}
		m.Start("A", testMetric())
		synctest.Wait()
		m.Stop("A")
		m.Start("A", testMetric())
		synctest.Wait()
		close(old)
		synctest.Wait()
		if got := m.Snapshot()["A"].Series.Values; len(got) != 1 || got[0] != 2 {
			t.Fatal("replaced result overwritten", got)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := m.Snapshot()["A"].Series; got.Status != "Read failed" || len(got.Values) != 0 {
			t.Fatal("stale result or diagnostic leaked", got)
		}
	})
}
