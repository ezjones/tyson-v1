package monitor

import (
	"testing"
	"time"
)

func TestLoopIDFromInfo(t *testing.T) {
	f := newHCFixture(t)
	mon := New(f.m.roots, f.m.cache(nil), f.sock)
	mon.every = time.Hour
	cancel := runMonitor(t, mon)
	waitFor(t, "first poll", func() bool { return mon.polls.Load() >= 1 })
	loops := mon.Snapshot()
	cancel()
	if len(loops) != 1 || loops[0].LoopID != "shimmer-canvas" {
		t.Fatalf("loops = %+v", loops)
	}
}
