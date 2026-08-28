package main

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// git runs one git command in dir and returns its trimmed stdout.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// gitOK runs a git command for its exit status alone.
func gitOK(dir string, args ...string) bool {
	_, err := git(dir, args...)
	return err == nil
}

// hasRef is the "does this ref exist" check, for both branches and commits.
func hasRef(dir, ref string) bool {
	return gitOK(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
}

// Worktree is one entry of `git worktree list`.
type Worktree struct {
	Path   string
	SHA    string // short
	Branch string // "(detached)" when there is none
}

// listWorktrees parses the porcelain listing, which is stable across versions.
func listWorktrees(main string) ([]Worktree, error) {
	out, err := git(main, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var wts []Worktree
	var cur *Worktree
	flush := func() {
		if cur != nil {
			wts = append(wts, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			cur = &Worktree{Path: strings.TrimPrefix(line, "worktree "), Branch: "(detached)"}
		case cur == nil:
			// keep scanning; a stanza always opens with "worktree "
		case strings.HasPrefix(line, "HEAD "):
			sha := strings.TrimPrefix(line, "HEAD ")
			if len(sha) > 7 {
				sha = sha[:7]
			}
			cur.SHA = sha
		case strings.HasPrefix(line, "branch "):
			cur.Branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
		}
	}
	flush()
	return wts, nil
}

// worktreeOn finds the worktree checked out on a branch, if any.
func worktreeOn(wts []Worktree, branch string) string {
	for _, w := range wts {
		if w.Branch == branch {
			return w.Path
		}
	}
	return ""
}

// worktreeAt finds the worktree living at a path, if any.
func worktreeAt(wts []Worktree, path string) *Worktree {
	for i, w := range wts {
		if w.Path == path || realPath(w.Path) == realPath(path) {
			return &wts[i]
		}
	}
	return nil
}
