package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func j(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func ts(min int) string {
	return time.Date(2026, 11, 14, 15, min, 0, 0, time.UTC).Format("2006-01-02T15:04:05.000Z")
}

func assistantText(min int, model, text string) string {
	return j(map[string]any{"type": "assistant", "timestamp": ts(min), "message": map[string]any{
		"model": model, "role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}})
}

func assistantTool(min int, model, id, name string, input map[string]any) string {
	return j(map[string]any{"type": "assistant", "timestamp": ts(min), "message": map[string]any{
		"model": model, "role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}}}})
}

func toolResult(min int, id, content string) string {
	return j(map[string]any{"type": "user", "timestamp": ts(min), "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}}}})
}

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func TestReadIncremental(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	l1 := assistantText(1, "claude-opus-5-5", "hello there")
	l2 := assistantTool(2, "claude-opus-5-5", "t1", "Read", map[string]any{"file_path": "/x/a.go"})
	l3 := assistantTool(3, "claude-opus-5-5", "t2", "Bash", map[string]any{"command": "ls"})
	appendFile(t, p, l1+"\n"+l2+"\n"+l3[:20])
	lines, _, next, err := Read(p, 0, "coord", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("got %d lines: %+v", len(lines), lines)
	}
	if lines[0].Kind != "say" || lines[0].Text != "hello there" || lines[0].Who != "coord" {
		t.Fatalf("line0 %+v", lines[0])
	}
	if lines[1].Kind != "Read" || lines[1].Text != "/x/a.go" {
		t.Fatalf("line1 %+v", lines[1])
	}
	if !lines[0].At.Equal(time.Date(2026, 11, 14, 15, 1, 0, 0, time.UTC)) {
		t.Fatalf("At %v", lines[0].At)
	}
	if next != int64(len(l1)+len(l2)+2) {
		t.Fatalf("next %d", next)
	}
	// Nothing new: no lines, same offset.
	lines, _, n2, err := Read(p, next, "coord", nil)
	if err != nil || len(lines) != 0 || n2 != next {
		t.Fatalf("idle read: %v %v %d", err, lines, n2)
	}
	appendFile(t, p, l3[20:]+"\n")
	lines, _, next2, err := Read(p, next, "coord", nil)
	if err != nil || len(lines) != 1 || lines[0].Kind != "Bash" || lines[0].Text != "ls" {
		t.Fatalf("completed: %v %+v", err, lines)
	}
	if next2 <= next {
		t.Fatalf("offset did not advance: %d", next2)
	}
}

func TestToolOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	appendFile(t, p, assistantText(1, "m", "starting")+"\n"+
		assistantTool(2, "claude-opus-5-5", "t1", "Bash", map[string]any{"command": "go test ./..."})+"\n")
	_, act, _, err := Read(p, 0, "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !act.ToolOpen || act.Tool != "Bash" || act.Summary != "go test ./..." || act.Tools != 1 {
		t.Fatalf("open: %+v", act)
	}
	if act.Model != "claude-opus-5-5" {
		t.Fatalf("model %q", act.Model)
	}
	if !act.Last.Equal(time.Date(2026, 11, 14, 15, 2, 0, 0, time.UTC)) {
		t.Fatalf("last %v", act.Last)
	}
	appendFile(t, p, toolResult(3, "t1", "SECRET OUTPUT")+"\n")
	_, act, _, err = Read(p, 0, "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if act.ToolOpen {
		t.Fatalf("closed tool still open: %+v", act)
	}
	if act.Text != "starting" {
		t.Fatalf("text %q", act.Text)
	}
}

func TestRedactSecretFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	appendFile(t, p,
		assistantTool(1, "m", "a", "Bash", map[string]any{"command": "cat .dev.vars"})+"\n"+
			toolResult(2, "a", "API_KEY=hunter2-result")+"\n"+
			assistantTool(3, "m", "b", "Bash", map[string]any{"command": `source "$HOME/x/.env"`})+"\n"+
			toolResult(4, "b", "TOKEN=hunter2-env")+"\n"+
			assistantTool(5, "m", "c", "Read", map[string]any{"file_path": "/x/CLAUDE.local.md"})+"\n"+
			toolResult(6, "c", "private notes")+"\n"+
			assistantTool(7, "m", "d", "Agent", map[string]any{"description": "do it", "prompt": "PROMPT-BODY secret"})+"\n"+
			assistantTool(8, "m", "e", "Write", map[string]any{"file_path": "/y/z.go", "text": "TEXT-BODY"})+"\n"+
			assistantTool(9, "m", "f", "Bash", map[string]any{"command": "cp a prod.env /tmp && echo x=/r/.myenv"})+"\n")
	lines, act, _, err := Read(p, 0, "w", []string{".myenv"})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 6 {
		t.Fatalf("lines %d: %+v", len(lines), lines)
	}
	for i, want := range []string{".dev.vars", ".env", "CLAUDE.local.md"} {
		if !strings.Contains(lines[i].Text, "‹redacted: "+want+"›") {
			t.Errorf("line %d %q lacks redaction of %s", i, lines[i].Text, want)
		}
	}
	if lines[1].Text != `source "$‹redacted: .env›"` {
		t.Errorf("source line: %q", lines[1].Text)
	}
	last := lines[5].Text
	if !strings.Contains(last, "‹redacted: prod.env›") || !strings.Contains(last, "‹redacted: .myenv›") {
		t.Errorf("last: %q", last)
	}
	all := j(lines) + j(act)
	for _, bad := range []string{"hunter2", "private notes", "PROMPT-BODY", "TEXT-BODY", "$HOME/x/.env", "cat .dev.vars"} {
		if strings.Contains(all, bad) {
			t.Errorf("leaked %q in %s", bad, all)
		}
	}
	if lines[3].Kind != "Agent" || lines[3].Text != "do it" {
		t.Errorf("agent line %+v", lines[3])
	}
}

func TestRedactFunc(t *testing.T) {
	cases := []struct{ in, want string }{
		{"ls -la", "ls -la"},
		{"cat a/.env.local", "cat ‹redacted: .env.local›"},
		{"cat .envrc.example", "cat ‹redacted: .envrc.example›"},
		{"X=1 cat staging.env;echo", "X=1 cat ‹redacted: staging.env›;echo"},
		{"cat (CLAUDE.local.md)", "cat (‹redacted: CLAUDE.local.md›)"},
		{"cat environment.go", "cat environment.go"},
		{"cat dir/.dev.vars|wc", "cat ‹redacted: .dev.vars›|wc"},
		{"cat conf/prod.toml", "cat ‹redacted: prod.toml›"},
	}
	for _, c := range cases {
		if got := Redact(c.in, []string{"prod.*"}); got != c.want {
			t.Errorf("Redact(%q) = %q want %q", c.in, got, c.want)
		}
	}
	if got := Redact("cat prod.toml", nil); got != "cat prod.toml" {
		t.Errorf("nil extras: %q", got)
	}
	found := map[string]bool{}
	for _, s := range DefaultSecrets {
		found[s] = true
	}
	for _, s := range []string{".dev.vars", "*.env", ".env*", "CLAUDE.local.md"} {
		if !found[s] {
			t.Errorf("DefaultSecrets lacks %s", s)
		}
	}
}

func TestRoles(t *testing.T) {
	if r := Role(Agent{Description: "Review canvas branch"}); r != "reviewer" {
		t.Errorf("review: %s", r)
	}
	if r := Role(Agent{Description: "x", AgentType: "code-reviewer"}); r != "reviewer" {
		t.Errorf("agentType: %s", r)
	}
	if r := Role(Agent{Description: "Finish canvas Task 4", AgentType: "general-purpose"}); r != "implementer" {
		t.Errorf("impl: %s", r)
	}

	p := filepath.Join(t.TempDir(), "s.jsonl")
	cmds := []string{"tools/gate.sh --full", "go build ./...", "npx playwright test", "ls", "cargo build --release", "compare x y"}
	var b strings.Builder
	for i, c := range cmds {
		b.WriteString(assistantTool(i, "m", "id"+string(rune('a'+i)), "Bash", map[string]any{"command": c}) + "\n")
	}
	appendFile(t, p, b.String())
	lines, _, _, err := Read(p, 0, "w", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gate", "build", "compare", "Bash", "build", "compare"}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines", len(lines))
	}
	for i, w := range want {
		if lines[i].Kind != w {
			t.Errorf("%q: kind %q want %q", cmds[i], lines[i].Kind, w)
		}
		if lines[i].Text != cmds[i] {
			t.Errorf("%q: text %q", cmds[i], lines[i].Text)
		}
	}
}

func TestHandbackDone(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	appendFile(t, p, j(map[string]any{"type": "user", "timestamp": ts(1), "message": map[string]any{"role": "user", "content": "[Subagent hand-back] all green"},
		"origin": map[string]any{"kind": "peer", "from": "abc", "name": "general-purpose", "body": "[Subagent hand-back] all green"}})+"\n"+
		assistantTool(2, "m", "z", "SubagentHandback", map[string]any{"message": "REPORT-BODY"})+"\n")
	lines, _, _, err := Read(p, 0, "w", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].Kind != "done" || lines[1].Kind != "done" {
		t.Fatalf("%+v", lines)
	}
	if strings.Contains(j(lines), "REPORT-BODY") {
		t.Fatal("handback message shown")
	}
}

func writeAgent(t *testing.T, sess, id string, meta map[string]any, body string) {
	t.Helper()
	dir := strings.TrimSuffix(sess, ".jsonl") + "/subagents"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent-"+id+".meta.json"), []byte(j(meta)), 0o600); err != nil {
		t.Fatal(err)
	}
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, "agent-"+id+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAgentsModelFallback(t *testing.T) {
	sess := filepath.Join(t.TempDir(), "sid1.jsonl")
	appendFile(t, sess, assistantText(0, "m", "hi")+"\n")
	writeAgent(t, sess, "a1", map[string]any{"agentType": "general-purpose", "description": "Finish canvas Task 4",
		"finished": false, "model": "claude-opus-5-5", "pickedEffortModel": "claude-sonnet-5-5"},
		assistantTool(1, "claude-haiku", "t", "Bash", map[string]any{"command": "ls"})+"\n")
	writeAgent(t, sess, "a2", map[string]any{"agentType": "Plan", "description": "Review canvas branch",
		"finished": false, "pickedEffortModel": "claude-sonnet-5-5"},
		assistantTool(1, "claude-haiku", "t", "Bash", map[string]any{"command": "ls"})+"\n")
	writeAgent(t, sess, "a3", map[string]any{"agentType": "Explore", "description": "look", "finished": false},
		assistantTool(1, "claude-haiku-5", "t", "Read", map[string]any{"file_path": "/a"})+"\n"+
			assistantTool(2, "claude-haiku-5", "u", "SubagentHandback", map[string]any{"message": "done"})+"\n")
	writeAgent(t, sess, "a4", map[string]any{"agentType": "general-purpose", "description": "meta done", "finished": true}, "")
	ags, err := Agents(sess)
	if err != nil {
		t.Fatal(err)
	}
	if len(ags) != 4 {
		t.Fatalf("%d agents", len(ags))
	}
	by := map[string]Agent{}
	for _, a := range ags {
		by[a.ID] = a
	}
	if by["a1"].Model != "claude-opus-5-5" || by["a2"].Model != "claude-sonnet-5-5" || by["a3"].Model != "claude-haiku-5" {
		t.Errorf("models: %q %q %q", by["a1"].Model, by["a2"].Model, by["a3"].Model)
	}
	if by["a1"].Finished || by["a2"].Finished || !by["a3"].Finished || !by["a4"].Finished {
		t.Errorf("finished: %v %v %v %v", by["a1"].Finished, by["a2"].Finished, by["a3"].Finished, by["a4"].Finished)
	}
	if by["a1"].Description != "Finish canvas Task 4" || by["a1"].AgentType != "general-purpose" {
		t.Errorf("a1 %+v", by["a1"])
	}
	if by["a1"].Activity.Tool != "Bash" || !by["a1"].Activity.ToolOpen {
		t.Errorf("activity %+v", by["a1"].Activity)
	}
	if by["a1"].Path != filepath.Join(strings.TrimSuffix(sess, ".jsonl"), "subagents", "agent-a1.jsonl") {
		t.Errorf("path %q", by["a1"].Path)
	}
	if ags, err := Agents(filepath.Join(t.TempDir(), "none.jsonl")); err != nil || len(ags) != 0 {
		t.Errorf("no dir: %v %v", ags, err)
	}
}
