package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// DoList prints one repo's worktrees: branch, sha, and where it lives.
func DoList(cfg *Config, args []string) int {
	full := false
	var pos []string
	for _, a := range args {
		switch a {
		case "-f", "--full-path":
			full = true
		case "-l", "--list":
			// tolerated: `worktree list -l` and `worktree -l` mean the same thing
		default:
			if strings.HasPrefix(a, "-") {
				return fail(fmt.Sprintf("unknown option: %s", a), "usage: worktree list [-f] [<repo>]")
			}
			pos = append(pos, a)
		}
	}
	if len(pos) > 1 {
		return fail(fmt.Sprintf("too many arguments (got %q)", pos[1]), "usage: worktree list [-f] [<repo>]")
	}
	repoArg := ""
	if len(pos) == 1 {
		repoArg = pos[0]
	}

	repo, err := ResolveRepo(cfg, repoArg)
	if err != nil {
		return failResolve(cfg, repoArg, err)
	}
	wts, err := listWorktrees(repo.Root)
	if err != nil {
		return fail(err.Error())
	}
	PrintWorktrees(repo, wts, full)
	return 0
}

// PrintWorktrees lays the table out by hand: `git worktree list` pads paths to a
// fixed width and wraps badly in a narrow terminal.
func PrintWorktrees(repo *Repo, wts []Worktree, full bool) {
	cur := ""
	if top, err := git(".", "rev-parse", "--show-toplevel"); err == nil {
		cur = realPath(top)
	}

	locs, common := locations(repo, wts, full)

	plural := "s"
	if len(wts) == 1 {
		plural = ""
	}
	header := fmt.Sprintf("\n%s %s  %s", bold("▌"), bold(repo.Name),
		dim(fmt.Sprintf("%d worktree%s", len(wts), plural)))
	if common != "" {
		header += dim("  " + common)
	}
	fmt.Println(header)

	// 2 indent + 2 marker + branch + 2 gap + 7 sha + 2 gap + location
	avail := termWidth() - 4
	const fixed = 7 + 4 // the sha and the two gaps around it
	branchW, locW := 0, 0
	for i, w := range wts {
		branchW = max(branchW, width(w.Branch))
		locW = max(locW, width(locs[i]))
	}
	if !full && branchW+locW > avail-fixed {
		// Too wide: the location gets what it needs up to a third, branches take
		// the rest. Locations are short once the shared prefix is in the header.
		budget := avail - fixed
		locW = min(locW, max(10, budget/3))
		branchW = budget - locW
	}

	for i, w := range wts {
		mark := " "
		if cur != "" && realPath(w.Path) == cur {
			mark = green("*")
		}
		// Locations are paths: what tells them apart is at the end, so clip the
		// head. --full-path clips nothing, wrapping being the point.
		clip := clipLeft
		if full {
			clip = func(s string, _ int) string { return s }
		}
		if !full && branchW < 12 {
			// Too narrow for columns — stack the location under the branch.
			stackW := avail - fixed
			fmt.Printf("  %s %s  %s\n      %s\n", mark,
				cyan(ljust(clipRight(w.Branch, stackW), stackW)), yellow(w.SHA),
				dim(clip(locs[i], termWidth()-6)))
			continue
		}
		fmt.Printf("  %s %s  %s  %s\n", mark,
			cyan(ljust(clipRight(w.Branch, branchW), branchW)), yellow(w.SHA),
			dim(clip(locs[i], locW)))
	}
	fmt.Println()
}

// locations decides what to show in the path column, and what to hoist into the
// header. A worktree dir is usually just the branch name again, so show only
// where it lives and let the branch column carry the identity; when the dir name
// isn't the branch, show it all. Whatever every row shares moves to the header —
// that is the repetitive part, and the column is where space runs out.
func locations(repo *Repo, wts []Worktree, full bool) (locs []string, common string) {
	locs = make([]string, len(wts))
	for i, w := range wts {
		leaf := filepath.Base(w.Path)
		slug := slugify(w.Branch)
		switch {
		case full:
			locs[i] = w.Path
		case strings.EqualFold(leaf, slug) || realPath(w.Path) == repo.Root:
			// herdr and friends lowercase their dirs; still "just the branch".
			loc := tildePath(filepath.Dir(w.Path)) + "/"
			locs[i] = strings.TrimSuffix(loc, repo.Name+"/") // the header names the repo
		default:
			locs[i] = tildePath(w.Path)
		}
	}
	if full || len(wts) < 2 {
		return locs, ""
	}

	common = commonDir(locs)
	if common == "" {
		return locs, ""
	}
	for i, l := range locs {
		rel := strings.TrimPrefix(strings.TrimPrefix(l, common), "/")
		if rel == "" {
			rel = "./"
		}
		locs[i] = rel
	}
	return locs, common
}

// commonDir is the directory every location shares, or "" when that is nothing
// worth hoisting ("~" on its own tells you nothing).
func commonDir(locs []string) string {
	shared := strings.Split(strings.TrimSuffix(locs[0], "/"), "/")
	for _, l := range locs[1:] {
		segs := strings.Split(strings.TrimSuffix(l, "/"), "/")
		n := min(len(shared), len(segs))
		i := 0
		for ; i < n && shared[i] == segs[i]; i++ {
		}
		shared = shared[:i]
	}
	if len(shared) < 2 {
		return ""
	}
	return strings.Join(shared, "/")
}

// termWidth prefers COLUMNS, falls back to tput, then to a sane default.
func termWidth() int {
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return clampWidth(n)
	}
	if out, err := exec.Command("tput", "cols").Output(); err == nil {
		if n, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && n > 0 {
			return clampWidth(n)
		}
	}
	return 100
}

func clampWidth(n int) int {
	if n < 30 {
		return 30
	}
	return n
}
