package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestListWorktrees(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "repos", "relay"))
	sh(t, repo, "git", "worktree", "add", "--quiet", "-b", "eng/1", filepath.Join(home, "code/worktrees/relay/eng-1"))

	wts, err := listWorktrees(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(wts) != 2 {
		t.Fatalf("got %d worktrees, want 2: %+v", len(wts), wts)
	}
	if wts[0].Branch != "main" || wts[1].Branch != "eng/1" {
		t.Errorf("branches = %q, %q", wts[0].Branch, wts[1].Branch)
	}
	if len(wts[0].SHA) != 7 {
		t.Errorf("sha = %q, want it shortened", wts[0].SHA)
	}
	if at := worktreeOn(wts, "eng/1"); at == "" {
		t.Error("worktreeOn did not find the branch")
	}
	if worktreeOn(wts, "nope") != "" {
		t.Error("worktreeOn invented a match")
	}
	if worktreeAt(wts, repo) == nil {
		t.Error("worktreeAt did not find the main checkout")
	}
}

func TestListWorktreesDetached(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "relay"))
	sh(t, repo, "git", "worktree", "add", "--quiet", "--detach", filepath.Join(home, "wt", "loose"))

	wts, err := listWorktrees(repo)
	if err != nil {
		t.Fatal(err)
	}
	if wts[1].Branch != "(detached)" {
		t.Errorf("branch = %q, want (detached)", wts[1].Branch)
	}
}

func TestLocations(t *testing.T) {
	home := testHome(t)
	repo := &Repo{Name: "relay", Root: filepath.Join(home, "code", "repos", "relay")}
	wts := []Worktree{
		{Path: repo.Root, Branch: "main"},
		{Path: filepath.Join(home, "code/worktrees/relay/eng-1"), Branch: "eng/1"},
		{Path: filepath.Join(home, "elsewhere/scratch"), Branch: "side"},
	}

	// Nothing but "~" is shared here, which is not worth a header.
	got, common := locations(repo, wts, false)
	want := []string{"~/code/repos/", "~/code/worktrees/", "~/elsewhere/scratch"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("locations[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if common != "" {
		t.Errorf("common = %q, want nothing hoisted", common)
	}

	full, common := locations(repo, wts, true)
	if full[1] != wts[1].Path || common != "" {
		t.Errorf("full path = %q / %q, want the whole thing", full[1], common)
	}
}

func TestLocationsHoistSharedPrefix(t *testing.T) {
	home := testHome(t)
	repo := &Repo{Name: "relay", Root: filepath.Join(home, "code", "repos", "relay")}
	wts := []Worktree{
		{Path: repo.Root, Branch: "main"},
		{Path: filepath.Join(home, "code/worktrees/relay/eng-1"), Branch: "eng/1"},
		{Path: filepath.Join(home, "code/worktrees/relay/eng-2"), Branch: "eng/2"},
	}

	got, common := locations(repo, wts, false)
	if common != "~/code" {
		t.Fatalf("common = %q, want ~/code", common)
	}
	want := []string{"repos/", "worktrees/", "worktrees/"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("locations[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestLocationsAllInOnePlace(t *testing.T) {
	home := testHome(t)
	repo := &Repo{Name: "relay", Root: filepath.Join(home, "wt", "relay")}
	wts := []Worktree{
		{Path: filepath.Join(home, "wt/relay/a"), Branch: "a"},
		{Path: filepath.Join(home, "wt/relay/b"), Branch: "b"},
	}
	got, common := locations(repo, wts, false)
	if common != "~/wt" {
		t.Fatalf("common = %q", common)
	}
	for i, l := range got {
		if l != "./" {
			t.Errorf("locations[%d] = %q, want ./ once everything is in the header", i, l)
		}
	}
}

func TestDoListOutput(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "repos", "relay"))
	sh(t, repo, "git", "worktree", "add", "--quiet", "-b", "eng/1", filepath.Join(home, "code/worktrees/relay/eng-1"))
	t.Chdir(repo)

	out := capture(t, func() {
		if rc := DoList(defaultConfig(), nil); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	for _, want := range []string{"relay", "2 worktrees", "main", "eng/1", "~/code", "worktrees/"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
	// The current worktree is marked.
	if !strings.Contains(out, "* main") {
		t.Errorf("the current worktree should be marked:\n%s", out)
	}

	full := capture(t, func() { DoList(defaultConfig(), []string{"-f"}) })
	if !strings.Contains(full, filepath.Join(home, "code/worktrees/relay/eng-1")) {
		t.Errorf("--full-path should show whole paths:\n%s", full)
	}
}

func TestDoListSingular(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "relay"))
	t.Chdir(repo)
	out := capture(t, func() { DoList(defaultConfig(), nil) })
	if !strings.Contains(out, "1 worktree\n") && !strings.Contains(out, "1 worktree ") {
		t.Errorf("one worktree should not be pluralised:\n%s", out)
	}
}

func TestDoListRejectsBadArgs(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "relay"))
	t.Chdir(repo)
	for _, args := range [][]string{{"--nope"}, {"a", "b"}} {
		rc := quiet(t, func() int { return capturedRC(t, func() int { return DoList(defaultConfig(), args) }) })
		if rc == 0 {
			t.Errorf("%v should have failed", args)
		}
	}
}

func TestClipping(t *testing.T) {
	if got := clipRight("ENG-1234-long-branch", 10); got != "ENG-1234-…" {
		t.Errorf("clipRight = %q", got)
	}
	if got := clipLeft("~/code/worktrees/relay", 10); got != "…ees/relay" {
		t.Errorf("clipLeft = %q", got)
	}
	if got := clipRight("short", 10); got != "short" {
		t.Errorf("clipRight should leave short strings alone: %q", got)
	}
}

func TestTermWidth(t *testing.T) {
	t.Setenv("COLUMNS", "42")
	if got := termWidth(); got != 42 {
		t.Errorf("termWidth = %d, want COLUMNS", got)
	}
	t.Setenv("COLUMNS", "5")
	if got := termWidth(); got != 30 {
		t.Errorf("termWidth = %d, want the 30 column floor", got)
	}
}
