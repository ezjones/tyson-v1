package wrap

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"regexp"
	"strings"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

// Clean strips ANSI CSI and OSC sequences, then every \r (the pty's ONLCR
// makes lines end in \r\n).
func Clean(raw string) string {
	return strings.ReplaceAll(ansiRe.ReplaceAllString(raw, ""), "\r", "")
}

// OSC returns the OSC 7501 status record for hc. kind may be empty.
func OSC(state, kind, msg string) string {
	s := "\x1b]7501;state=" + state
	if kind != "" {
		s += ":kind=" + kind
	}
	return s + ":app=tyson:msg=" + base64.StdEncoding.EncodeToString([]byte(msg)) + "\x1b\\"
}

type runRecord struct {
	Run    string `json:"run"`
	RunDir string `json:"runDir"`
}

func writeRun(path, run, runDir string) error {
	b, err := json.Marshal(runRecord{run, runDir})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ReadRun reads a <start>.run.json.
func ReadRun(path string) (run, runDir string, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var r runRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return "", "", err
	}
	return r.Run, r.RunDir, nil
}
