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

// looksLikePath reports whether an argument is spelled as a path rather than a name.
func looksLikePath(a string) bool {
	return strings.HasPrefix(a, "~") || strings.Contains(a, string(os.PathSeparator))
}

// knownSkill reports whether any root has an entry with this name.
func knownSkill(cfg *Config, name string) bool {
	if name == "." || name == ".." {
		return false
	}
	for _, r := range cfg.Roots {
		if lexists(filepath.Join(r.Path, name)) {
			return true
		}
	}
	return false
}

// isDestArg reports whether a trailing argument names a dest: a root label, a
// path, or a bare relative agent dir such as .claude or skills. Any other bare
// name is taken as a skill even if a dir of that name exists here, so a mistyped
// skill cannot turn into a dest; ./name says it is a dir.
func isDestArg(cfg *Config, a string) bool {
	if _, ok := cfg.Root(a); ok || looksLikePath(a) {
		return true
	}
	if knownSkill(cfg, a) || (a != "skills" && !strings.HasPrefix(a, ".")) {
		return false
	}
	path := expandPath(a)
	return isDir(path) &&
		(filepath.Base(path) == "skills" || isDir(filepath.Join(path, "skills")) || looksLikeConfigDir(cfg, path))
}

// splitArgs separates skill names from dests by position: the first argument is
// always a skill, and the longest run of dests at the end are the dests. The
// error names the argument that made the split impossible.
func splitArgs(cfg *Config, args []string) (skills, dests []string, err error) {
	if len(args) == 0 {
		return nil, nil, destErrorf("no skill or dest given")
	}
	i := len(args)
	for i > 1 && isDestArg(cfg, args[i-1]) {
		i--
	}
	skills, dests = args[:i], args[i:]
	for _, a := range skills {
		if looksLikePath(a) {
			return nil, nil, destErrorf("%q is a path, but a skill name is expected there (skills first, then dests)", a)
		}
		if _, ok := cfg.Root(a); ok && !knownSkill(cfg, a) {
			return nil, nil, destErrorf("%q is a root label, but a skill name is expected there (skills first, then dests)", a)
		}
	}
	if len(args) == 1 {
		return nil, nil, destErrorf("%q is the only argument; both a skill and a dest are needed", args[0])
	}
	if last := args[len(args)-1]; len(dests) == 0 && isDir(expandPath(last)) {
		return nil, nil, destErrorf("no dest: %q is read as a skill name; write ./%s if you mean the directory", last, last)
	}
	if len(dests) == 0 {
		return nil, nil, destErrorf("no dest: %q is not a root label, a path or an agent config dir", args[len(args)-1])
	}
	return skills, dests, nil
}

// resolveDests resolves every dest argument, reporting each failure as it goes.
func resolveDests(cfg *Config, args []string, create bool) (dests []Dest, rc int) {
	for _, a := range args {
		d, err := ResolveDest(cfg, a, create)
		if err != nil {
			fmt.Fprintln(os.Stderr, errLine(err.Error()))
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

// DoLink symlinks skills out of the store into one or more dests. --force also
// replaces a symlink that points elsewhere, but never a real directory.
func DoLink(cfg *Config, args []string) int {
	rest := filterNames(args, func(a string) bool { return a != "--force" && a != "-f" })
	force := len(rest) < len(args)
	args = rest

	names, destArgs, err := splitArgs(cfg, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprint(os.Stderr, linkUsage)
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
			fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: %s is not a real directory", bold(n), tildePath(src))))
		default:
			fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: no such skill in the store (%s)", bold(n), tildePath(store))))
			if where := realCopiesElsewhere(cfg, n); len(where) > 0 {
				fmt.Fprintln(os.Stderr, dim(fmt.Sprintf("     it is a real dir in: %s — move it to the store first",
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
			fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: that's the store itself", d.Label)))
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
				os.Remove(path)
				if err := makeLink(s.path, path, d.Path); err != nil {
					fmt.Fprintln(os.Stderr, errLine(err.Error()))
					rc = 1
					continue
				}
				fmt.Println(okLine(fmt.Sprintf("%s -> %s (replaced broken link)", bold(s.name), blue(d.Label))))
			case isLink && force:
				old, _ := os.Readlink(path)
				if err := os.Remove(path); err != nil {
					fmt.Fprintln(os.Stderr, errLine(err.Error()))
					rc = 1
					continue
				}
				if err := makeLink(s.path, path, d.Path); err != nil {
					fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%v (removed the old link -> %s)", err, tildePath(old))))
					rc = 1
					continue
				}
				fmt.Println(okLine(fmt.Sprintf("%s -> %s (replaced link to %s)",
					bold(s.name), blue(d.Label), tildePath(old))))
			case isLink:
				fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: %s link points elsewhere -> %s — pass --force to replace it",
					bold(s.name), d.Label, tildePath(realPath(path)))))
				rc = 1
			case err == nil:
				fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: %s already has a real directory — not clobbering",
					bold(s.name), d.Label)))
				rc = 1
			default:
				if err := makeLink(s.path, path, d.Path); err != nil {
					fmt.Fprintln(os.Stderr, errLine(err.Error()))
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

// DoUnlink removes symlinks. It never deletes a real directory.
func DoUnlink(cfg *Config, args []string) int {
	names, destArgs, err := splitArgs(cfg, args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprint(os.Stderr, unlinkUsage)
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
				fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: refusing to unlink from the store (%s)", bold(n), d.Label)))
				rc = 1
				continue
			}
			path := filepath.Join(d.Path, n)
			fi, err := os.Lstat(path)
			switch {
			case err == nil && fi.Mode()&fs.ModeSymlink != 0:
				broken := ""
				if !pathExists(path) {
					broken = dim(" (was broken)")
				}
				os.Remove(path)
				fmt.Println(okLine(fmt.Sprintf("unlinked %s from %s%s", bold(n), blue(d.Label), broken)))
			case err != nil:
				fmt.Println(noopLine(fmt.Sprintf("%s not linked in %s", bold(n), blue(d.Label))))
			default:
				fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: %s holds a real directory, not a link — refusing to delete",
					bold(n), d.Label)))
				rc = 1
			}
		}
	}
	return rc
}
