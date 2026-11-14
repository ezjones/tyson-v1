package transcript

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Activity is what a session is doing, from the lines read in one call.
// ToolOpen means the last tool_use has no tool_result yet.
type Activity struct {
	Last          time.Time
	Tool, Summary string
	ToolOpen      bool
	Text          string
	Tools         int
	Model         string
}

// Agent is one subagent of a session.
type Agent struct {
	ID, Path, Description, AgentType, Model string
	Finished                                bool
	Activity                                Activity
}

// Line is one redacted feed line.
type Line struct {
	At              time.Time
	Who, Kind, Text string
}

var (
	reCompare = regexp.MustCompile(`(?i)compare|playwright`)
	reBuild   = regexp.MustCompile(`(?i)\b(cmake|cargo build|go build|npm run build|build\.sh)\b`)
	reReview  = regexp.MustCompile(`(?i)review`)
)

type record struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Origin struct {
		Kind string `json:"kind"`
	} `json:"origin"`
}

type block struct {
	Type      string                     `json:"type"`
	Text      string                     `json:"text"`
	ID        string                     `json:"id"`
	Name      string                     `json:"name"`
	Input     map[string]json.RawMessage `json:"input"`
	ToolUseID string                     `json:"tool_use_id"`
}

// scan is the result of parsing a chunk of complete lines.
type scan struct {
	lines     []Line
	act       Activity
	firstModl string
	lastTool  string
}

func inputString(in map[string]json.RawMessage, key string) string {
	var s string
	if raw, ok := in[key]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// summary is the first of command, file_path and description. Only these
// fields are read; prompt and text never are.
func summary(in map[string]json.RawMessage, secrets []string) string {
	for _, k := range []string{"command", "file_path", "description"} {
		if s := inputString(in, k); s != "" {
			s = strings.Join(strings.Fields(s), " ")
			return truncRunes(Redact(s, secrets), 120)
		}
	}
	return ""
}

func parse(data []byte, who string, secrets []string) scan {
	var sc scan
	closed := map[string]bool{}
	lastID := ""
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var r record
		if json.Unmarshal(raw, &r) != nil || (r.Type != "assistant" && r.Type != "user") {
			continue
		}
		at, _ := time.Parse(time.RFC3339Nano, r.Timestamp)
		if at.After(sc.act.Last) {
			sc.act.Last = at
		}
		if r.Type == "user" {
			if r.Origin.Kind == "peer" {
				sc.lines = append(sc.lines, Line{At: at, Who: who, Kind: "done"})
			}
			var blocks []block
			if json.Unmarshal(r.Message.Content, &blocks) == nil {
				for _, b := range blocks {
					if b.Type == "tool_result" {
						closed[b.ToolUseID] = true
					}
				}
			}
			continue
		}
		if r.Message.Model != "" {
			if sc.firstModl == "" {
				sc.firstModl = r.Message.Model
			}
			sc.act.Model = r.Message.Model
		}
		var blocks []block
		if json.Unmarshal(r.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if strings.TrimSpace(b.Text) == "" {
					continue
				}
				txt := truncRunes(Redact(b.Text, secrets), 200)
				sc.act.Text = txt
				sc.lines = append(sc.lines, Line{At: at, Who: who, Kind: "say", Text: txt})
			case "tool_use":
				sc.act.Tools++
				sc.lastTool, lastID = b.Name, b.ID
				sum := summary(b.Input, secrets)
				sc.act.Tool, sc.act.Summary = b.Name, sum
				kind := b.Name
				switch {
				case b.Name == "SubagentHandback":
					kind, sum = "done", ""
					sc.act.Summary = ""
				case b.Name == "Bash":
					cmd := inputString(b.Input, "command")
					switch {
					case strings.Contains(cmd, "gate.sh"):
						kind = "gate"
					case reCompare.MatchString(cmd):
						kind = "compare"
					case reBuild.MatchString(cmd):
						kind = "build"
					}
				}
				sc.lines = append(sc.lines, Line{At: at, Who: who, Kind: kind, Text: sum})
			}
		}
	}
	sc.act.ToolOpen = lastID != "" && !closed[lastID]
	return sc
}

// Read parses the complete lines of the transcript from byte offset from. A
// trailing partial line is left for the next call; next is the offset to pass
// then. who is the role given to the lines. The Activity covers only the lines
// returned by this call, so read from 0 for a whole-file view. Tool results
// never appear in a Line.
func Read(path string, from int64, who string, secrets []string) (lines []Line, act Activity, next int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Activity{}, from, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, Activity{}, from, err
	}
	if from < 0 || from > st.Size() {
		from = 0 // file replaced or truncated: start over
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return nil, Activity{}, from, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, Activity{}, from, err
	}
	end := bytes.LastIndexByte(data, '\n') + 1
	sc := parse(data[:end], who, secrets)
	return sc.lines, sc.act, from + int64(end), nil
}

// Agents lists the subagents of the session whose transcript is sessionPath,
// from <sid>/subagents/agent-*.meta.json and the jsonl beside each.
func Agents(sessionPath string) ([]Agent, error) {
	dir := filepath.Join(strings.TrimSuffix(sessionPath, ".jsonl"), "subagents")
	metas, err := filepath.Glob(filepath.Join(dir, "agent-*.meta.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(metas)
	var out []Agent
	for _, mp := range metas {
		raw, err := os.ReadFile(mp)
		if err != nil {
			continue
		}
		var m struct {
			AgentType         string `json:"agentType"`
			Description       string `json:"description"`
			Finished          bool   `json:"finished"`
			Model             string `json:"model"`
			PickedEffortModel string `json:"pickedEffortModel"`
		}
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(mp), "agent-"), ".meta.json")
		a := Agent{
			ID: id, Path: filepath.Join(dir, "agent-"+id+".jsonl"),
			Description: Redact(m.Description, nil), AgentType: m.AgentType,
			Finished: m.Finished, Model: m.Model,
		}
		if data, err := os.ReadFile(a.Path); err == nil {
			data = data[:bytes.LastIndexByte(data, '\n')+1]
			sc := parse(data, "", nil)
			a.Activity = sc.act
			if sc.lastTool == "SubagentHandback" {
				a.Finished = true
			}
			if a.Model == "" {
				a.Model = m.PickedEffortModel
			}
			if a.Model == "" {
				a.Model = sc.firstModl
			}
		} else if a.Model == "" {
			a.Model = m.PickedEffortModel
		}
		out = append(out, a)
	}
	return out, nil
}

// Role gives "reviewer" when the description or agent type mentions review,
// else "implementer".
func Role(a Agent) string {
	if reReview.MatchString(a.Description) || reReview.MatchString(a.AgentType) {
		return "reviewer"
	}
	return "implementer"
}
