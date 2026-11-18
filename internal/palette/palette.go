// Package palette is the one set of colours every view draws with. The web
// page (internal/ui/app/css/base.css :root, state and role colours) and the herdr mod's ROLE object carry
// the same values; tests keep them equal.
package palette

// State colours, by loop state.
var State = map[string]string{
	"needs-you": "#f05940", "crashed": "#f05940", "running": "#e59039",
	"waiting": "#d7a658", "stopped": "#8a8d93", "done": "#76a8ff",
}

// Role colours, by who is working.
var Role = map[string]string{
	"coordinator": "#5b9cff", "implementer": "#c678dd", "reviewer": "#ff7eb6", "gate": "#3fb8af", "compare": "#4fc1e9",
}

// UI colours for the TUI's text and chrome. The page does not mirror them; it has its own CSS.
var UI = map[string]string{
	"text": "#eeeeef", "muted": "#b4b7bc", "dim": "#8a8d93", "accent": "#54a6d8", "border": "#292b2e", "selected": "#282a2d",
}
