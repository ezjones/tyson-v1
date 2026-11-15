package monitor

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/model"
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

func TestLoopRunnerField(t *testing.T) {
	f := newHCFixture(t)
	f.m.write(filepath.Join(f.m.roots.StateDir, "loops", f.id, "start.json"),
		`{"id":"shimmer-canvas","repo":"shimmer","repoDir":"`+f.m.roots.GitRepos+`/shimmer","scope":"canvas","family":"shared","started":"2026-11-14T12:00:00-05:00","terminal":"t7","runner":"tmux"}`)
	mon := New(f.m.roots, f.m.cache(nil), f.sock)
	mon.every = time.Hour
	cancel := runMonitor(t, mon)
	waitFor(t, "first poll", func() bool { return mon.polls.Load() >= 1 })
	loops := mon.Snapshot()
	cancel()
	if len(loops) != 1 || loops[0].Runner != "tmux" {
		t.Fatalf("loops = %+v", loops)
	}
	b, _ := json.Marshal(loops[0])
	if !strings.Contains(string(b), `"runner":"tmux"`) {
		t.Errorf("json = %s", b)
	}
	b, _ = json.Marshal(model.Loop{})
	if strings.Contains(string(b), "runner") {
		t.Errorf("empty runner must be omitted: %s", b)
	}
}
