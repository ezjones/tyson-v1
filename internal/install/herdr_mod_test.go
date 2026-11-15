package install

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func modDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller info")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "herdr", "desktop", "mods", "tyson-loops")
}

func readMod(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(modDir(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestModImportsExported(t *testing.T) {
	main := readMod(t, "main.js")
	m := regexp.MustCompile(`import\s*\{([^}]*)\}\s*from\s*"\./api\.js"`).FindStringSubmatch(main)
	if m == nil {
		t.Fatal(`main.js does not import from "./api.js"`)
	}
	api := readMod(t, "api.js")
	exported := map[string]bool{}
	for _, d := range regexp.MustCompile(`(?m)^export\s+(?:async\s+)?(?:const|let|var|function)\s+([A-Za-z_$][\w$]*)`).FindAllStringSubmatch(api, -1) {
		exported[d[1]] = true
	}
	for _, g := range regexp.MustCompile(`(?m)^export\s*\{([^}]*)\}`).FindAllStringSubmatch(api, -1) {
		for _, n := range strings.Split(g[1], ",") {
			if f := strings.Fields(n); len(f) > 0 {
				exported[f[len(f)-1]] = true
			}
		}
	}
	names := 0
	for _, n := range strings.Split(m[1], ",") {
		f := strings.Fields(n)
		if len(f) == 0 {
			continue
		}
		names++
		if !exported[f[0]] {
			t.Errorf("main.js imports %q, api.js does not export it", f[0])
		}
	}
	for _, need := range []string{"LOOPS", "feedFor", "agentsFor", "issueFor", "buildLog", "issueUrl", "issueDesc", "refresh"} {
		if !exported[need] {
			t.Errorf("api.js does not export %q", need)
		}
	}
	if names == 0 {
		t.Error("main.js imports nothing from api.js")
	}
}

func TestModNoSampleData(t *testing.T) {
	main := readMod(t, "main.js")
	if strings.Contains(main, "data.js") {
		t.Error("main.js mentions data.js")
	}
	for _, s := range []string{"SAMPLE DATA", "up 3d", "Restart", "Answer", "Stop after step", "logAll"} {
		if strings.Contains(main, s) {
			t.Errorf("main.js still holds %q", s)
		}
	}
	if !strings.Contains(main, "hub not reachable at") {
		t.Error(`main.js lacks "hub not reachable at"`)
	}
	if !strings.Contains(readMod(t, "mod.json"), `"Tyson loops"`) {
		t.Error(`mod.json title is not "Tyson loops"`)
	}
}

func TestModHandlesCrashed(t *testing.T) {
	main := readMod(t, "main.js")
	line := regexp.MustCompile(`(?m)^const groupOf\b.*$`).FindString(main)
	if !strings.Contains(line, "crashed") {
		t.Errorf("groupOf does not mention crashed: %q", line)
	}
	rank := regexp.MustCompile(`(?s)const RANK\b.*?\};`).FindString(main)
	if !strings.Contains(rank, "crashed") {
		t.Errorf("rank table (const RANK) does not mention crashed: %q", rank)
	}
	i := strings.Index(main, "stateIcon(t, l) {")
	if i < 0 {
		t.Fatal("no stateIcon")
	}
	body := main[i:]
	if j := strings.Index(body, "\n  }\n"); j >= 0 {
		body = body[:j]
	}
	if !strings.Contains(body, `"crashed"`) {
		t.Error("stateIcon does not handle crashed")
	}
	for _, s := range []string{"cut", "blocked"} {
		if !strings.Contains(main, s+":") {
			t.Errorf("main.js has no step end %q", s)
		}
	}
}

func TestModNodeCheck(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, f := range []string{"main.js", "api.js"} {
		p := filepath.Join(modDir(t), f)
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		// .js files here are ES modules; node --check needs the .mjs reading, so copy under TempDir.
		src, _ := os.ReadFile(p)
		tmp := filepath.Join(t.TempDir(), strings.TrimSuffix(f, ".js")+".mjs")
		if err := os.WriteFile(tmp, src, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(node, "--check", tmp).CombinedOutput(); err != nil {
			t.Errorf("node --check %s: %v\n%s", f, err, out)
		}
	}
}

func TestShortModel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	src, err := os.ReadFile(filepath.Join(modDir(t), "format.js"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tmp := filepath.Join(dir, "format.mjs")
	if err := os.WriteFile(tmp, src, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "run.mjs")
	body := `import { shortModel } from "./format.mjs";
const names = ["claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-4-5", "claude-fable-1", "gpt-4o-mini-extra-long", "", undefined];
console.log(JSON.stringify(names.map((n) => shortModel(n))));
`
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(got) != 7 {
		t.Fatalf("got %v", got)
	}
	for i, w := range []string{"sonnet", "opus", "haiku", "fable"} {
		if got[i] != w {
			t.Errorf("mapping %d = %q, want %q", i, got[i], w)
		}
	}
	if g := got[4]; g == "" || len(g) > 8 || !strings.HasPrefix("gpt-4o-mini-extra-long", g) {
		t.Errorf("unknown name = %q", g)
	}
	if got[5] != "" || got[6] != "" {
		t.Errorf("empty = %q, %q", got[5], got[6])
	}
}

func TestModShowsProgress(t *testing.T) {
	main := readMod(t, "main.js")
	for _, want := range []string{"progress.done", "progress.total"} {
		if !strings.Contains(main, want) {
			t.Errorf("main.js does not read %s", want)
		}
	}
}

func TestShortScopeJS(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	src, err := os.ReadFile(filepath.Join(modDir(t), "format.js"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "format.mjs"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "run.mjs")
	body := `import { shortScope } from "./format.mjs";
console.log(JSON.stringify(["plan-x", "mediakit#354 mediakit#353 mediakit#188", "", undefined].map((s) => shortScope(s))));
`
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for i, w := range []string{"plan-x", "mediakit#354 +2", "", ""} {
		if len(got) != 4 || got[i] != w {
			t.Errorf("got %q, want %q at %d", got, w, i)
		}
	}
}

func TestModRowsUseShortScope(t *testing.T) {
	main := readMod(t, "main.js")
	if !strings.Contains(main, "shortScope") {
		t.Error("main.js does not use shortScope")
	}
}
