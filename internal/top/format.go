package top

import "strings"

var families = []string{"sonnet", "opus", "haiku", "fable"}

// shortModel turns a model id into the short name a narrow column fits; the
// same table as herdr/desktop/mods/tyson-loops/format.js.
func shortModel(name string) string {
	for _, f := range families {
		if strings.HasPrefix(name, "claude-"+f) {
			return f
		}
	}
	if r := []rune(name); len(r) > 8 {
		return string(r[:8])
	}
	return name
}
