package top

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestLayoutWide(t *testing.T) {
	m := openDetail(t, 140, 40, 8, false)
	ls := plain(m)
	if len(ls) != 40 {
		t.Fatalf("%d lines, want 40", len(ls))
	}
	col := -1
	for i, l := range ls {
		k := strings.Index(l, "│")
		if k < 0 {
			t.Fatalf("line %d has no divider: %q", i, l)
		}
		if c := lipgloss.Width(l[:k]); col < 0 {
			col = c
		} else if c != col {
			t.Errorf("line %d divider at %d, want %d", i, c, col)
		}
		if lipgloss.Width(l) > 140 {
			t.Errorf("line %d wider than 140", i)
		}
	}
	if col != 140*55/100 {
		t.Errorf("divider at %d, want %d", col, 140*55/100)
	}
	v := text(m)
	for _, want := range []string{"r-alpha", "r-beta", "need you", "INSIDE THIS STEP", "feedline-007"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in:\n%s", want, v)
		}
	}
}

func TestLayoutNarrow(t *testing.T) {
	m := openDetail(t, 60, 30, 8, false)
	v := text(m)
	if !strings.Contains(v, "r-beta") || strings.Contains(v, "INSIDE THIS STEP") || strings.Contains(v, "│") {
		t.Errorf("narrow list shows a second pane or lacks the list:\n%s", v)
	}
	m, _ = step(t, m, key("enter"))
	v = text(m)
	if !strings.Contains(v, "INSIDE THIS STEP") || strings.Contains(v, "r-beta") {
		t.Errorf("Enter did not open the detail alone:\n%s", v)
	}
	m, _ = step(t, m, key("esc"))
	v = text(m)
	if !strings.Contains(v, "r-beta") || strings.Contains(v, "INSIDE THIS STEP") {
		t.Errorf("Esc did not return to the list:\n%s", v)
	}
}

func TestViewTinyDetailAndLog(t *testing.T) {
	for _, sz := range [][2]int{{1, 1}, {20, 5}, {3, 40}, {119, 8}, {120, 3}, {200, 1}} {
		for _, k := range []string{"", "enter", "l"} {
			m := openDetail(t, sz[0], sz[1], 30, false)
			if k != "" {
				m, _ = step(t, m, key(k))
			}
			ls := strings.Split(m.View().Content, "\n")
			if len(ls) > sz[1] {
				t.Errorf("%v %q: %d lines", sz, k, len(ls))
			}
			for _, l := range plain(m) {
				if lipgloss.Width(l) > sz[0] {
					t.Errorf("%v %q: line wider than width: %q", sz, k, l)
				}
			}
		}
	}
}
