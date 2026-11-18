package board

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// editRunner wraps fake: it records `gh project item-edit` calls and, like GitHub, then serves the item with
// its new status.
type editRunner struct {
	*fake
	mu2   sync.Mutex
	edits [][]string
	err   error
}

func (e *editRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if len(args) >= 2 && args[0] == "project" && args[1] == "item-edit" {
		e.mu2.Lock()
		defer e.mu2.Unlock()
		e.edits = append(e.edits, append([]string{}, args...))
		if e.err != nil {
			return nil, e.err
		}
		id := argAfter(args, "--id")
		if n, ok := e.fake.single[id]; ok {
			n["fieldValueByName"] = obj{"name": "Done"}
		}
		return nil, nil
	}
	return e.fake.Run(ctx, args...)
}

func argAfter(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func moveFixture(t *testing.T) (*Poller, *editRunner) {
	t.Helper()
	f := newFake()
	f.pages["o/1"] = [][]obj{{node("I1", 5, "OPEN", "Ready", time.Time{}, "b")}}
	f.single["I1"] = node("I1", 5, "OPEN", "Ready", time.Time{}, "b")
	er := &editRunner{fake: f}
	c := &clock{t: t0}
	p := New(er, c.now, []Board{b("o", 1)})
	p.Poll(context.Background())
	if len(p.Snapshot().Items) != 1 {
		t.Fatal("fixture did not load")
	}
	return p, er
}

func TestMoveArgvExactAndRefetch(t *testing.T) {
	p, er := moveFixture(t)
	it, err := p.Move(context.Background(), "o/1", "I1", "Done")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"project", "item-edit", "--id", "I1", "--project-id", "PVT_o/1", "--field-id", "FLD_status",
		"--single-select-option-id", "o3"}
	if len(er.edits) != 1 || !reflect.DeepEqual(er.edits[0], want) {
		t.Fatalf("argv = %v, want %v", er.edits, want)
	}
	if it.Status != "Done" || p.Snapshot().Items[0].Status != "Done" {
		t.Fatalf("not refetched: %+v / %+v", it, p.Snapshot().Items)
	}
}

func TestMoveUnknownsMakeNoGhCall(t *testing.T) {
	p, er := moveFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		board, item, status string
		want                error
	}{
		{"nope/9", "I1", "Done", ErrUnknownBoard},
		{"o/1", "I1", "Nonsense", ErrUnknownStatus},
		{"o/1", "I1", "--id=x", ErrUnknownStatus},
		{"o/1", "I_missing", "Done", ErrUnknownItem},
	} {
		if _, err := p.Move(ctx, c.board, c.item, c.status); !errors.Is(err, c.want) {
			t.Errorf("%v: err = %v, want %v", c, err, c.want)
		}
	}
	if len(er.edits) != 0 {
		t.Fatalf("gh was called: %v", er.edits)
	}
}

func TestMoveGhFailure(t *testing.T) {
	p, er := moveFixture(t)
	er.err = errors.New("exit status 1")
	_, err := p.Move(context.Background(), "o/1", "I1", "Done")
	if !errors.Is(err, ErrGH) || !strings.Contains(err.Error(), "exit status 1") {
		t.Fatalf("err = %v", err)
	}
	if p.Snapshot().Items[0].Status != "Ready" {
		t.Fatal("snapshot changed on failure")
	}
}
