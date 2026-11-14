package runfolder

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const okJSON = `{"type":"result","subtype":"success","is_error":false,"api_error_status":null,` +
	`"result":"did things\n\nLOOP: CONTINUE\n","session_id":"sid-1","total_cost_usd":0.5,"duration_ms":14041,` +
	`"subagent_stats":{"spawned":2,"completed":1,"failed":0,"killed":{"parent":0,"user":0,"system":1}}}`

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStepEmptyJSON(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261113-220227")
	write(t, filepath.Join(dir, "step-3.json"), "")
	run, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Steps) != 1 || run.Steps[0].N != 3 || !run.Steps[0].Pending {
		t.Fatalf("steps = %+v", run.Steps)
	}
	if !run.Steps[0].Results[0].Empty {
		t.Fatal("result not Empty")
	}
	r, err := ReadResult(filepath.Join(dir, "step-3.json"))
	if err != nil || !r.Empty {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	write(t, filepath.Join(dir, "bad.json"), "{nope")
	if _, err := ReadResult(filepath.Join(dir, "bad.json")); err == nil {
		t.Fatal("bad JSON gave no error")
	}
}

func TestStepResumes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261113-220227")
	write(t, filepath.Join(dir, "step-2.json"), okJSON)
	write(t, filepath.Join(dir, "step-2.r2.json"), okJSON)
	write(t, filepath.Join(dir, "step-2.r1.json"), okJSON)
	write(t, filepath.Join(dir, "step-2.w1.json"), okJSON)
	write(t, filepath.Join(dir, "step-2.err"), "")
	run, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Steps) != 1 || len(run.Steps[0].Results) != 4 {
		t.Fatalf("steps = %+v", run.Steps)
	}
	if run.Steps[0].Pending {
		t.Fatal("pending")
	}
	if got := run.Cost(); got != 2.0 {
		t.Fatalf("cost = %v", got)
	}
	r := run.Steps[0].Results[0]
	if r.SessionID != "sid-1" || r.LoopLine != "LOOP: CONTINUE" || r.DurationMS != 14041 ||
		r.Killed != 1 || r.Unfinished != 1 || r.IsError {
		t.Fatalf("result = %+v", r)
	}
}

func TestUsageLimitResult(t *testing.T) {
	p := filepath.Join(t.TempDir(), "step-1.json")
	write(t, p, `{"is_error":true,"api_error":"usage_limit_reached","api_error_status":429,`+
		`"terminal_reason":"api_error","session_id":"s","result":"You've hit your 5-hour limit · resets 2:20pm (America/New_York)"}`)
	r, err := ReadResult(p)
	if err != nil {
		t.Fatal(err)
	}
	if !r.IsError || r.APIError != "usage_limit_reached" || r.LoopLine != "" || r.Text == "" {
		t.Fatalf("result = %+v", r)
	}
}

func mkRun(t *testing.T, repo, id string) string {
	d := filepath.Join(repo, ".superpowers", "loop", id)
	write(t, filepath.Join(d, "step-1", "red.log"), "x")
	return d
}

func TestListSkipsLooseFiles(t *testing.T) {
	repo := t.TempDir()
	mkRun(t, repo, "20261113-220227")
	mkRun(t, repo, "20261112-010101")
	loop := filepath.Join(repo, ".superpowers", "loop")
	write(t, filepath.Join(loop, "sveltekit-restart.sh"), "#!/bin/sh")
	write(t, filepath.Join(loop, "20261111-000000"), "a file, not a dir")
	if err := os.MkdirAll(filepath.Join(loop, "notarun"), 0o755); err != nil {
		t.Fatal(err)
	}
	runs, err := List(repo, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != "20261112-010101" || runs[1].ID != "20261113-220227" {
		t.Fatalf("runs = %+v", runs)
	}
	if runs[0].Repo != repo || len(runs[0].Steps) != 1 || runs[0].Steps[0].Dir == "" {
		t.Fatalf("run = %+v", runs[0])
	}
	runs, err = List(filepath.Join(repo, "missing"), time.Time{})
	if err != nil || len(runs) != 0 {
		t.Fatalf("missing: %v %v", runs, err)
	}
}

func TestListSince(t *testing.T) {
	repo := t.TempDir()
	old := mkRun(t, repo, "20261101-000000")
	mkRun(t, repo, "20261113-220227")
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	runs, err := List(repo, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != "20261113-220227" {
		t.Fatalf("runs = %+v", runs)
	}
}

func TestMediakitStepFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261113-220227")
	write(t, filepath.Join(dir, "STEP"), "4242\n")
	write(t, filepath.Join(dir, "STOP"), "")
	write(t, filepath.Join(dir, "triage-120000.json"), "")
	write(t, filepath.Join(dir, "triage-120000", "context.md"), "x")
	run, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if run.StepPID != 4242 || !run.HasStop {
		t.Fatalf("run = %+v", run)
	}
	if len(run.Triage) != 2 {
		t.Fatalf("triage = %v", run.Triage)
	}
	write(t, filepath.Join(dir, "STEP"), "garbage")
	run, _ = Load(dir)
	if run.StepPID != 0 {
		t.Fatalf("pid = %d", run.StepPID)
	}
}

func TestRunWithoutLog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "20261113-220227")
	write(t, filepath.Join(dir, "step-1.json"), okJSON)
	run, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if run.HasRunLog || run.Log != nil || run.ID != "20261113-220227" || run.Dir != dir {
		t.Fatalf("run = %+v", run)
	}
	write(t, filepath.Join(dir, "run.log"),
		"step-loop: step 1 ended 22:05, rc=0, cost $0.50: LOOP: CONTINUE\nnoise\n")
	run, err = Load(dir)
	if err != nil || !run.HasRunLog || len(run.Log) != 1 {
		t.Fatalf("run = %+v err=%v", run, err)
	}
}
