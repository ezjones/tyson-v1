package top

import (
	"charm.land/lipgloss/v2"
	"github.com/ezjones/tyson-loop/internal/palette"
)

// Every colour comes from internal/palette.
var (
	colBlocked = lipgloss.Color(palette.State["needs-you"]) // needs you, crashed, errors
	colWorking = lipgloss.Color(palette.State["running"])
	colWait    = lipgloss.Color(palette.State["waiting"])
	colDone    = lipgloss.Color(palette.State["done"]) // done, ready to land
	colDim     = lipgloss.Color(palette.UI["dim"])
	colFg      = lipgloss.Color(palette.UI["text"])
	colSel     = lipgloss.Color(palette.UI["selected"]) // selected row
	colTab     = lipgloss.Color(palette.UI["selected"]) // active tab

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
	c := palette.Role[who]
	if c == "" {
		return styleFg
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c))
}
