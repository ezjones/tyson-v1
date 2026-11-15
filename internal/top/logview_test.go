package top

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ezjones/tyson-loop/internal/cli"
)

func logEntry(i int, repo string) cli.Entry {
	return cli.Entry{At: int64(1000 + i), Loop: "x1", Repo: repo, Step: 1, Who: "implementer", Text: fmt.Sprintf("logline-%03d", i)}
}

func logModel(t *testing.T, n int) Model {
	t.Helper()
	m := New(clientStub(), Options{})
	m, _ = step(t, m, sizeMsg(100, 20))
	var es logsMsg
	for i := 0; i < n; i++ {
		es = append(es, logEntry(i, "r-alpha"))
	}
	m, _ = step(t, m, es)
	m, _ = step(t, m, key("l"))
	return m
}

func TestLogFollows(t *testing.T) {
	m := logModel(t, 40)
	if v := text(m); !strings.Contains(v, "logline-039") || strings.Contains(v, "logline-000") {
		t.Fatalf("log not at the bottom:\n%s", v)
	}
	// At the bottom: a new entry keeps it there.
	m, _ = step(t, m, logMsg(logEntry(40, "r-alpha")))
	if v := text(m); !strings.Contains(v, "logline-040") {
		t.Errorf("did not follow:\n%s", v)
	}
	// Scrolled up: new entries do not move the view.
	for i := 0; i < 5; i++ {
		m, _ = step(t, m, key("k"))
	}
	before := text(m)
	if strings.Contains(before, "logline-040") {
		t.Fatalf("k did not scroll up:\n%s", before)
	}
	m, _ = step(t, m, logMsg(logEntry(41, "r-alpha")))
	m, _ = step(t, m, logMsg(logEntry(42, "r-alpha")))
	if after := text(m); after != before {
		t.Errorf("view moved while scrolled up:\n%s\n---\n%s", before, after)
	}
	// G goes to the bottom and follows again.
	m, _ = step(t, m, key("G"))
	if v := text(m); !strings.Contains(v, "logline-042") {
		t.Errorf("G did not reach the bottom:\n%s", v)
	}
	m, _ = step(t, m, logMsg(logEntry(43, "r-alpha")))
	if v := text(m); !strings.Contains(v, "logline-043") {
		t.Errorf("did not follow after G:\n%s", v)
	}
}

func TestLogMixedAndByProject(t *testing.T) {
	m := logModel(t, 0)
	m, _ = step(t, m, logsMsg{logEntry(1, "r-zeta"), logEntry(2, "r-alpha"), logEntry(3, "r-zeta"), logEntry(4, "r-alpha")})
	idx := func(v, s string) int { return strings.Index(v, s) }
	v := text(m)
	if !(idx(v, "logline-001") < idx(v, "logline-002") && idx(v, "logline-002") < idx(v, "logline-003")) {
		t.Errorf("mixed is not in time order:\n%s", v)
	}
	m, _ = step(t, m, key("m"))
	v = text(m)
	if !(idx(v, "logline-002") < idx(v, "logline-004") && idx(v, "logline-004") < idx(v, "logline-001") && idx(v, "logline-001") < idx(v, "logline-003")) {
		t.Errorf("by project does not group by repo:\n%s", v)
	}
	m, _ = step(t, m, key("esc"))
	if v := text(m); strings.Contains(v, "logline-") {
		t.Errorf("Esc did not leave the log:\n%s", v)
	}
}

func TestLogCleansText(t *testing.T) {
	m := logModel(t, 0)
	e := logEntry(1, "r-alpha")
	e.Text = "evil\x1b]0;x\x07text"
	m, _ = step(t, m, logMsg(e))
	if v := m.View().Content; strings.Contains(v, "\x07") || strings.Contains(v, "\x1b]0") {
		t.Errorf("control characters reached the screen: %q", v)
	}
}
