package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoInitWritesAValidConfig(t *testing.T) {
	home := testHome(t)
	t.Chdir(mkDir(t, filepath.Join(home, "nowhere")))

	out := capture(t, func() {
		if rc := DoInit("", nil); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	path := filepath.Join(home, ".config", configSubdir, configName)
	if !lexists(path) {
		t.Fatalf("no config written at %s\n%s", path, out)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig(string(data), path)
	if err != nil {
		t.Fatalf("the file it wrote does not parse: %v", err)
	}
	if cfg.Worktrees != defaultWorktrees || cfg.Base != defaultBase {
		t.Errorf("written config does not match the defaults: %+v", cfg)
	}

	// It refuses to clobber, unless told to.
	if rc := quiet(t, func() int { return capturedRC(t, func() int { return DoInit("", nil) }) }); rc == 0 {
		t.Error("a second init should refuse to overwrite")
	}
	capture(t, func() {
		if rc := DoInit("", []string{"--force"}); rc != 0 {
			t.Errorf("--force should overwrite, got exit %d", rc)
		}
	})
	if rc := quiet(t, func() int { return capturedRC(t, func() int { return DoInit("", []string{"nonsense"}) }) }); rc == 0 {
		t.Error("an unknown argument should fail")
	}
}

func TestDoInitSeedsFromTheCurrentRepo(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "org", "relay"))
	t.Chdir(repo)

	capture(t, func() { DoInit("", nil) })
	data, err := os.ReadFile(filepath.Join(home, ".config", configSubdir, configName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "~/code/org") {
		t.Errorf("init should seed the example from the current repo:\n%s", data)
	}
}

func TestDoConfigShowsWhatApplies(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "repos", "relay"))
	initRepo(t, filepath.Join(home, "code", "repos", "api"))
	t.Chdir(repo)

	cfg, err := ParseConfig(`
worktrees = "~/fallback/{repo}/{slug}"
base      = "origin/HEAD"

[[repos]]
location  = "~/code/repos/*"
worktrees = "~/code/worktrees/{repo}/{slug}"
copy      = ["mise.toml"]
`, filepath.Join(home, ".config/worktree/config.toml"))
	if err != nil {
		t.Fatal(err)
	}

	out := capture(t, func() {
		if rc := DoConfig(cfg); rc != 0 {
			t.Fatalf("exit %d", rc)
		}
	})
	for _, want := range []string{
		"CONFIG", "~/fallback/{repo}/{slug}", "~/code/repos/*",
		"api relay", // the glob says which repos it actually registers
		"HERE", "~/code/repos/relay", "~/code/worktrees/relay/{slug}", "mise.toml",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("config output is missing %q:\n%s", want, out)
		}
	}
}

// With no [[repos]] blocks, `config` should say name lookup is not available.
func TestDoConfigWithoutRepos(t *testing.T) {
	home := testHome(t)
	t.Chdir(initRepo(t, filepath.Join(home, "code", "solo")))

	out := capture(t, func() { DoConfig(defaultConfig()) })
	if !strings.Contains(out, "has nothing to look up") {
		t.Errorf("expected the empty-registry note:\n%s", out)
	}
	if !strings.Contains(out, "globals") {
		t.Errorf("an unmatched repo should say it fell back to the globals:\n%s", out)
	}
}

func TestDoConfigOutsideARepo(t *testing.T) {
	home := testHome(t)
	t.Chdir(mkDir(t, filepath.Join(home, "nowhere")))

	out := capture(t, func() { DoConfig(defaultConfig()) })
	if !strings.Contains(out, "not inside a git repository") {
		t.Errorf("expected the outside-a-repo note:\n%s", out)
	}
	if !strings.Contains(out, "worktree init") {
		t.Errorf("built-in defaults should point at init:\n%s", out)
	}
}
