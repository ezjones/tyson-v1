package api

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeGit struct {
	calls [][]string // dir, args...
	out   map[string]string
}

func (f *fakeGit) Run(_ context.Context, dir string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{dir}, args...))
	if s, ok := f.out[dir]; ok {
		return []byte(s + "\n"), nil
	}
	return nil, errors.New("not a repo")
}

func TestResolverSlugFormsArgvAndCache(t *testing.T) {
	g := &fakeGit{out: map[string]string{
		"/r/docreader":     "https://github.com/Acme/docReader.git",
		"/r/docsbase":     "git@github.com:acme/atlas.git",
		"/r/ssh":          "ssh://git@github.com/o/n",
		"/r/foreign":      "https://gitlab.com/o/n.git",
		"/r/tokenInUrl":   "https://user:secret@github.com/o/n.git",
		"/r/weird":        "https://github.com/o/n/extra.git",
		"/r/docreader/..x": "",
	}}
	rs := NewResolver(g, "/r")
	ctx := context.Background()
	for name, want := range map[string]string{
		"docreader": "Acme/docReader", "docsbase": "acme/atlas", "ssh": "o/n", "tokenInUrl": "o/n",
	} {
		if got, ok := rs.Slug(ctx, name); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"foreign", "weird", "missing", "../etc", "a/b", ""} {
		if got, ok := rs.Slug(ctx, name); ok {
			t.Errorf("%q resolved to %q", name, got)
		}
	}
	if want := []string{"/r/docreader", "remote", "get-url", "origin"}; !reflect.DeepEqual(g.calls[0], want) {
		t.Errorf("argv = %v, want %v", g.calls[0], want)
	}
	n := len(g.calls)
	rs.Slug(ctx, "docreader")
	rs.Slug(ctx, "docsbase")
	if len(g.calls) != n {
		t.Error("successful lookups are not cached")
	}
}
