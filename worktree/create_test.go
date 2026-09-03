package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// setupClone gives a source repo and a clone of it, which is what a real
// checkout looks like: a working copy with an origin and an origin/HEAD.
func setupClone(t *testing.T) (home, source, clone string) {
	t.Helper()
	home = testHome(t)
	source = initRepo(t, filepath.Join(home, "source", "relay"))
	clone = cloneRepo(t, source, filepath.Join(home, "code", "repos", "relay"))
	return home, source, clone
}

func TestCreateNewBranch(t *testing.T) {
	home, _, clone := setupClone(t)
	writeFile(t, filepath.Join(clone, "mise.toml"), "[tools]\n")
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/code/worktrees/{repo}/{slug}"
	cfg.Copy = []string{"mise.toml"}

	out := capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "eng/123/thing"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})

	dest := filepath.Join(home, "code/worktrees/relay/eng-123-thing")
	if !isDir(dest) {
		t.Fatalf("worktree not created at %s\n%s", dest, out)
	}
	if got := gitOut(t, dest, "rev-parse", "--abbrev-ref", "HEAD"); got != "eng/123/thing" {
		t.Errorf("branch = %q", got)
	}
	if !lexists(filepath.Join(dest, "mise.toml")) {
		t.Error("mise.toml was not copied into the worktree")
	}
	// The branch starts from origin's default branch.
	if head, main := gitOut(t, dest, "rev-parse", "HEAD"), gitOut(t, clone, "rev-parse", "origin/main"); head != main {
		t.Errorf("new branch is not at origin/main (%s vs %s)", head, main)
	}
	if !strings.Contains(out, "cd "+dest) {
		t.Errorf("output should end with the cd line:\n%s", out)
	}
	if !strings.Contains(out, "copied mise.toml") {
		t.Errorf("output should mention the copied file:\n%s", out)
	}
}

// A [[repos]] block decides where the worktree lands, even when you are standing
// in the repo and never name it.
func TestCreateUsesMatchingRepoBlock(t *testing.T) {
	home, _, clone := setupClone(t)
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/fallback/{repo}/{slug}"
	cfg.Repos = []RepoEntry{
		{Location: "~/code/repos/relay",
			Overrides: Overrides{Worktrees: "~/code/worktrees/{repo}/{slug}"}},
		{Location: "~/code/repos/*",
			Overrides: Overrides{Worktrees: "~/wrong/{repo}/{slug}"}},
	}

	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if !isDir(filepath.Join(home, "code/worktrees/relay/feature")) {
		t.Error("the exact [[repos]] block should have decided the location")
	}
}

// A repo no block covers falls back to the globals.
func TestCreateFallsBackToGlobals(t *testing.T) {
	home, _, clone := setupClone(t)
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/fallback/{repo}/{slug}"
	cfg.Repos = []RepoEntry{{Location: "~/elsewhere/*"}}

	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if !isDir(filepath.Join(home, "fallback/relay/feature")) {
		t.Error("an unconfigured repo should use the globals")
	}
}

// The repo named on the command line comes from the config, and brings its own
// settings with it.
func TestCreateByConfiguredName(t *testing.T) {
	home, _, clone := setupClone(t)
	writeFile(t, filepath.Join(clone, "mise.toml"), "[tools]\n")
	t.Chdir(mkDir(t, filepath.Join(home, "elsewhere")))

	cfg, err := ParseConfig(`
worktrees = "~/fallback/{repo}/{slug}"

[[repos]]
location  = "~/code/repos/*"
worktrees = "~/code/worktrees/{repo}/{slug}"
copy      = ["mise.toml"]
fetch     = false
`, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}

	capture(t, func() {
		if rc := DoCreate(cfg, []string{"relay", "eng/1/x"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	dest := filepath.Join(home, "code/worktrees/relay/eng-1-x")
	if !isDir(dest) {
		t.Fatalf("worktree not created at %s", dest)
	}
	if !lexists(filepath.Join(dest, "mise.toml")) {
		t.Error("the repos block's copy list was not applied")
	}
}

// A name that is not configured is an error, and the message says what is.
func TestCreateUnknownRepoNameFails(t *testing.T) {
	home, _, _ := setupClone(t)
	t.Chdir(mkDir(t, filepath.Join(home, "elsewhere")))

	cfg, err := ParseConfig("[[repos]]\nlocation = \"~/code/repos/*\"\n", "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	rc := quiet(t, func() int {
		return capturedRC(t, func() int { return DoCreate(cfg, []string{"nope", "branch"}) })
	})
	if rc == 0 {
		t.Fatal("an unconfigured repo name should fail")
	}

	// The repo exists on disk but is not covered by any block: still an error.
	initRepo(t, filepath.Join(home, "somewhere-else", "orphan"))
	rc = quiet(t, func() int {
		return capturedRC(t, func() int { return DoCreate(cfg, []string{"orphan", "branch"}) })
	})
	if rc == 0 {
		t.Error("a repo outside every [[repos]] block should not resolve by name")
	}
}

// A [[repos]] name changes what {repo} expands to.
func TestCreateNamedRepoRenamesTheDir(t *testing.T) {
	home, _, _ := setupClone(t)
	t.Chdir(mkDir(t, filepath.Join(home, "elsewhere")))

	cfg, err := ParseConfig(`
[[repos]]
name      = "rly"
location  = "~/code/repos/relay"
worktrees = "~/wt/{repo}/{slug}"
fetch     = false
`, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	capture(t, func() {
		if rc := DoCreate(cfg, []string{"rly", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if !isDir(filepath.Join(home, "wt/rly/feature")) {
		t.Error("{repo} should expand to the configured name")
	}
}

func TestCreateExistingLocalBranch(t *testing.T) {
	home, _, clone := setupClone(t)
	commitOn(t, clone, "local-only")
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"
	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "local-only"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})

	dest := filepath.Join(home, "wt/relay/local-only")
	if got := gitOut(t, dest, "rev-parse", "--abbrev-ref", "HEAD"); got != "local-only" {
		t.Errorf("branch = %q", got)
	}
	if got := gitOut(t, dest, "log", "-1", "--format=%s"); got != "local-only" {
		t.Errorf("the existing branch's commit is missing: %q", got)
	}
}

func TestCreateTracksRemoteBranch(t *testing.T) {
	home, source, clone := setupClone(t)
	commitOn(t, source, "from-origin")
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"
	capture(t, func() {
		if rc := DoCreate(cfg, []string{"from-origin"}); rc != 0 { // fetch on purpose
			t.Fatalf("exit %d", rc)
		}
	})

	dest := filepath.Join(home, "wt/relay/from-origin")
	up, err := git(dest, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}")
	if err != nil {
		t.Fatal(err)
	}
	if up != "origin/from-origin" {
		t.Errorf("upstream = %q, want origin/from-origin", up)
	}
}

func TestCreateRefusesDuplicates(t *testing.T) {
	home, _, clone := setupClone(t)
	t.Chdir(clone)
	cfg := defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"

	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})

	// Same branch again: it is already checked out.
	rc := quiet(t, func() int {
		return capturedRC(t, func() int { return DoCreate(cfg, []string{"--no-fetch", "feature"}) })
	})
	if rc == 0 {
		t.Error("creating the same branch twice should fail")
	}

	// A different branch whose destination is already taken by a stray directory.
	mkDir(t, filepath.Join(home, "wt/relay/other"))
	rc = quiet(t, func() int {
		return capturedRC(t, func() int { return DoCreate(cfg, []string{"--no-fetch", "other"}) })
	})
	if rc == 0 {
		t.Error("an occupied destination should fail")
	}
}

func TestCreateRejectsBadInput(t *testing.T) {
	_, _, clone := setupClone(t)
	t.Chdir(clone)
	cfg := defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"

	tests := []struct {
		name string
		args []string
	}{
		{"no branch", []string{"--no-fetch"}},
		{"too many arguments", []string{"a", "b", "c"}},
		{"unknown option", []string{"--nope", "x"}},
		{"base without a value", []string{"--base"}},
		{"invalid branch name", []string{"--no-fetch", "bad..name"}},
		{"missing base ref", []string{"--no-fetch", "--base", "origin/nope", "x"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rc := quiet(t, func() int {
				return capturedRC(t, func() int { return DoCreate(cfg, tc.args) })
			})
			if rc == 0 {
				t.Errorf("%v should have failed", tc.args)
			}
		})
	}
}

func TestCreateFromExplicitBase(t *testing.T) {
	home, _, clone := setupClone(t)
	commitOn(t, clone, "base-branch")
	t.Chdir(clone)

	cfg := defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"
	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", "--base", "base-branch", "derived"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})

	dest := filepath.Join(home, "wt/relay/derived")
	if got := gitOut(t, dest, "log", "-1", "--format=%s"); got != "base-branch" {
		t.Errorf("derived branch started from %q, want base-branch", got)
	}
}

func TestResolveBase(t *testing.T) {
	_, _, clone := setupClone(t)

	got, err := resolveBase(clone, "origin/HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got != "origin/main" {
		t.Errorf("origin/HEAD resolved to %q, want origin/main", got)
	}
	if got, err = resolveBase(clone, ""); err != nil || got != "origin/main" {
		t.Errorf("empty base = %q, %v", got, err)
	}
	if _, err = resolveBase(clone, "origin/nope"); err == nil {
		t.Error("expected an error for a missing base ref")
	}

	// A repo with no origin at all still finds its default branch.
	home := testHome(t)
	solo := initRepo(t, filepath.Join(home, "solo"))
	if got, err = resolveBase(solo, "origin/HEAD"); err != nil || got != "main" {
		t.Errorf("solo repo base = %q, %v", got, err)
	}
}

// capturedRC runs fn with stdout swallowed and returns its exit code.
func capturedRC(t *testing.T, fn func() int) int {
	t.Helper()
	rc := 0
	capture(t, func() { rc = fn() })
	return rc
}
