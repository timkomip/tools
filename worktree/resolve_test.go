package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveRepoFromCwd(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "relay"))
	cfg := defaultConfig()

	t.Chdir(repo)
	got, err := ResolveRepo(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "relay" || got.Root != repo {
		t.Errorf("got %+v, want relay at %s", got, repo)
	}

	// A subdirectory resolves to the same checkout.
	t.Chdir(mkDir(t, filepath.Join(repo, "a", "b")))
	if got, err = ResolveRepo(cfg, ""); err != nil {
		t.Fatal(err)
	} else if got.Root != repo {
		t.Errorf("from a subdir: root = %s, want %s", got.Root, repo)
	}
}

func TestResolveRepoFromLinkedWorktree(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "relay"))
	linked := filepath.Join(home, "code", "worktrees", "relay", "side")
	sh(t, repo, "git", "worktree", "add", "--quiet", "-b", "side", linked)

	t.Chdir(linked)
	got, err := ResolveRepo(defaultConfig(), "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Root != repo {
		t.Errorf("root = %s, want the main checkout %s", got.Root, repo)
	}
}

func TestResolveRepoNotAGitDir(t *testing.T) {
	home := testHome(t)
	t.Chdir(mkDir(t, filepath.Join(home, "elsewhere")))
	if _, err := ResolveRepo(defaultConfig(), ""); err == nil {
		t.Fatal("expected an error outside a repository")
	}
}

// A name resolves through the config only — the filesystem is not searched.
func TestResolveRepoByName(t *testing.T) {
	home := testHome(t)
	initRepo(t, filepath.Join(home, "code", "org", "relay"))
	mkDir(t, filepath.Join(home, "code", "org", "not-a-repo"))
	initRepo(t, filepath.Join(home, "code", "unlisted"))
	t.Chdir(home)

	cfg, err := ParseConfig("[[repos]]\nlocation = \"~/code/org/*\"\n", "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}

	got, err := ResolveRepo(cfg, "relay")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "relay" {
		t.Errorf("name = %q", got.Name)
	}
	for _, arg := range []string{"not-a-repo", "nope", "unlisted"} {
		if _, err := ResolveRepo(cfg, arg); err == nil {
			t.Errorf("%q should not resolve by name", arg)
		}
	}
	if names := cfg.RepoNames(); len(names) != 1 || names[0] != "relay" {
		t.Errorf("RepoNames() = %v, want [relay]", names)
	}
}

func TestResolveRepoFromPathArg(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "relay"))
	t.Chdir(mkDir(t, filepath.Join(home, "elsewhere")))
	cfg := defaultConfig()

	for _, arg := range []string{repo, "~/code/relay", "../code/relay"} {
		got, err := ResolveRepo(cfg, arg)
		if err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
		if got.Root != repo {
			t.Errorf("%s: root = %s, want %s", arg, got.Root, repo)
		}
	}
	if _, err := ResolveRepo(cfg, "~/elsewhere"); err == nil {
		t.Error("expected an error for a path that is not a repo")
	}
}

func TestDestFor(t *testing.T) {
	home := testHome(t)
	repo := &Repo{Name: "relay", Root: filepath.Join(home, "code", "repos", "relay")}

	tests := []struct {
		name, dir, branch, want string
	}{
		{
			name:   "relative resolves from the repo root",
			dir:    "../worktrees/{repo}/{slug}",
			branch: "eng/123/thing",
			want:   filepath.Join(home, "code/repos/worktrees/relay/eng-123-thing"),
		},
		{
			name:   "absolute with a tilde",
			dir:    "~/code/worktrees/{repo}/{slug}",
			branch: "feature",
			want:   filepath.Join(home, "code/worktrees/relay/feature"),
		},
		{
			name:   "parent placeholder",
			dir:    "{parent}/worktrees/{repo}/{slug}",
			branch: "x",
			want:   filepath.Join(home, "code/repos/worktrees/relay/x"),
		},
		{
			name:   "branch keeps its slashes when asked",
			dir:    "{repo_root}/../wt/{branch}",
			branch: "eng/1",
			want:   filepath.Join(home, "code/repos/wt/eng/1"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DestFor(Settings{Worktrees: tc.dir}, repo, tc.branch)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}

	if _, err := DestFor(Settings{Worktrees: "{nope}"}, repo, "x"); err == nil {
		t.Error("expected an error for an unknown placeholder")
	}
}

func TestCopyPath(t *testing.T) {
	home := testHome(t)
	src := mkDir(t, filepath.Join(home, "src"))
	writeFile(t, filepath.Join(src, "top.toml"), "a\n")
	writeFile(t, filepath.Join(src, "nested", "deep.txt"), "b\n")

	dst := filepath.Join(home, "dst")
	if err := copyPath(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"top.toml", "nested/deep.txt"} {
		if !lexists(filepath.Join(dst, rel)) {
			t.Errorf("%s was not copied", rel)
		}
	}
}

// A glob pointing at a directory that is not there is empty, not an error.
func TestRepoNamesIgnoresMissingDirs(t *testing.T) {
	home := testHome(t)
	cfg, err := ParseConfig("[[repos]]\nlocation = \""+filepath.Join(home, "gone")+"/*\"\n",
		"/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if names := cfg.RepoNames(); len(names) != 0 {
		t.Errorf("RepoNames() = %v, want none", names)
	}
	if _, err := ResolveRepo(cfg, "x"); err == nil || !strings.Contains(err.Error(), "no such repo") {
		t.Errorf("err = %v", err)
	}
}
