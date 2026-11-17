package top

import (
	"encoding/json"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
)

// The panes' dividers can be dragged with the mouse: the Builds title line up
// and down, and (wide) the │ between the list and the detail left and right.
// The sizes are saved in Options.SizesFile on release and read back at start.

const (
	dragBuilds = "builds"
	dragSplit  = "split"

	// The list pane's width in ‰ (per mille, so the │ lands under the pointer).
	splitMinPm = 250
	splitMaxPm = 800
)

// startDrag begins a drag when a left press lands on a divider.
func (m Model) startDrag(mo tea.Mouse) (Model, bool) {
	if m.view == "log" || mo.Button != tea.MouseLeft {
		return m, false
	}
	switch {
	case m.wide() && mo.X == m.leftWidth():
		m.drag = dragSplit
	case (m.wide() && mo.X < m.leftWidth()) || (!m.wide() && m.view != "detail"):
		if t := m.buildsTop(); t < 0 || mo.Y != t {
			return m, false
		}
		m.drag = dragBuilds
	default:
		return m, false
	}
	return m, true
}

// dragTo moves the divider being dragged to the pointer.
func (m Model) dragTo(mo tea.Mouse) Model {
	switch m.drag {
	case dragBuilds:
		avail := m.height - m.headerHeight()
		m.buildsRows = max(2, min(m.height-mo.Y, avail-2))
	case dragSplit:
		if m.width > 0 {
			m.splitPm = max(splitMinPm, min((mo.X*1000+m.width/2)/m.width, splitMaxPm))
		}
	}
	return m.refit()
}

// dragMouse handles the motion and release of a drag; a release saves the sizes.
func (m Model) dragMouse(msg tea.Msg) (Model, tea.Cmd) {
	if m.drag == "" {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.MouseMotionMsg:
		return m.dragTo(msg.Mouse()), nil
	case tea.MouseReleaseMsg:
		m = m.dragTo(msg.Mouse())
		m.drag = ""
		return m, m.saveSizesCmd()
	}
	return m, nil
}

// Sizes are the dragged pane sizes, kept in Options.SizesFile between runs.
type Sizes struct {
	BuildsRows int `json:"buildsRows,omitempty"` // the Builds panel's height in rows
	SplitPm    int `json:"splitPm,omitempty"`    // the list pane's width in ‰ when wide
}

// loadSizes reads the sizes file; a missing or bad file is no sizes.
func loadSizes(path string) Sizes {
	var s Sizes
	if path == "" {
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil {
		return Sizes{}
	}
	if s.BuildsRows < 0 || s.BuildsRows > 1000 {
		s.BuildsRows = 0
	}
	if s.SplitPm != 0 {
		s.SplitPm = max(splitMinPm, min(s.SplitPm, splitMaxPm))
	}
	return s
}

// saveSizes writes the sizes file through a temp file and a rename.
func saveSizes(path string, s Sizes) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".top-sizes-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		os.Remove(tmp.Name())
	}
	return werr
}

// sizesSavedMsg reports a failed save on the action line.
type sizesSavedMsg struct{ err error }

// saveSizesCmd saves the current sizes (nil without a sizes file).
func (m Model) saveSizesCmd() tea.Cmd {
	path, s := m.opts.SizesFile, Sizes{BuildsRows: m.buildsRows, SplitPm: m.splitPm}
	if path == "" {
		return nil
	}
	return func() tea.Msg { return sizesSavedMsg{saveSizes(path, s)} }
}
