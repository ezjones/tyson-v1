package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
	"github.com/ezjones/tyson-loop/internal/runfolder"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

// Live is one loop the hub sees.
type Live struct {
	Proc   procscan.Proc // the engine process; zero when none is running
	Info   Info
	Family Family
	Alive  bool
	// Claimed is the set of run ids that hc loops own. The monitor never lists
	// them again as legacy runs. The same map is shared by every Live.
	Claimed map[string]bool
}

func listRuns(repoDir string, since time.Time) []runfolder.Run {
	runs, _ := runfolder.List(repoDir, since)
	return runs
}

// startRecord is <StateDir>/loops/<id>/start.json (written by tyson start).
type startRecord struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	RepoDir  string `json:"repoDir"`
	Scope    string `json:"scope"`
	Family   string `json:"family"`
	Started  string `json:"started"`
	Terminal string `json:"terminal"`
	Runner   string `json:"runner"`
}

func readStart(roots paths.Roots, id string) (startRecord, bool) {
	b, err := os.ReadFile(filepath.Join(roots.StateDir, "loops", id, "start.json"))
	if err != nil {
		return startRecord{}, false
	}
	var r startRecord
	if json.Unmarshal(b, &r) != nil {
		return startRecord{}, false
	}
	return r, true
}

// wrapperLoop returns the loop id of a `tyson engine --loop <id>` process.
func wrapperLoop(p procscan.Proc) (string, bool) {
	if len(p.Argv) < 3 || p.Argv[1] != "engine" {
		return "", false
	}
	for i := 2; i+1 < len(p.Argv) && p.Argv[i] != "--"; i++ {
		if p.Argv[i] == "--loop" {
			return p.Argv[i+1], true
		}
	}
	return "", false
}

func matchFamily(p procscan.Proc) Family {
	for _, f := range Families() {
		if f.Match(p) {
			return f
		}
	}
	return nil
}

// newest returns the lexically last file matching dir/pattern (names start
// with the engine's start time).
func newest(dir, pattern string) string {
	m, _ := filepath.Glob(filepath.Join(dir, pattern))
	if len(m) == 0 {
		return ""
	}
	sort.Strings(m)
	return m[len(m)-1]
}

// Discover lists the repos that have or had loops and every loop running now
// or recorded by hc. terms is the hc table (List all, label tyson=loop); it
// may be empty when hc is down.
func Discover(roots paths.Roots, procs []procscan.Proc, terms []hc.Terminal) (repos []string, live []Live) {
	tree := procscan.NewTree(procs)
	byPID := map[int]procscan.Proc{}
	for _, p := range procs {
		byPID[p.PID] = p
	}
	wrappers := map[int]string{} // wrapper pid -> loop id
	wrapperIDs := map[string]bool{}
	for _, p := range procs {
		if id, ok := wrapperLoop(p); ok {
			wrappers[p.PID] = id
			wrapperIDs[id] = true
		}
	}
	// loopOf gives the hc loop id above a process, via a wrapper ancestor.
	loopOf := func(p procscan.Proc) string {
		for pid, n := p.PPID, 0; pid > 1 && n < 64; n++ {
			if id, ok := wrappers[pid]; ok {
				return id
			}
			q, ok := byPID[pid]
			if !ok {
				break
			}
			pid = q.PPID
		}
		return ""
	}
	engineBelow := func(pid int) (procscan.Proc, Family, bool) {
		for _, d := range tree.Descendants(pid) {
			if f := matchFamily(d); f != nil {
				return d, f, true
			}
		}
		return procscan.Proc{}, nil, false
	}

	claimed := map[string]bool{}
	seen := map[string]bool{}
	termPIDs := map[int]bool{}

	build := func(id string, term *hc.Terminal, rootPID int) {
		seen[id] = true
		l := Live{Info: Info{Source: "hc", LoopID: id}}
		rec, haveRec := readStart(roots, id)
		var proc procscan.Proc
		var fam Family
		var found bool
		if rootPID > 0 {
			proc, fam, found = engineBelow(rootPID)
		}
		if found {
			if info, err := fam.Describe(proc, tree, roots); err == nil {
				l.Info = info
				l.Info.Source, l.Info.LoopID = "hc", id
			}
			l.Proc, l.Family = proc, fam
		}
		if haveRec {
			setIf(&l.Info.Repo, rec.Repo)
			setIf(&l.Info.RepoDir, rec.RepoDir)
			setIf(&l.Info.Scope, rec.Scope)
			setIf(&l.Info.Family, rec.Family)
			setIf(&l.Info.Terminal, rec.Terminal)
			setIf(&l.Info.Runner, rec.Runner)
			if l.Info.Started.IsZero() {
				l.Info.Started, _ = time.Parse(time.RFC3339, rec.Started)
			}
		}
		if term != nil {
			setIf(&l.Info.Terminal, term.Address)
			setIf(&l.Info.Repo, term.Labels["tyson.repo"])
			setIf(&l.Info.Scope, term.Labels["tyson.scope"])
			setIf(&l.Info.Family, term.Labels["tyson.family"])
			if l.Info.Started.IsZero() && term.CreatedMs > 0 {
				l.Info.Started = time.UnixMilli(term.CreatedMs)
			}
			if l.Info.RepoDir == "" && term.Cwd != "" {
				l.Info.RepoDir = term.Cwd
			}
			l.Alive = term.State == "live"
		} else {
			l.Alive = true // hc is unreachable, but the wrapper process is running
		}
		if l.Info.Repo == "" && l.Info.RepoDir != "" {
			l.Info.Repo = filepath.Base(l.Info.RepoDir)
		}
		if l.Family == nil {
			l.Family = byName(l.Info.Family)
		}
		if l.Info.Note == "" {
			if b, err := os.ReadFile(filepath.Join(roots.StateDir, "loops", id, "note")); err == nil {
				l.Info.Note = string(b)
			}
		}
		logs := filepath.Join(roots.ShareDir, "logs", id)
		if rr := pickStart(logs, l.Info.Run, l.Alive && term != nil, term); rr != "" {
			if l.Info.Run == "" {
				if run, dir, err := wrap.ReadRun(rr); err == nil {
					l.Info.Run, l.Info.RunDir = run, dir
				}
			}
			l.Info.LogPath = rr[:len(rr)-len(".run.json")] + ".log"
		}
		if lp := newest(logs, "*.log"); lp != "" && (l.Info.LogPath == "" || fileMissing(l.Info.LogPath)) {
			l.Info.LogPath = lp
		}
		if l.Info.Run != "" {
			claimed[l.Info.Run] = true
		}
		live = append(live, l)
	}

	// Several terminals can carry one loop id (a restart): the live one is
	// the loop, else the newest by CreatedMs. The order of terms never matters.
	chosen := map[string]int{}
	for i := range terms {
		t := terms[i]
		if t.Labels["tyson"] != "loop" {
			continue
		}
		id := t.Labels["tyson.loop"]
		if id == "" {
			continue
		}
		if t.State == "live" && t.Pid > 0 {
			termPIDs[t.Pid] = true
		}
		j, ok := chosen[id]
		if !ok || better(t, terms[j]) {
			chosen[id] = i
		}
	}
	var ids []string
	for id := range chosen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := terms[chosen[id]]
		if t.State != "live" && wrapperIDs[id] {
			// a finished terminal must not hide a running wrapper that reuses
			// the id (tmux after hc); the wrapper loop below builds it.
			continue
		}
		build(id, &t, pidIf(t))
	}
	for pid, id := range wrappers {
		if !seen[id] {
			build(id, nil, pid)
		}
	}
	// Everything else that is a known engine is a legacy loop.
	var legacy []Live
	for _, p := range procs {
		f := matchFamily(p)
		if f == nil || loopOf(p) != "" {
			continue
		}
		if under(tree, termPIDs, p) {
			continue
		}
		info, err := f.Describe(p, tree, roots)
		if err != nil {
			continue
		}
		info.Source = "legacy"
		legacy = append(legacy, Live{Proc: p, Info: info, Family: f, Alive: true})
	}
	sort.Slice(legacy, func(i, j int) bool { return legacy[i].Proc.PID < legacy[j].Proc.PID })
	live = append(live, legacy...)
	sort.SliceStable(live, func(i, j int) bool { return live[i].Info.Source == "hc" && live[j].Info.Source != "hc" })
	for i := range live {
		live[i].Claimed = claimed
	}

	set := map[string]bool{}
	if ents, err := os.ReadDir(roots.GitRepos); err == nil {
		for _, e := range ents {
			d := filepath.Join(roots.GitRepos, e.Name())
			if !e.IsDir() && !isDirLink(d) {
				continue
			}
			if exists(filepath.Join(d, ".superpowers", "loop")) || exists(filepath.Join(d, "tools", "step-loop.sh")) {
				set[d] = true
			}
		}
	}
	for _, l := range live {
		if l.Info.RepoDir != "" {
			set[l.Info.RepoDir] = true
		}
	}
	for d := range set {
		repos = append(repos, d)
	}
	sort.Strings(repos)
	return repos, live
}

// better reports whether terminal a should be the loop rather than b.
func better(a, b hc.Terminal) bool {
	if (a.State == "live") != (b.State == "live") {
		return a.State == "live"
	}
	return a.CreatedMs > b.CreatedMs
}

// pickStart returns the <start>.run.json in logs that belongs to the loop:
// the one naming run when known; else, for a live terminal, the newest whose
// start stem is at or after the terminal's creation, so an older start's run
// is never taken for it; else the newest.
func pickStart(logs, run string, live bool, term *hc.Terminal) string {
	m, _ := filepath.Glob(filepath.Join(logs, "*.run.json"))
	if len(m) == 0 {
		return ""
	}
	sort.Strings(m)
	if run != "" {
		for i := len(m) - 1; i >= 0; i-- {
			if r, _, err := wrap.ReadRun(m[i]); err == nil && r == run {
				return m[i]
			}
		}
	}
	if live && term != nil && term.CreatedMs > 0 {
		from := time.UnixMilli(term.CreatedMs).Format("20060102-150405")
		for i := len(m) - 1; i >= 0; i-- {
			if filepath.Base(m[i]) >= from {
				return m[i]
			}
		}
		return ""
	}
	return m[len(m)-1]
}

func pidIf(t hc.Terminal) int {
	if t.State == "live" {
		return t.Pid
	}
	return 0
}

// under reports a process below a live hc terminal's pid.
func under(tree *procscan.Tree, termPIDs map[int]bool, p procscan.Proc) bool {
	for pid := range termPIDs {
		for _, d := range tree.Descendants(pid) {
			if d.PID == p.PID {
				return true
			}
		}
	}
	return false
}

func setIf(dst *string, v string) {
	if *dst == "" {
		*dst = v
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func fileMissing(p string) bool { return !exists(p) }

func isDirLink(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ScopeMemo remembers each run's Info, so an ended own-engine run keeps its
// scope (its argv is gone and no run folder file holds it).
type ScopeMemo struct {
	path string
	mu   sync.Mutex
	m    map[string]Info
}

// NewScopeMemo loads the memo at path. A missing or corrupt file starts empty.
func NewScopeMemo(path string) *ScopeMemo {
	s := &ScopeMemo{path: path, m: map[string]Info{}}
	if b, err := os.ReadFile(path); err == nil {
		var m map[string]Info
		if json.Unmarshal(b, &m) == nil && m != nil {
			s.m = m
		}
	}
	return s
}

func memoKey(repo, run string) string { return repo + "/" + run }

// Remember stores info under its repo and run, and writes the file. A write
// error is ignored: the memo is a cache.
func (s *ScopeMemo) Remember(i Info) {
	if i.Run == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[memoKey(i.Repo, i.Run)] = i
	b, err := json.Marshal(s.m)
	if err != nil || os.MkdirAll(filepath.Dir(s.path), 0o700) != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if os.Rename(tmp, s.path) != nil {
		os.Remove(tmp)
	}
}

// Lookup returns the remembered Info of a run.
func (s *ScopeMemo) Lookup(repo, run string) (Info, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.m[memoKey(repo, run)]
	return i, ok
}
