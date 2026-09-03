package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseConfigDefaults(t *testing.T) {
	testHome(t)
	cfg, err := ParseConfig("", "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Worktrees != defaultWorktrees || cfg.Base != defaultBase || cfg.Fetch != defaultFetch {
		t.Errorf("empty config did not keep the defaults: %+v", cfg)
	}
	if len(cfg.Repos) != 0 {
		t.Errorf("empty config invented repos: %+v", cfg)
	}
}

func TestParseConfigOverrides(t *testing.T) {
	testHome(t)
	data := `
worktrees = "~/wt/{repo}/{slug}"
base      = "origin/develop"
copy      = ["mise.toml", ".env.local"]
fetch     = false

[[repos]]
location  = "~/code/a/*"
worktrees = "~/code/a-worktrees/{repo}/{slug}"

[[repos]]
name      = "relay"
location  = "~/code/b/fluent-relay"
copy      = ["mise.toml"]
fetch     = true
`
	cfg, err := ParseConfig(data, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Worktrees != "~/wt/{repo}/{slug}" || cfg.Base != "origin/develop" || cfg.Fetch {
		t.Errorf("globals not applied: %+v", cfg)
	}
	if !reflect.DeepEqual(cfg.Copy, []string{"mise.toml", ".env.local"}) {
		t.Errorf("copy = %v", cfg.Copy)
	}
	if len(cfg.Repos) != 2 {
		t.Fatalf("got %d repos, want 2", len(cfg.Repos))
	}
	if !cfg.Repos[0].Glob() || cfg.Repos[0].Worktrees != "~/code/a-worktrees/{repo}/{slug}" {
		t.Errorf("glob entry = %+v", cfg.Repos[0])
	}
	if cfg.Repos[1].Name != "relay" || cfg.Repos[1].Glob() {
		t.Errorf("named entry = %+v", cfg.Repos[1])
	}
	if cfg.Repos[1].Fetch == nil || !*cfg.Repos[1].Fetch {
		t.Errorf("repo fetch not decoded: %+v", cfg.Repos[1])
	}
}

func TestParseConfigErrors(t *testing.T) {
	testHome(t)
	tests := []struct {
		name, data, want string
	}{
		{"unknown key", "worktreez = \"x\"\n", "unknown key"},
		{"unknown repo key", "[[repos]]\nlocation = \"a\"\npath = \"b\"\n", "unknown key"},
		{"repo without location", "[[repos]]\nname = \"x\"\n", "needs a location"},
		{"named glob", "[[repos]]\nname = \"x\"\nlocation = \"~/code/*\"\n", "cannot have one name"},
		{"duplicate name", "[[repos]]\nlocation = \"~/a/relay\"\n\n[[repos]]\nname = \"relay\"\nlocation = \"~/b/other\"\n", "both named"},
		{"bad placeholder", "worktrees = \"~/wt/{project}/{slug}\"\n", "unknown placeholder"},
		{"bad repo placeholder", "[[repos]]\nlocation = \"a\"\nworktrees = \"{nope}\"\n", "unknown placeholder"},
		{"unclosed placeholder", "worktrees = \"~/wt/{repo\"\n", "unclosed"},
		{"not toml", "worktrees = \n", "toml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.data, "/tmp/config.toml")
			if err == nil {
				t.Fatalf("expected an error for %q", tc.data)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Errorf("error = %q, want it to mention %q", err, tc.want)
			}
		})
	}
}

// An old config should say what to rename, not just "unknown key".
func TestParseConfigNamesTheRenames(t *testing.T) {
	testHome(t)
	_, err := ParseConfig("dir = \"x\"\nsearch = [\"~/code\"]\n\n[[rule]]\nmatch = \"a\"\n",
		"/tmp/config.toml")
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"dir is now worktrees", "search is now", "[[rule]] is now [[repos]]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to mention %q", err, want)
		}
	}
}

// A [[repos]] block layers over the globals, and an exact location beats a glob
// that covers the same repo.
func TestConfigForRepoBeatsGlobals(t *testing.T) {
	home := testHome(t)
	data := `
worktrees = "~/fallback/{repo}/{slug}"
base      = "origin/HEAD"
copy      = ["global.toml"]

[[repos]]
location  = "~/code/org/repos/*"
worktrees = "~/code/org/worktrees/{repo}/{slug}"
copy      = ["mise.toml"]

[[repos]]
name      = "relay"
location  = "~/code/org/repos/fluent-relay"
worktrees = "~/code/org/relay-worktrees/{slug}"
base      = "origin/develop"
`
	cfg, err := ParseConfig(data, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}

	// Covered by the glob: its keys win, the globals fill in the rest.
	glob := cfg.For(filepath.Join(home, "code/org/repos/ingest"))
	if glob.Worktrees != "~/code/org/worktrees/{repo}/{slug}" {
		t.Errorf("worktrees = %q, want the block's", glob.Worktrees)
	}
	if !reflect.DeepEqual(glob.Copy, []string{"mise.toml"}) {
		t.Errorf("copy = %v, want the block's", glob.Copy)
	}
	if glob.Base != "origin/HEAD" {
		t.Errorf("base = %q, want the global", glob.Base)
	}
	if glob.Repo != "~/code/org/repos/*" {
		t.Errorf("repo = %q, want the block that applied", glob.Repo)
	}

	// The exact block beats the glob that also covers it.
	exact := cfg.For(filepath.Join(home, "code/org/repos/fluent-relay"))
	if exact.Worktrees != "~/code/org/relay-worktrees/{slug}" || exact.Base != "origin/develop" {
		t.Errorf("exact block did not win: %+v", exact)
	}
	// It sets no copy of its own, so the globals show through — not the glob's.
	if !reflect.DeepEqual(exact.Copy, []string{"global.toml"}) {
		t.Errorf("copy = %v, want the globals", exact.Copy)
	}

	// Nothing covers this one.
	none := cfg.For("/elsewhere/repo")
	if none.Repo != "" || none.Worktrees != "~/fallback/{repo}/{slug}" {
		t.Errorf("unmatched repo = %+v, want the globals", none)
	}
}

// A glob location covers the repos in a dir, not what is nested deeper.
func TestRepoEntryMatches(t *testing.T) {
	home := testHome(t)
	glob := RepoEntry{Location: "~/code/org/repos/*"}
	if !glob.Matches(filepath.Join(home, "code/org/repos/relay")) {
		t.Error("glob should match a repo in the dir")
	}
	if glob.Matches(filepath.Join(home, "code/org/repos/relay/sub")) {
		t.Error("glob should not match a dir inside a repo")
	}

	exact := RepoEntry{Location: "~/code/org/repos/relay"}
	if !exact.Matches(filepath.Join(home, "code/org/repos/relay")) {
		t.Error("exact location should match itself")
	}
	if exact.Matches(filepath.Join(home, "code/org/repos/relay/sub")) {
		t.Error("exact location should not match a subdirectory")
	}
}

// Name lookup reads the config and nothing else.
func TestRepoNamed(t *testing.T) {
	home := testHome(t)
	repos := filepath.Join(home, "code/org/repos")
	initRepo(t, filepath.Join(repos, "fluent-relay"))
	initRepo(t, filepath.Join(repos, "ingest-api"))
	initRepo(t, filepath.Join(home, "elsewhere/solo"))
	mkDir(t, filepath.Join(repos, "not-a-repo"))

	cfg, err := ParseConfig(`
[[repos]]
location = "~/code/org/repos/*"

[[repos]]
name     = "solo"
location = "~/elsewhere/solo"
`, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ name, want string }{
		{"fluent-relay", filepath.Join(repos, "fluent-relay")}, // from the glob
		{"ingest-api", filepath.Join(repos, "ingest-api")},
		{"solo", filepath.Join(home, "elsewhere/solo")}, // by explicit name
	} {
		_, path, ok := cfg.RepoNamed(tc.name)
		if !ok {
			t.Errorf("%s: not found", tc.name)
			continue
		}
		if path != tc.want {
			t.Errorf("%s: path = %s, want %s", tc.name, path, tc.want)
		}
	}

	for _, name := range []string{"nope", "not-a-repo", "elsewhere"} {
		if _, _, ok := cfg.RepoNamed(name); ok {
			t.Errorf("%q should not resolve", name)
		}
	}

	want := []string{"fluent-relay", "ingest-api", "solo"}
	if got := cfg.RepoNames(); !reflect.DeepEqual(got, want) {
		t.Errorf("RepoNames() = %v, want %v", got, want)
	}
}

// Without [[repos]] blocks there is nothing to look a name up in.
func TestRepoNamedNeedsConfig(t *testing.T) {
	home := testHome(t)
	initRepo(t, filepath.Join(home, "code/org/repos/fluent-relay"))

	cfg := defaultConfig()
	if _, _, ok := cfg.RepoNamed("fluent-relay"); ok {
		t.Error("an unconfigured repo should not resolve by name")
	}
	if names := cfg.RepoNames(); len(names) != 0 {
		t.Errorf("RepoNames() = %v, want none", names)
	}
}

func TestExpandGlobDirs(t *testing.T) {
	home := testHome(t)
	for _, d := range []string{
		"code/org/repos/relay", "code/org/repos/api", "code/other/repos/thing",
		"code/org/repos/.hidden", "code/org/notrepos/x",
	} {
		mkDir(t, filepath.Join(home, d))
	}

	tests := []struct {
		pattern string
		want    []string
	}{
		{"~/code/org/repos/*", []string{"code/org/repos/api", "code/org/repos/relay"}},
		{"~/code/*/repos/*", []string{"code/org/repos/api", "code/org/repos/relay",
			"code/other/repos/thing"}},
		{"~/code/**/repos/*", []string{"code/org/repos/api", "code/org/repos/relay",
			"code/other/repos/thing"}},
		{"~/code/org/repos/relay", []string{"code/org/repos/relay"}}, // no glob, still resolves
		{"~/code/nope/*", nil},
	}
	for _, tc := range tests {
		var want []string
		for _, w := range tc.want {
			want = append(want, filepath.Join(home, w))
		}
		if got := expandGlobDirs(tc.pattern); !reflect.DeepEqual(got, want) {
			t.Errorf("expandGlobDirs(%q) = %v, want %v", tc.pattern, got, want)
		}
	}
}

func TestMatchPath(t *testing.T) {
	home := testHome(t)
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"~/code/repos", filepath.Join(home, "code/repos/relay"), true},   // prefix
		{"~/code/repos", filepath.Join(home, "code/repos"), true},         // the dir itself
		{"~/code/repos", filepath.Join(home, "code/reposition"), false},   // not a path prefix
		{"~/code/repos/*", filepath.Join(home, "code/repos/relay"), true}, // one segment
		{"~/code/repos/*", filepath.Join(home, "code/repos/a/b"), false},  // * stays put
		{"~/code/**/repos/*", filepath.Join(home, "code/x/y/repos/r"), true},
		{"~/code/*/repos/*", filepath.Join(home, "code/x/y/repos/r"), false},
		{"example-org/repos/*", filepath.Join(home, "code/example-org/repos/api"), true}, // tail
		{"example-org/repos/*", filepath.Join(home, "code/other/repos/api"), false},
		{"/abs/path/*", "/abs/path/repo", true},
		{"/abs/path/*", "/other/path/repo", false},
		{"~/code/repos/", filepath.Join(home, "code/repos/relay"), true}, // trailing slash
		{"", filepath.Join(home, "code"), false},
	}
	for _, tc := range tests {
		if got := matchPath(tc.pattern, tc.path); got != tc.want {
			t.Errorf("matchPath(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
		}
	}
}

func TestExpandTemplate(t *testing.T) {
	vars := map[string]string{"repo": "relay", "slug": "eng-1-x", "branch": "eng/1/x",
		"repo_root": "/r", "parent": "/p"}
	got, err := expandTemplate("{parent}/worktrees/{repo}/{slug}", vars)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/p/worktrees/relay/eng-1-x" {
		t.Errorf("got %q", got)
	}
	if _, err := expandTemplate("{nope}", vars); err == nil {
		t.Error("expected an error for an unknown placeholder")
	}
}

func TestSlugify(t *testing.T) {
	if got := slugify("eng/1234/thing"); got != "eng-1234-thing" {
		t.Errorf("got %q", got)
	}
}

func TestLoadConfigPrecedence(t *testing.T) {
	home := testHome(t)

	// Nothing anywhere: built-in defaults, and that is not an error.
	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.fromDefaults() {
		t.Errorf("source = %q, want the built-in defaults", cfg.Source)
	}

	// XDG beats ~/.config.
	xdg := mkDir(t, filepath.Join(home, "xdg"))
	t.Setenv("XDG_CONFIG_HOME", xdg)
	writeFile(t, filepath.Join(xdg, configSubdir, configName), "base = \"origin/xdg\"\n")
	writeFile(t, filepath.Join(home, ".config", configSubdir, configName), "base = \"origin/home\"\n")
	if cfg, err = LoadConfig(""); err != nil {
		t.Fatal(err)
	} else if cfg.Base != "origin/xdg" {
		t.Errorf("base = %q, want the XDG file", cfg.Base)
	}

	// $WORKTREE_CONFIG beats both, and a missing one is an error.
	env := filepath.Join(home, "env.toml")
	writeFile(t, env, "base = \"origin/env\"\n")
	t.Setenv(configEnv, env)
	if cfg, err = LoadConfig(""); err != nil {
		t.Fatal(err)
	} else if cfg.Base != "origin/env" {
		t.Errorf("base = %q, want the env file", cfg.Base)
	}
	t.Setenv(configEnv, filepath.Join(home, "gone.toml"))
	if _, err = LoadConfig(""); err == nil {
		t.Error("a missing $WORKTREE_CONFIG should be an error")
	}

	// --config beats everything, and a missing one is an error too.
	explicit := filepath.Join(home, "explicit.toml")
	writeFile(t, explicit, "base = \"origin/explicit\"\n")
	if cfg, err = LoadConfig(explicit); err != nil {
		t.Fatal(err)
	} else if cfg.Base != "origin/explicit" {
		t.Errorf("base = %q, want the explicit file", cfg.Base)
	}
	if _, err = LoadConfig(filepath.Join(home, "nope.toml")); err == nil {
		t.Error("a missing --config file should be an error")
	}
}

func TestTildePathRoundTrip(t *testing.T) {
	home := testHome(t)
	p := filepath.Join(home, "code", "x")
	if got := tildePath(p); got != "~/code/x" {
		t.Errorf("tildePath = %q", got)
	}
	if got := expandPath("~/code/x"); got != p {
		t.Errorf("expandPath = %q, want %q", got, p)
	}
	if got := tildePath(home); got != "~" {
		t.Errorf("tildePath(home) = %q", got)
	}
	if got := tildePath("/var/tmp"); got != "/var/tmp" {
		t.Errorf("tildePath(/var/tmp) = %q", got)
	}
}

func TestExpandPathUsesEnv(t *testing.T) {
	testHome(t)
	t.Setenv("MY_CODE", "/opt/code")
	if got := expandPath("$MY_CODE/repo"); got != "/opt/code/repo" {
		t.Errorf("got %q", got)
	}
	if got := os.ExpandEnv("$MY_CODE"); got != "/opt/code" {
		t.Errorf("sanity: %q", got)
	}
}
