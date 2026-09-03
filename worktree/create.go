package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DoCreate is the default command: make a worktree for a branch.
func DoCreate(cfg *Config, args []string) int {
	base := ""
	noFetch := false
	var pos []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-b" || a == "--base":
			i++
			if i >= len(args) {
				return fail("--base needs a ref")
			}
			base = args[i]
		case strings.HasPrefix(a, "--base="):
			base = strings.TrimPrefix(a, "--base=")
		case a == "--no-fetch":
			noFetch = true
		case strings.HasPrefix(a, "-"):
			return fail(fmt.Sprintf("unknown option: %s", a), "try: worktree --help")
		default:
			pos = append(pos, a)
		}
	}

	if len(pos) == 0 {
		return fail("branch name required", "usage: worktree add [options] [<repo>] <branch>")
	}
	if len(pos) > 2 {
		return fail(fmt.Sprintf("too many arguments (got %q)", pos[2]),
			"usage: worktree add [options] [<repo>] <branch>")
	}
	repoArg, branch := "", pos[0]
	if len(pos) == 2 {
		repoArg, branch = pos[0], pos[1]
	}

	repo, err := ResolveRepo(cfg, repoArg)
	if err != nil {
		return failResolve(cfg, repoArg, err)
	}
	s := repo.Settings
	if noFetch {
		s.Fetch = false
	}
	if base != "" {
		s.Base = base
	}

	if !gitOK(repo.Root, "check-ref-format", "--branch", branch) {
		return fail("invalid branch name: " + branch)
	}

	dest, err := DestFor(s, repo, branch)
	if err != nil {
		return fail(err.Error(), "from "+cfg.Source)
	}

	wts, err := listWorktrees(repo.Root)
	if err != nil {
		return fail(err.Error())
	}

	// ---- destination must be free ----
	if lexists(dest) {
		if w := worktreeAt(wts, dest); w != nil {
			return fail(fmt.Sprintf("path already exists and is a worktree on branch %q", w.Branch), dest)
		}
		return fail("path already exists", dest,
			"hint: if it's a leftover, remove it and run: git -C "+tildePath(repo.Root)+" worktree prune")
	}

	if s.Fetch && hasRemote(repo.Root, "origin") {
		fmt.Println(dim("fetching origin…"))
		if _, err := git(repo.Root, "fetch", "--quiet", "origin"); err != nil {
			return fail(err.Error())
		}
		if wts, err = listWorktrees(repo.Root); err != nil {
			return fail(err.Error())
		}
	}

	// ---- branch already checked out somewhere? ----
	if at := worktreeOn(wts, branch); at != "" {
		return fail(fmt.Sprintf("branch %q is already checked out at", branch), at)
	}

	// ---- pick the action ----
	var action string
	var addArgs []string
	switch {
	case hasRef(repo.Root, "refs/heads/"+branch):
		action = "Checking out existing local branch " + cyan(branch)
		addArgs = []string{dest, branch}
	case hasRef(repo.Root, "refs/remotes/origin/"+branch):
		action = "Checking out existing remote branch " + cyan("origin/"+branch) +
			" " + dim("(new local tracking branch)")
		addArgs = []string{"--track", "-b", branch, dest, "origin/" + branch}
	default:
		ref, err := resolveBase(repo.Root, s.Base)
		if err != nil {
			return fail(err.Error(), "hint: pass a base explicitly — --base <ref>")
		}
		action = "Creating new branch " + cyan(branch) + " from " + cyan(ref)
		addArgs = []string{"-b", branch, dest, ref}
	}

	fmt.Println(action)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fail(err.Error())
	}
	if _, err := git(repo.Root, append([]string{"worktree", "add", "--quiet"}, addArgs...)...); err != nil {
		return fail(err.Error())
	}

	// ---- copy local-only files ----
	var copied []string
	for _, item := range s.Copy {
		src := filepath.Join(repo.Root, item)
		if !lexists(src) {
			continue
		}
		if err := copyPath(src, filepath.Join(dest, item)); err != nil {
			return fail(err.Error())
		}
		copied = append(copied, item)
	}

	// The path appears once, on the cd line, so it stays copy-pasteable.
	sha, _ := git(dest, "rev-parse", "--short", "HEAD")
	fmt.Printf("%s %s  %s\n", green("✓"), cyan(branch), yellow(sha))
	if len(copied) > 0 {
		fmt.Println(dim("  copied " + strings.Join(copied, " ")))
	}
	fmt.Printf("\ncd %s\n", dest)
	return 0
}

// resolveBase turns the configured base into a real ref. origin/HEAD means
// "whatever origin's default branch is", which differs per repo.
func resolveBase(root, want string) (string, error) {
	if want == "" {
		want = defaultBase
	}
	if want != "origin/HEAD" {
		if !hasRef(root, want) {
			return "", fmt.Errorf("base ref not found: %s", want)
		}
		return want, nil
	}
	if ref, err := git(root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		return ref, nil
	}
	for _, c := range []string{"origin/main", "origin/master", "main", "master"} {
		if hasRef(root, c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("could not work out the default branch " +
		"(looked for origin/HEAD, origin/main, origin/master, main, master)")
}

func hasRemote(root, name string) bool {
	out, err := git(root, "remote")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == name {
			return true
		}
	}
	return false
}

// fail prints a headline plus indented detail lines and returns the exit code.
func fail(headline string, detail ...string) int {
	fmt.Fprintln(os.Stderr, bold("error:")+" "+headline)
	for _, d := range detail {
		for _, line := range strings.Split(d, "\n") {
			fmt.Fprintln(os.Stderr, "       "+line)
		}
	}
	return 1
}

// failResolve explains a repo lookup failure in terms of what the user typed.
// A name only ever comes from the config, so a miss is a config question.
func failResolve(cfg *Config, arg string, err error) int {
	if arg == "" {
		return fail(err.Error(),
			"cwd: "+tildePath(mustCwd()),
			"hint: pass the repo explicitly — worktree add <repo> <branch>")
	}
	if looksLikePath(arg) {
		return fail(err.Error())
	}
	if names := cfg.RepoNames(); len(names) > 0 {
		return fail(err.Error(), "configured repos:", "  "+strings.Join(names, "\n  "))
	}
	if len(cfg.Repos) == 0 {
		return fail(err.Error(),
			"no [[repos]] blocks in "+cfg.Source,
			"add one:",
			"  [[repos]]",
			"  location = \"~/code/some-org/repos/*\"",
			"or pass a path: worktree add ../other-repo <branch>")
	}
	return fail(err.Error(),
		"the [[repos]] blocks in "+cfg.Source+" match no repo by that name",
		"check them with: worktree config")
}

func mustCwd() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "?"
	}
	return cwd
}
