package main

import (
	"fmt"
	"path/filepath"
	"strings"
)

// DoRemove deletes a worktree, and optionally its branch. Nothing uncommitted
// is thrown away unless --force says so.
func DoRemove(cfg *Config, args []string) int {
	force, delBranch, forceDelBranch := false, false, false
	var pos []string

	for _, a := range args {
		switch {
		case a == "-f" || a == "--force":
			force = true
		case a == "-d" || a == "--delete-branch":
			delBranch = true
		case a == "-D" || a == "--force-delete-branch":
			forceDelBranch = true
		case strings.HasPrefix(a, "-") && a != "-":
			return fail(fmt.Sprintf("unknown option: %s", a), removeUsage)
		default:
			pos = append(pos, a)
		}
	}

	if len(pos) == 0 {
		return fail("branch name required", removeUsage)
	}
	if len(pos) > 2 {
		return fail(fmt.Sprintf("too many arguments (got %q)", pos[2]), removeUsage)
	}
	repoArg, branch := "", pos[0]
	if len(pos) == 2 {
		repoArg, branch = pos[0], pos[1]
	}

	repo, err := ResolveRepo(cfg, repoArg)
	if err != nil {
		return failResolve(cfg, repoArg, err)
	}

	wts, err := listWorktrees(repo.Root)
	if err != nil {
		return fail(err.Error())
	}

	target := findWorktree(repo, wts, branch)
	if target == nil {
		return failNoWorktree(repo, wts, branch)
	}
	if realPath(target.Path) == repo.Root {
		return fail("that is the main checkout, not a worktree", tildePath(target.Path))
	}

	// Check this before removing anything: a -d that fails afterwards would
	// leave a branch with no worktree, and no way to retry with -D.
	if delBranch && !forceDelBranch && target.Branch != "(detached)" &&
		!branchIsMerged(repo.Root, target.Branch) {
		return fail(fmt.Sprintf("branch %s is not merged", cyan(target.Branch)),
			"nothing was removed",
			"hint: -D removes the worktree and deletes the branch anyway")
	}

	// ---- nothing uncommitted may be lost ----
	if !force {
		if dirty, err := dirtyFiles(target.Path); err != nil {
			return fail(err.Error())
		} else if len(dirty) > 0 {
			return fail(fmt.Sprintf("%s has uncommitted changes", cyan(target.Branch)),
				tildePath(target.Path), "", summarize(dirty, 10), "",
				"commit them, or pass --force to delete them")
		}
	}

	removeArgs := []string{"worktree", "remove", target.Path}
	if force {
		// Twice: git wants a second --force for a worktree with submodules.
		removeArgs = []string{"worktree", "remove", "--force", "--force", target.Path}
	}
	if _, err := git(repo.Root, removeArgs...); err != nil {
		return fail(err.Error())
	}

	fmt.Printf("%s removed %s  %s\n", green("✓"), cyan(target.Branch), dim(tildePath(target.Path)))

	// ---- the branch, if asked ----
	if !delBranch && !forceDelBranch {
		return 0
	}
	if target.Branch == "(detached)" {
		fmt.Println(dim("  no branch to delete (detached HEAD)"))
		return 0
	}
	if _, err := git(repo.Root, "branch", "-D", target.Branch); err != nil {
		return fail("worktree removed, but the branch was not deleted", err.Error())
	}
	fmt.Println(dim("  deleted branch " + target.Branch))
	return 0
}

// branchIsMerged is the question `git branch -d` asks: are these commits
// already somewhere else — the upstream if there is one, otherwise HEAD.
func branchIsMerged(root, branch string) bool {
	ref := "HEAD"
	if up, err := git(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name",
		branch+"@{u}"); err == nil && up != "" {
		ref = up
	}
	out, err := git(root, "branch", "--merged", ref, "--list", branch)
	return err == nil && strings.TrimSpace(out) != ""
}

const removeUsage = "usage: worktree remove [-f] [-d|-D] [<repo>] <branch>"

// findWorktree matches what the user typed against the branch first, then the
// path the config would have put it at, then the directory name.
func findWorktree(repo *Repo, wts []Worktree, arg string) *Worktree {
	for i, w := range wts {
		if w.Branch == arg {
			return &wts[i]
		}
	}
	if dest, err := DestFor(repo.Settings, repo, arg); err == nil {
		if w := worktreeAt(wts, dest); w != nil {
			return w
		}
	}
	slug := slugify(arg)
	for i, w := range wts {
		if leaf := filepath.Base(w.Path); strings.EqualFold(leaf, arg) || strings.EqualFold(leaf, slug) {
			return &wts[i]
		}
	}
	return nil
}

// dirtyFiles lists uncommitted work, untracked files included — those are the
// ones git itself would not bring back.
func dirtyFiles(dir string) ([]string, error) {
	out, err := git(dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// summarize shows the first n lines and counts the rest.
func summarize(lines []string, n int) string {
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	rest := len(lines) - n
	return strings.Join(lines[:n], "\n") + fmt.Sprintf("\n… and %d more", rest)
}

// failNoWorktree names what is actually there, since the branch is usually a
// near miss for one of them.
func failNoWorktree(repo *Repo, wts []Worktree, arg string) int {
	var others []string
	for _, w := range wts {
		if realPath(w.Path) != repo.Root {
			others = append(others, w.Branch)
		}
	}
	if len(others) == 0 {
		return fail(fmt.Sprintf("no worktree for %q", arg), repo.Name+" has no worktrees besides the main checkout")
	}
	return fail(fmt.Sprintf("no worktree for %q", arg), "worktrees:", "  "+strings.Join(others, "\n  "))
}
