package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// destError is a dest that could not be resolved; the message is user-facing.
type destError struct{ msg string }

func (e destError) Error() string { return e.msg }

func destErrorf(format string, a ...any) error {
	return destError{fmt.Sprintf(format, a...)}
}

func looksLikeConfigDir(cfg *Config, path string) bool {
	for _, m := range cfg.Markers {
		if _, err := os.Lstat(filepath.Join(path, m)); err == nil {
			return true
		}
	}
	return false
}

// makeSkillsDir creates a missing skills dir, but only inside a dir that clearly
// belongs to an agent, so a typo cannot scatter skills/ dirs around the disk.
func makeSkillsDir(cfg *Config, path string) bool {
	parent := filepath.Dir(path)
	if filepath.Base(path) != "skills" || !isDir(parent) {
		return false
	}
	if !looksLikeConfigDir(cfg, parent) {
		return false
	}
	return os.Mkdir(path, 0o755) == nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// lexists does not follow symlinks, so a dangling link still counts as present.
func lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// pathExists follows symlinks, so a dangling link reads as missing.
func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// Dest is a resolved destination skills dir.
type Dest struct {
	Label   string
	Path    string
	Created bool // we had to create the skills dir
}

// ResolveDest turns a root label or a path into a skills dir. With create set,
// a missing skills/ inside an agent config dir is created rather than refused.
func ResolveDest(cfg *Config, arg string, create bool) (Dest, error) {
	for _, r := range cfg.Roots {
		if arg != r.Label {
			continue
		}
		if isDir(r.Path) {
			return Dest{r.Label, r.Path, false}, nil
		}
		if lexists(r.Path) {
			return Dest{}, destErrorf("root %q -> %s is not a directory", r.Label, tildePath(r.Path))
		}
		if create && makeSkillsDir(cfg, r.Path) {
			return Dest{r.Label, r.Path, true}, nil
		}
		return Dest{}, destErrorf("root %q -> %s does not exist", r.Label, tildePath(r.Path))
	}

	path := expandPath(arg)
	if isDir(path) {
		if filepath.Base(path) == "skills" {
			return Dest{labelFor(cfg, path), path, false}, nil
		}
		inner := filepath.Join(path, "skills")
		if isDir(inner) {
			return Dest{labelFor(cfg, inner), inner, false}, nil
		}
		if !looksLikeConfigDir(cfg, path) {
			return Dest{}, noMarkers(cfg, path)
		}
		if !create {
			return Dest{}, destErrorf("%s: no such directory", tildePath(inner))
		}
		if err := os.Mkdir(inner, 0o755); err != nil {
			return Dest{}, destErrorf("%s: %v", tildePath(inner), err)
		}
		return Dest{labelFor(cfg, inner), inner, true}, nil
	}
	if lexists(path) {
		return Dest{}, destErrorf("%s: not a directory", tildePath(path))
	}
	if create && makeSkillsDir(cfg, path) {
		return Dest{labelFor(cfg, path), path, true}, nil
	}
	return Dest{}, destErrorf("%s: no such directory", tildePath(path))
}

func noMarkers(cfg *Config, path string) error {
	var others []string
	for _, m := range cfg.Markers {
		if m != "skills" {
			others = append(others, m)
		}
	}
	return destErrorf("%s: not an agent config dir (no skills/ and none of: %s)",
		tildePath(path), strings.Join(others, ", "))
}

func labelFor(cfg *Config, skillsDir string) string {
	for _, r := range cfg.Roots {
		if r.Path == skillsDir {
			return r.Label
		}
	}
	return tildePath(skillsDir)
}

// linkStyle matches whatever convention the dir already uses.
func linkStyle(dir string) string {
	rel, abs := 0, 0
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "abs"
	}
	for _, de := range entries {
		if de.Type()&fs.ModeSymlink == 0 {
			continue
		}
		target, err := os.Readlink(filepath.Join(dir, de.Name()))
		if err != nil {
			continue
		}
		if filepath.IsAbs(target) {
			abs++
		} else {
			rel++
		}
	}
	if rel > abs {
		return "rel"
	}
	return "abs"
}

func makeLink(src, path, dir string) error {
	target := src
	if linkStyle(dir) == "rel" {
		rel, err := filepath.Rel(dir, src)
		if err != nil {
			return err
		}
		target = rel
	}
	return os.Symlink(target, path)
}

// splitArgs separates skill names from dests. A dest is a root label or a path.
func splitArgs(cfg *Config, args []string) (skills, dests []string) {
	labels := map[string]bool{}
	for _, r := range cfg.Roots {
		labels[r.Label] = true
	}
	for _, a := range args {
		isPath := strings.HasPrefix(a, "~") || strings.HasPrefix(a, "/") ||
			strings.HasPrefix(a, "./") || strings.HasPrefix(a, "../") ||
			strings.Contains(a, string(os.PathSeparator))
		if labels[a] || isPath {
			dests = append(dests, a)
		} else {
			skills = append(skills, a)
		}
	}
	return skills, dests
}

// validSkillName guards the paths built from a name: "." and ".." would point
// them at the skills dir itself or the agent's config dir.
func validSkillName(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.HasPrefix(n, "-") &&
		!strings.ContainsAny(n, "/"+string(os.PathSeparator))
}

// checkSkillNames reports every invalid name and whether all of them were valid.
func checkSkillNames(names []string) bool {
	ok := true
	for _, n := range names {
		if !validSkillName(n) {
			fmt.Println(errLine(fmt.Sprintf("%s: not a valid skill name", bold(n))))
			ok = false
		}
	}
	return ok
}

// resolveDests resolves every dest argument, reporting each failure as it goes.
func resolveDests(cfg *Config, args []string, create bool) (dests []Dest, rc int) {
	for _, a := range args {
		d, err := ResolveDest(cfg, a, create)
		if err != nil {
			fmt.Println(errLine(err.Error()))
			rc = 1
			continue
		}
		if d.Created {
			fmt.Println(okLine("created " + tildePath(d.Path)))
		}
		dests = append(dests, d)
	}
	return dests, rc
}

// DoLink symlinks skills out of the store into one or more dests.
func DoLink(cfg *Config, args []string) int {
	names, destArgs := splitArgs(cfg, args)
	if len(names) == 0 || len(destArgs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: skill-link link <skill>... <dest>...")
		return 2
	}
	if !checkSkillNames(names) {
		return 2
	}

	store := cfg.StoreDir()
	rc := 0

	// The store is the only place a skill may really live, so check there first.
	type source struct{ name, path string }
	var valid []source
	for _, n := range names {
		src := filepath.Join(store, n)
		fi, err := os.Lstat(src)
		switch {
		case err == nil && fi.IsDir() && fi.Mode()&fs.ModeSymlink == 0:
			valid = append(valid, source{n, src})
			continue
		case err == nil:
			fmt.Println(errLine(fmt.Sprintf("%s: %s is not a real directory", bold(n), tildePath(src))))
		default:
			fmt.Println(errLine(fmt.Sprintf("%s: no such skill in the store (%s)", bold(n), tildePath(store))))
			if where := realCopiesElsewhere(cfg, n); len(where) > 0 {
				fmt.Println(dim(fmt.Sprintf("     it is a real dir in: %s — move it to the store first",
					strings.Join(where, ", "))))
			}
		}
		rc = 1
	}
	if len(valid) == 0 {
		return rc
	}

	dests, destRC := resolveDests(cfg, destArgs, true)
	if destRC != 0 {
		rc = destRC
	}
	storeReal := realPath(store)
	kept := dests[:0]
	for _, d := range dests {
		if realPath(d.Path) == storeReal {
			fmt.Println(errLine(fmt.Sprintf("%s: that's the store itself", d.Label)))
			rc = 1
			continue
		}
		kept = append(kept, d)
	}
	if len(kept) == 0 {
		return rc
	}

	for _, s := range valid {
		srcReal := realPath(s.path)
		for _, d := range kept {
			path := filepath.Join(d.Path, s.name)
			fi, err := os.Lstat(path)
			isLink := err == nil && fi.Mode()&fs.ModeSymlink != 0
			switch {
			case isLink && pathExists(path) && realPath(path) == srcReal:
				fmt.Println(noopLine(fmt.Sprintf("%s -> %s already linked", bold(s.name), blue(d.Label))))
			case isLink && !pathExists(path):
				if err := os.Remove(path); err != nil {
					fmt.Println(errLine(fmt.Sprintf("%s: %v", bold(s.name), err)))
					rc = 1
					continue
				}
				if err := makeLink(s.path, path, d.Path); err != nil {
					fmt.Println(errLine(err.Error()))
					rc = 1
					continue
				}
				fmt.Println(okLine(fmt.Sprintf("%s -> %s (replaced broken link)", bold(s.name), blue(d.Label))))
			case isLink:
				fmt.Println(errLine(fmt.Sprintf("%s: %s link points elsewhere -> %s",
					bold(s.name), d.Label, tildePath(realPath(path)))))
				rc = 1
			case err == nil:
				fmt.Println(errLine(fmt.Sprintf("%s: %s already has a real directory — not clobbering",
					bold(s.name), d.Label)))
				rc = 1
			default:
				if err := makeLink(s.path, path, d.Path); err != nil {
					fmt.Println(errLine(err.Error()))
					rc = 1
					continue
				}
				fmt.Println(okLine(fmt.Sprintf("%s -> %s  %s", bold(s.name), blue(d.Label), dim(tildePath(path)))))
			}
		}
	}
	return rc
}

// realCopiesElsewhere finds roots holding a real directory for this skill.
func realCopiesElsewhere(cfg *Config, name string) []string {
	sc := ScanRoots(cfg, true)
	var out []string
	for _, r := range cfg.Roots {
		if e, ok := sc.Skills[name][r.Label]; ok && e.Kind == KindDir {
			out = append(out, r.Label)
		}
	}
	return out
}

// linkTarget returns where a symlink leads and whether that is an entry of the
// store. A broken link cannot be resolved, so its raw target is used instead,
// relative to the real dir holding the link.
func linkTarget(path, storeReal string) (target string, inStore bool) {
	target, err := filepath.EvalSymlinks(path)
	if err == nil {
		return target, filepath.Dir(target) == storeReal
	}
	target, err = os.Readlink(path)
	if err != nil {
		return path, false
	}
	if !filepath.IsAbs(target) {
		// Not Join: it would collapse "symlink/.." before the symlink is followed.
		target = realPath(filepath.Dir(path)) + string(os.PathSeparator) + target
	}
	// The link may spell the store by a symlinked path, so resolve the parent.
	parent, base := filepath.Split(strings.TrimRight(target, string(os.PathSeparator)))
	target = filepath.Join(realPath(parent), base)
	return target, filepath.Dir(target) == storeReal
}

// DoUnlink removes symlinks that point into the store, or any symlink with
// --force. It never deletes a real directory.
func DoUnlink(cfg *Config, args []string) int {
	force := false
	var rest []string
	for _, a := range args {
		if a == "--force" {
			force = true
			continue
		}
		rest = append(rest, a)
	}
	names, destArgs := splitArgs(cfg, rest)
	if len(names) == 0 || len(destArgs) == 0 {
		fmt.Fprintln(os.Stderr, "usage: skill-link unlink [--force] <skill>... <dest>...")
		return 2
	}
	if !checkSkillNames(names) {
		return 2
	}

	dests, rc := resolveDests(cfg, destArgs, false)
	if len(dests) == 0 {
		return rc
	}

	storeReal := realPath(cfg.StoreDir())
	for _, n := range names {
		for _, d := range dests {
			if realPath(d.Path) == storeReal {
				fmt.Println(errLine(fmt.Sprintf("%s: refusing to unlink from the store (%s)", bold(n), d.Label)))
				rc = 1
				continue
			}
			path := filepath.Join(d.Path, n)
			fi, err := os.Lstat(path)
			switch {
			case err == nil && fi.Mode()&fs.ModeSymlink != 0:
				target, inStore := linkTarget(path, storeReal)
				if !inStore && !force {
					fmt.Println(errLine(fmt.Sprintf("%s: %s link points to %s, not the store — pass --force to remove it",
						bold(n), d.Label, tildePath(target))))
					rc = 1
					continue
				}
				broken := ""
				if !pathExists(path) {
					broken = dim(" (was broken)")
				}
				if err := os.Remove(path); err != nil {
					fmt.Println(errLine(fmt.Sprintf("%s: %v", bold(n), err)))
					rc = 1
					continue
				}
				fmt.Println(okLine(fmt.Sprintf("unlinked %s from %s%s", bold(n), blue(d.Label), broken)))
			case err != nil:
				fmt.Println(noopLine(fmt.Sprintf("%s not linked in %s", bold(n), blue(d.Label))))
			default:
				fmt.Println(errLine(fmt.Sprintf("%s: %s holds a real directory, not a link — refusing to delete",
					bold(n), d.Label)))
				rc = 1
			}
		}
	}
	return rc
}
