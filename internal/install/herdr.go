// Package install copies the herdr desktop mod and layout into the herdr app config.
package install

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Herdr copies <src>/herdr/desktop/mods/tyson-loops (minus data.js) and
// layouts/tyson-loops.json into dest. An empty dest is the single match of
// <usersGlob>/*/.config/herdr-app. With dry set, it only prints the paths.
func Herdr(src, usersGlob, dest string, dry bool, w io.Writer) error {
	if dest == "" {
		m, err := filepath.Glob(filepath.Join(usersGlob, "*", ".config", "herdr-app"))
		if err != nil {
			return err
		}
		switch len(m) {
		case 0:
			return fmt.Errorf("no herdr-app config found under %s; pass --dest", usersGlob)
		case 1:
			dest = m[0]
		default:
			return fmt.Errorf("several herdr-app configs found (%v); pass --dest", m)
		}
	}
	base := filepath.Join(src, "herdr", "desktop")
	modSrc := filepath.Join(base, "mods", "tyson-loops")
	type job struct{ from, to string }
	var jobs []job
	err := filepath.WalkDir(modSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(modSrc, p)
		if d.IsDir() || rel == "data.js" {
			return nil
		}
		jobs = append(jobs, job{p, filepath.Join(dest, "mods", "tyson-loops", rel)})
		return nil
	})
	if err != nil {
		return err
	}
	jobs = append(jobs, job{filepath.Join(base, "layouts", "tyson-loops.json"), filepath.Join(dest, "layouts", "tyson-loops.json")})
	for _, j := range jobs {
		if _, err := os.Stat(j.from); err != nil {
			return err
		}
	}
	for _, j := range jobs {
		fmt.Fprintln(w, j.to)
		if dry {
			continue
		}
		b, err := os.ReadFile(j.from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(j.to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(j.to, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
