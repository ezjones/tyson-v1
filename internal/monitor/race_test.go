package monitor

import (
	"context"
	"sync"
	"testing"
	"time"
)

// TestReadersDuringPoll runs Snapshot, Loop and Log against Poll under -race.
func TestReadersDuringPoll(t *testing.T) {
	m, _ := legacyRunning(t)
	mon := New(m.roots, m.cache(nil), "")
	ch, unsub := mon.Subscribe()
	defer unsub()
	go func() {
		for range ch {
		}
	}()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, l := range mon.Snapshot() {
					mon.Loop(l.ID, 0)
					mon.Loop(l.ID, 1)
				}
				mon.Log(LogFilter{})
				mon.HC()
			}
		}()
	}
	for i := 0; i < 20; i++ {
		if err := mon.Poll(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
	close(stop)
	wg.Wait()
}
