// Package transcript finds Claude Code session transcripts, reads their
// activity incrementally, and keeps secrets out of anything it returns
// (docs/input-shapes.md section 5).
package transcript

import (
	"path"
	"strings"
	"unicode/utf8"
)

// DefaultSecrets are the secret-file globs matched against base names.
var DefaultSecrets = []string{".dev.vars", "*.env", ".env*", "CLAUDE.local.md"}

// wordBreak holds the characters that split a command into words, besides
// whitespace.
const wordBreak = "'\"`$()<>|;&="

func isBreak(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' ||
		strings.ContainsRune(wordBreak, r)
}

// Redact replaces each word whose base name matches DefaultSecrets or one of
// the extra globs with ‹redacted: <base>›. Words are split on whitespace and
// the characters '"`$()<>|;&=; the separators stay in place.
func Redact(text string, secrets []string) string {
	var out strings.Builder
	start := -1
	flush := func(end int) {
		w := text[start:end]
		start = -1
		if base, ok := secretBase(w, secrets); ok {
			out.WriteString("‹redacted: " + base + "›")
		} else {
			out.WriteString(w)
		}
	}
	for i, r := range text {
		if isBreak(r) {
			if start >= 0 {
				flush(i)
			}
			out.WriteRune(r)
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		flush(len(text))
	}
	return out.String()
}

func secretBase(word string, extra []string) (string, bool) {
	word = strings.TrimRight(word, "/")
	if word == "" {
		return "", false
	}
	base := path.Base(word)
	for _, g := range DefaultSecrets {
		if ok, _ := path.Match(g, base); ok {
			return base, true
		}
	}
	for _, g := range extra {
		g = strings.TrimSpace(g)
		if g == "" || strings.HasPrefix(g, "#") {
			continue
		}
		if ok, _ := path.Match(g, base); ok {
			return base, true
		}
	}
	return "", false
}

// truncRunes cuts s to at most n runes.
func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
