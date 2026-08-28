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
	if cfg.Dir != defaultDir || cfg.Base != defaultBase || cfg.Fetch != defaultFetch {
		t.Errorf("empty config did not keep the defaults: %+v", cfg)
	}
	if len(cfg.Rules) != 0 || len(cfg.Search) != 0 {
		t.Errorf("empty config invented rules or search dirs: %+v", cfg)
	}
}

func TestParseConfigOverrides(t *testing.T) {
	testHome(t)
	data := `
dir    = "~/wt/{repo}/{slug}"
base   = "origin/develop"
copy   = ["mise.toml", ".env.local"]
fetch  = false
search = ["~/code/a", "~/code/b"]

[[rule]]
match = "~/code/a/*"
dir   = "~/code/a-worktrees/{repo}/{slug}"
copy  = ["mise.toml"]

[[rule]]
match = "~/code/b"
base  = "origin/main"
fetch = true
`
	cfg, err := ParseConfig(data, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Dir != "~/wt/{repo}/{slug}" || cfg.Base != "origin/develop" || cfg.Fetch {
		t.Errorf("globals not applied: %+v", cfg)
	}
	if !reflect.DeepEqual(cfg.Copy, []string{"mise.toml", ".env.local"}) {
		t.Errorf("copy = %v", cfg.Copy)
	}
	if !reflect.DeepEqual(cfg.Search, []string{"~/code/a", "~/code/b"}) {
		t.Errorf("search = %v", cfg.Search)
	}
	if len(cfg.Rules) != 2 {
		t.Fatalf("got %d rules, want 2", len(cfg.Rules))
	}
	if cfg.Rules[0].Match != "~/code/a/*" || cfg.Rules[1].Match != "~/code/b" {
		t.Errorf("rule order not preserved: %+v", cfg.Rules)
	}
	if cfg.Rules[1].Fetch == nil || !*cfg.Rules[1].Fetch {
		t.Errorf("rule fetch not decoded: %+v", cfg.Rules[1])
	}
}

func TestParseConfigErrors(t *testing.T) {
	testHome(t)
	tests := []struct {
		name, data, want string
	}{
		{"unknown key", "dirr = \"x\"\n", "unknown key"},
		{"unknown rule key", "[[rule]]\nmatch = \"a\"\nwhere = \"b\"\n", "unknown key"},
		{"rule without match", "[[rule]]\ndir = \"x\"\n", "needs a match"},
		{"bad placeholder", "dir = \"~/wt/{project}/{slug}\"\n", "unknown placeholder"},
		{"bad rule placeholder", "[[rule]]\nmatch = \"a\"\ndir = \"{nope}\"\n", "unknown placeholder"},
		{"unclosed placeholder", "dir = \"~/wt/{repo\"\n", "unclosed"},
		{"not toml", "dir = \n", "toml"},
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

func TestConfigForFirstMatchWins(t *testing.T) {
	home := testHome(t)
	data := `
dir  = "../worktrees/{repo}/{slug}"
copy = ["global.toml"]

[[rule]]
match = "~/code/example-org/repos/*"
dir   = "~/code/example-org/worktrees/{repo}/{slug}"
copy  = ["mise.toml"]

[[rule]]
match = "~/code"
dir   = "~/scratch/{repo}/{slug}"
`
	cfg, err := ParseConfig(data, "/tmp/config.toml")
	if err != nil {
		t.Fatal(err)
	}

	specific := cfg.For(filepath.Join(home, "code/example-org/repos/api"))
	if specific.Rule != "~/code/example-org/repos/*" {
		t.Errorf("rule = %q, want the first matching one", specific.Rule)
	}
	if specific.Dir != "~/code/example-org/worktrees/{repo}/{slug}" {
		t.Errorf("dir = %q", specific.Dir)
	}
	if !reflect.DeepEqual(specific.Copy, []string{"mise.toml"}) {
		t.Errorf("copy = %v, want the rule's", specific.Copy)
	}

	// Under ~/code but not under the repos dir: the broader rule takes it.
	broad := cfg.For(filepath.Join(home, "code/other/thing"))
	if broad.Rule != "~/code" || broad.Dir != "~/scratch/{repo}/{slug}" {
		t.Errorf("broad rule = %+v", broad)
	}
	// The broad rule sets no copy, so the global list stays.
	if !reflect.DeepEqual(broad.Copy, []string{"global.toml"}) {
		t.Errorf("copy = %v, want the globals", broad.Copy)
	}

	none := cfg.For("/elsewhere/repo")
	if none.Rule != "" || none.Dir != "../worktrees/{repo}/{slug}" {
		t.Errorf("unmatched repo = %+v, want the globals", none)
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
