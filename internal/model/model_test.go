package model

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
)

func keysOf(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func want(s ...string) []string {
	sort.Strings(s)
	return s
}

func TestLoopJSONKeys(t *testing.T) {
	l := Loop{ID: "shimmer/canvas", Repo: "shimmer", Scope: "canvas", State: "running", Item: "shimmer#29",
		Title: "x", Phase: "p", Step: 3, Since: 1, Run: "r", Up: "1m", Steps: []Step{{N: 1, Item: "shimmer#27", What: "w", End: "ok"}}}
	if got, w := keysOf(t, l), want("id", "repo", "scope", "state", "item", "title", "phase", "step", "since", "run", "up", "cost", "restarts", "steps"); !reflect.DeepEqual(got, w) {
		t.Fatalf("loop keys %v want %v", got, w)
	}
	if got, w := keysOf(t, l.Steps[0]), want("n", "item", "what", "end", "mins", "cost"); !reflect.DeepEqual(got, w) {
		t.Fatalf("step keys %v want %v", got, w)
	}
	end := LogEntry{At: 5, Loop: "a/b", Repo: "a", Scope: "b", Step: 1, Marker: "ok", Item: "a#1", What: "w", Desc: "d"}
	if got, w := keysOf(t, end), want("at", "loop", "repo", "scope", "step", "marker", "item", "what", "desc", "mins", "cost"); !reflect.DeepEqual(got, w) {
		t.Fatalf("end marker keys %v want %v", got, w)
	}
	line := LogEntry{At: 5, Loop: "a/b", Repo: "a", Scope: "b", Step: 1, Who: "coordinator", Kind: "Read", Text: "t"}
	if got, w := keysOf(t, line), want("at", "loop", "repo", "scope", "step", "who", "kind", "text"); !reflect.DeepEqual(got, w) {
		t.Fatalf("line keys %v want %v", got, w)
	}
}

func TestIssueLastOrder(t *testing.T) {
	i := Issue{Ref: "a#1", Last: Last{When: "2h ago", Who: "loop", Text: "step 3 failed"},
		Accept: []Criterion{{Done: true, Text: "a"}, {Text: "b"}}}
	b, _ := json.Marshal(i)
	var m map[string]json.RawMessage
	_ = json.Unmarshal(b, &m)
	if string(m["last"]) != `["2h ago","loop","step 3 failed"]` {
		t.Fatalf("last %s", m["last"])
	}
	if string(m["accept"]) != `[[true,"a"],[false,"b"]]` {
		t.Fatalf("accept %s", m["accept"])
	}
	b, _ = json.Marshal(Issue{Ref: "a#1"})
	_ = json.Unmarshal(b, &m)
	if string(m["last"]) != `[null,null,null]` {
		t.Fatalf("empty last %s", m["last"])
	}
	if string(m["labels"]) != `[]` || string(m["accept"]) != `[]` {
		t.Fatalf("nil slices: %s %s", m["labels"], m["accept"])
	}
}
