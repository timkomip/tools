package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type EntryKind int

const (
	KindDir    EntryKind = iota // a real skill directory
	KindLink                    // a symlink to a skill somewhere else
	KindBroken                  // a symlink whose target is gone
)

// Entry is one skill as it appears inside one root.
type Entry struct {
	Kind       EntryKind
	Path       string // where the entry itself lives
	Target     string // resolved target (== Path for a real dir)
	TargetRoot string // label of the root owning Target, "" if outside every root
	Hash       string // content hash, empty for broken links
	Mark       string // divergence group letter, set by MarkDivergence
}

// RootStatus is the per-root summary shown above the table.
type RootStatus struct {
	Label  string
	Path   string
	Exists bool
	Count  int
	Broken int
	Strays []string // loose files sitting in a skills dir
}

// Scan is the whole picture: every root, and every skill in every root.
type Scan struct {
	Roots  []RootStatus
	Skills map[string]map[string]*Entry // skill name -> root label -> entry
}

// Names returns the skill names in sorted order.
func (s *Scan) Names() []string {
	out := make([]string, 0, len(s.Skills))
	for name := range s.Skills {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (s *Scan) add(name, label string, e *Entry) {
	if s.Skills[name] == nil {
		s.Skills[name] = map[string]*Entry{}
	}
	s.Skills[name][label] = e
}

// ScanRoots walks every root and classifies what it finds.
func ScanRoots(cfg *Config, showHidden bool) *Scan {
	ignore := cfg.IgnoreSet()
	sc := &Scan{Skills: map[string]map[string]*Entry{}}

	type resolved struct{ label, path string }
	realRoots := make([]resolved, 0, len(cfg.Roots))
	for _, r := range cfg.Roots {
		fi, err := os.Stat(r.Path)
		sc.Roots = append(sc.Roots, RootStatus{
			Label:  r.Label,
			Path:   r.Path,
			Exists: err == nil && fi.IsDir(),
		})
		realRoots = append(realRoots, resolved{r.Label, realPath(r.Path)})
	}

	// owningRoot answers "which root does this resolved path live in?"
	owningRoot := func(target string) (label, skill string) {
		for _, rr := range realRoots {
			if target == rr.path {
				return rr.label, ""
			}
			if strings.HasPrefix(target, rr.path+string(os.PathSeparator)) {
				rest := target[len(rr.path)+1:]
				return rr.label, strings.SplitN(rest, string(os.PathSeparator), 2)[0]
			}
		}
		return "", ""
	}

	for i := range sc.Roots {
		root := &sc.Roots[i]
		if !root.Exists {
			continue
		}
		names, err := os.ReadDir(root.Path)
		if err != nil {
			continue
		}
		for _, de := range names {
			name := de.Name()
			if strings.HasPrefix(name, ".") && !showHidden {
				continue
			}
			full := filepath.Join(root.Path, name)
			isLink := de.Type()&fs.ModeSymlink != 0

			fi, statErr := os.Stat(full) // follows symlinks
			if isLink && statErr != nil {
				target, _ := os.Readlink(full)
				sc.add(name, root.Label, &Entry{Kind: KindBroken, Path: full, Target: target})
				root.Broken++
				continue
			}
			if statErr != nil || !fi.IsDir() {
				if !strings.HasPrefix(name, ".") {
					root.Strays = append(root.Strays, name)
				}
				continue
			}

			target := realPath(full)
			e := &Entry{Kind: KindDir, Path: full, Target: target, Hash: treeHash(target, ignore)}
			if isLink {
				e.Kind = KindLink
				e.TargetRoot, _ = owningRoot(target)
			}
			sc.add(name, root.Label, e)
			root.Count++
		}
	}
	return sc
}

// treeHash is a stable hash of a directory's file names and contents.
func treeHash(path string, ignore map[string]bool) string {
	type entry struct{ rel, sum string }
	var entries []entry

	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == path {
			return nil
		}
		if ignore[d.Name()] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(path, p)
		if relErr != nil {
			return nil
		}
		sum := "unreadable"
		if data, readErr := os.ReadFile(p); readErr == nil {
			sum = hex.EncodeToString(sha256Sum(data))
		}
		entries = append(entries, entry{rel, sum})
		return nil
	})

	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00%s\x00", e.rel, e.sum)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

func sha256Sum(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

// groupMark labels the i-th content group: a to z, then aa, ab and so on, the
// way a spreadsheet names its columns.
func groupMark(i int) string {
	mark := ""
	for ; i >= 0; i = i/26 - 1 {
		mark = string(rune('a'+i%26)) + mark
	}
	return mark
}

// MarkDivergence tags the real copies of a skill with a group letter whenever
// they are not all identical, and returns the names of those skills.
func MarkDivergence(cfg *Config, sc *Scan) []string {
	var diverged []string
	for _, name := range sc.Names() {
		perRoot := sc.Skills[name]
		var hashes []string
		for _, r := range cfg.Roots {
			e, ok := perRoot[r.Label]
			if !ok || e.Kind != KindDir {
				continue
			}
			if !contains(hashes, e.Hash) {
				hashes = append(hashes, e.Hash)
			}
		}
		if len(hashes) < 2 {
			continue
		}
		for _, e := range perRoot {
			if e.Kind == KindDir {
				e.Mark = groupMark(indexOf(hashes, e.Hash))
			}
		}
		diverged = append(diverged, name)
	}
	sort.Strings(diverged)
	return diverged
}

// Duplicates lists skills with two or more real copies that are byte-identical,
// grouped by content — those are the ones that could become symlinks.
func Duplicates(cfg *Config, sc *Scan) map[string][][]string {
	out := map[string][][]string{}
	for _, name := range sc.Names() {
		byHash := map[string][]string{}
		var order []string
		for _, r := range cfg.Roots {
			e, ok := sc.Skills[name][r.Label]
			if !ok || e.Kind != KindDir {
				continue
			}
			if _, seen := byHash[e.Hash]; !seen {
				order = append(order, e.Hash)
			}
			byHash[e.Hash] = append(byHash[e.Hash], r.Label)
		}
		var groups [][]string
		for _, h := range order {
			if len(byHash[h]) > 1 {
				groups = append(groups, byHash[h])
			}
		}
		if len(groups) > 0 {
			out[name] = groups
		}
	}
	return out
}

func contains(list []string, s string) bool { return indexOf(list, s) >= 0 }

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}
