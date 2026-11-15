package top

import "testing"

func TestShortModel(t *testing.T) {
	for in, want := range map[string]string{
		"claude-sonnet-5-5":      "sonnet",
		"claude-opus-5-5":        "opus",
		"claude-haiku-4-5":       "haiku",
		"claude-fable-1":         "fable",
		"gpt-4o-mini-extra-long": "gpt-4o-m",
		"short":                  "short",
		"":                       "",
	} {
		if got := shortModel(in); got != want {
			t.Errorf("shortModel(%q) = %q, want %q", in, got, want)
		}
	}
}
