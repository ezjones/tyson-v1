package top

import "charm.land/lipgloss/v2"

// The colours of the herdr view (docs/design/herdr-view-reference.png), defined once.
var (
	colBlocked = lipgloss.Color("#f0524f") // needs you, crashed, errors
	colWorking = lipgloss.Color("#7ee787") // running
	colWait    = lipgloss.Color("#e0b341") // waiting
	colDone    = lipgloss.Color("#5b9cf5") // done, ready to land
	colDim     = lipgloss.Color("#7d8590")
	colFg      = lipgloss.Color("#e6e6e6")
	colSel     = lipgloss.Color("#2b2f36") // selected row
	colTab     = lipgloss.Color("#3a3f48") // active tab

	styleFg     = lipgloss.NewStyle().Foreground(colFg)
	styleBold   = lipgloss.NewStyle().Foreground(colFg).Bold(true)
	styleDim    = lipgloss.NewStyle().Foreground(colDim)
	styleErr    = lipgloss.NewStyle().Foreground(colBlocked)
	styleTab    = lipgloss.NewStyle().Foreground(colDim)
	styleTabOn  = lipgloss.NewStyle().Foreground(colFg).Background(colTab)
	styleAccent = lipgloss.NewStyle().Foreground(colDone)
)

// stateColor is the colour a state draws in.
func stateColor(state string) lipgloss.Style {
	c := colDim
	switch state {
	case "running":
		c = colWorking
	case "needs-you", "crashed":
		c = colBlocked
	case "waiting":
		c = colWait
	case "done":
		c = colDone
	}
	return lipgloss.NewStyle().Foreground(c)
}

// roleStyle is the colour of a role (spec §9, as `tyson log`).
func roleStyle(who string) lipgloss.Style {
	c := map[string]string{
		"coordinator": "#5b9cff", "implementer": "#c678dd", "reviewer": "#ff7eb6", "gate": "#3fb8af", "compare": "#4fc1e9",
	}[who]
	if c == "" {
		return styleFg
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c))
}
