package cli

import (
	"fmt"
	"strings"
)

// ShortScope shortens a scope of several space-separated items to its first
// item and " +<rest>" (a loop over 28 issues shows "mediakit#354 +27"). One
// item, or none, is returned as it is.
func ShortScope(scope string) string {
	f := strings.Fields(scope)
	if len(f) < 2 {
		return scope
	}
	return fmt.Sprintf("%s +%d", f[0], len(f)-1)
}
