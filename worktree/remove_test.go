package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// addWorktree creates one through the real create path, which is how a worktree
// under test gets made.
func addWorktree(t *testing.T, cfg *Config, branch string) {
	t.Helper()
	capture(t, func() {
		if rc := DoCreate(cfg, []string{"--no-fetch", branch}); rc != 0 {
			t.Fatalf("create %s: exit %d", branch, rc)
		}
	})
}

func removeCfg(t *testing.T) (home, clone string, cfg *Config) {
	t.Helper()
	home, _, clone = setupClone(t)
	t.Chdir(clone)
	cfg = defaultConfig()
	cfg.Worktrees = "~/wt/{repo}/{slug}"
	return home, clone, cfg
}

func TestRemoveClean(t *testing.T) {
	home, clone, cfg := removeCfg(t)
	addWorktree(t, cfg, "eng/123/thing")
	dest := filepath.Join(home, "wt/relay/eng-123-thing")

	out := capture(t, func() {
		if rc := DoRemove(cfg, []string{"eng/123/thing"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if lexists(dest) {
		t.Errorf("worktree still on disk at %s\n%s", dest, out)
	}
	if !hasRef(clone, "refs/heads/eng/123/thing") {
		t.Error("the branch should survive a plain remove")
	}
}

func TestRemoveBySlug(t *testing.T) {
	home, _, cfg := removeCfg(t)
	addWorktree(t, cfg, "eng/123/thing")

	capture(t, func() {
		if rc := DoRemove(cfg, []string{"eng-123-thing"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if lexists(filepath.Join(home, "wt/relay/eng-123-thing")) {
		t.Error("the directory name should work as well as the branch")
	}
}

func TestRemoveKeepsUncommittedWork(t *testing.T) {
	home, _, cfg := removeCfg(t)
	addWorktree(t, cfg, "feature")
	dest := filepath.Join(home, "wt/relay/feature")
	writeFile(t, filepath.Join(dest, "notes.txt"), "unsaved\n")

	rc := quiet(t, func() int {
		return capturedRC(t, func() int { return DoRemove(cfg, []string{"feature"}) })
	})
	if rc == 0 {
		t.Fatal("an untracked file should stop the removal")
	}
	if !lexists(dest) {
		t.Fatal("the worktree was removed anyway")
	}

	// Tracked-but-modified counts too.
	writeFile(t, filepath.Join(dest, "README.md"), "changed\n")
	rmFile(t, filepath.Join(dest, "notes.txt"))
	rc = quiet(t, func() int {
		return capturedRC(t, func() int { return DoRemove(cfg, []string{"feature"}) })
	})
	if rc == 0 || !lexists(dest) {
		t.Fatal("a modified tracked file should stop the removal too")
	}

	// --force goes ahead.
	capture(t, func() {
		if rc := DoRemove(cfg, []string{"--force", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if lexists(dest) {
		t.Error("--force should have removed it")
	}
}

func TestRemoveDeletesBranch(t *testing.T) {
	home, clone, cfg := removeCfg(t)

	// -d on a branch with nothing new on it: git is happy to delete it.
	addWorktree(t, cfg, "merged")
	capture(t, func() {
		if rc := DoRemove(cfg, []string{"-d", "merged"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if hasRef(clone, "refs/heads/merged") {
		t.Error("-d should have deleted the branch")
	}

	// -d on a branch with unmerged commits: refused, and the worktree is gone.
	addWorktree(t, cfg, "unmerged")
	dest := filepath.Join(home, "wt/relay/unmerged")
	writeFile(t, filepath.Join(dest, "x.txt"), "x\n")
	sh(t, dest, "git", "add", "-A")
	sh(t, dest, "git", "commit", "--quiet", "-m", "work")

	rc := quiet(t, func() int {
		return capturedRC(t, func() int { return DoRemove(cfg, []string{"-d", "unmerged"}) })
	})
	if rc == 0 {
		t.Error("-d should refuse to drop unmerged commits")
	}
	if !hasRef(clone, "refs/heads/unmerged") {
		t.Error("the unmerged branch should still exist")
	}
	if !lexists(dest) {
		t.Error("a refused -d should leave the worktree in place")
	}

	// -D removes both.
	capture(t, func() {
		if rc := DoRemove(cfg, []string{"-D", "unmerged"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if hasRef(clone, "refs/heads/unmerged") {
		t.Error("-D should have deleted the branch")
	}
}

func TestRemoveByRepoAndBranch(t *testing.T) {
	home, clone, cfg := removeCfg(t)
	addWorktree(t, cfg, "feature")
	cfg.Repos = []RepoEntry{{Location: filepath.Dir(clone) + "/*"}}
	t.Chdir(home)

	capture(t, func() {
		if rc := DoRemove(cfg, []string{"relay", "feature"}); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	if lexists(filepath.Join(home, "wt/relay/feature")) {
		t.Error("worktree <repo> <branch> should have removed it")
	}
}

func TestRemoveRejectsBadInput(t *testing.T) {
	_, clone, cfg := removeCfg(t)
	addWorktree(t, cfg, "feature")

	tests := []struct {
		name string
		args []string
	}{
		{"no branch", []string{"-f"}},
		{"too many arguments", []string{"a", "b", "c"}},
		{"unknown option", []string{"--nope", "feature"}},
		{"no such worktree", []string{"nope"}},
		{"the main checkout", []string{"main"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rc := quiet(t, func() int {
				return capturedRC(t, func() int { return DoRemove(cfg, tc.args) })
			})
			if rc == 0 {
				t.Errorf("%v should have failed", tc.args)
			}
		})
	}
	if !isDir(clone) {
		t.Error("the main checkout should be untouched")
	}
}

func TestSummarize(t *testing.T) {
	lines := []string{"a", "b", "c", "d"}
	if got := summarize(lines, 10); got != "a\nb\nc\nd" {
		t.Errorf("short list = %q", got)
	}
	got := summarize(lines, 2)
	if !strings.Contains(got, "and 2 more") || strings.Contains(got, "c") {
		t.Errorf("long list = %q", got)
	}
}
