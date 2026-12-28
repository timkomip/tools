package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExpandPath(t *testing.T) {
	home := testHome(t)
	t.Setenv("SOME_DIR", "/opt/agents")

	tests := []struct {
		in   string
		want string
	}{
		{"~", home},
		{"~/.claude", filepath.Join(home, ".claude")},
		{"~/.claude/skills", filepath.Join(home, ".claude", "skills")},
		{"$SOME_DIR/skills", "/opt/agents/skills"},
		{"/tmp/x", "/tmp/x"},
		{"~notauser/x", mustAbs(t, "~notauser/x")}, // only a bare ~ is expanded
	}
	for _, tc := range tests {
		if got := expandPath(tc.in); got != tc.want {
			t.Errorf("expandPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestTildePath(t *testing.T) {
	home := testHome(t)
	tests := []struct{ in, want string }{
		{home, "~"},
		{filepath.Join(home, ".claude"), "~/.claude"},
		{"/opt/agents", "/opt/agents"},
		{home + "-other", home + "-other"}, // prefix match must respect the separator
	}
	for _, tc := range tests {
		if got := tildePath(tc.in); got != tc.want {
			t.Errorf("tildePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSkillsDirFor(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/a/.claude", "/a/.claude/skills"},
		{"/a/.claude/skills", "/a/.claude/skills"},
		{"/a/skills", "/a/skills"},
	}
	for _, tc := range tests {
		if got := skillsDirFor(tc.in); got != tc.want {
			t.Errorf("skillsDirFor(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseConfigKeepsRootOrder(t *testing.T) {
	testHome(t)
	// Deliberately not alphabetical: the file order is the column order.
	data := `
store = "agents"

[roots]
zeta   = "~/.zeta"
agents = "~/.agents/skills"
alpha  = "~/.alpha"
`
	cfg, err := ParseConfig(data, "test.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"zeta", "agents", "alpha"}
	if got := labelsOf(cfg.Roots); !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestParseConfigAppendsSkills(t *testing.T) {
	home := testHome(t)
	cfg, err := ParseConfig("[roots]\nclaude = \"~/.claude\"\ncodex = \"~/.codex/skills\"\n", "t.toml")
	if err != nil {
		t.Fatal(err)
	}
	want := []Root{
		{"claude", filepath.Join(home, ".claude", "skills")},
		{"codex", filepath.Join(home, ".codex", "skills")},
	}
	if !reflect.DeepEqual(cfg.Roots, want) {
		t.Errorf("roots = %v, want %v", cfg.Roots, want)
	}
}

func TestParseConfigStore(t *testing.T) {
	testHome(t)
	tests := []struct {
		name, data, want string
	}{
		{
			name: "explicit label",
			data: "store = \"claude\"\n[roots]\nagents = \"~/.agents\"\nclaude = \"~/.claude\"\n",
			want: "claude",
		},
		{
			name: "path naming a root",
			data: "store = \"~/.claude/skills\"\n[roots]\nagents = \"~/.agents\"\nclaude = \"~/.claude\"\n",
			want: "claude",
		},
		{
			name: "omitted prefers the default store label",
			data: "[roots]\nclaude = \"~/.claude\"\nagents = \"~/.agents\"\n",
			want: "agents",
		},
		{
			name: "omitted falls back to the first root",
			data: "[roots]\nclaude = \"~/.claude\"\ncodex = \"~/.codex\"\n",
			want: "claude",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := ParseConfig(tc.data, "t.toml")
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Store != tc.want {
				t.Errorf("store = %q, want %q", cfg.Store, tc.want)
			}
		})
	}
}

func TestParseConfigOptions(t *testing.T) {
	testHome(t)
	data := `
[roots]
claude = "~/.claude"

[options]
ignore_names   = [".git"]
config_markers = ["AGENTS.md"]
`
	cfg, err := ParseConfig(data, "t.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Ignore, []string{".git"}) {
		t.Errorf("ignore = %v", cfg.Ignore)
	}
	if !reflect.DeepEqual(cfg.Markers, []string{"AGENTS.md"}) {
		t.Errorf("markers = %v", cfg.Markers)
	}

	// Omitted options keep the built-in defaults.
	cfg, err = ParseConfig("[roots]\nclaude = \"~/.claude\"\n", "t.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Ignore, defaultIgnore) || !reflect.DeepEqual(cfg.Markers, defaultMarkers) {
		t.Error("omitted [options] should fall back to the defaults")
	}
}

func TestExampleConfigShowsTheDefaults(t *testing.T) {
	testHome(t)
	cfg, err := loadConfigFile("config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Ignore, defaultIgnore) || !reflect.DeepEqual(cfg.Markers, defaultMarkers) {
		t.Errorf("ignore = %v, markers = %v; want the built-in defaults", cfg.Ignore, cfg.Markers)
	}
}

func TestParseConfigErrors(t *testing.T) {
	testHome(t)
	tests := []struct {
		name, data, wantSubstr string
	}{
		{"invalid toml", "[roots", "t.toml:"},
		{"no roots", "store = \"a\"\n", "at least one label = path"},
		{"empty roots table", "[roots]\n", "at least one label = path"},
		{"unknown top-level key", "rootz = 1\n\n[roots]\nclaude = \"~/.c\"\n", "unknown key(s): rootz"},
		{"unknown option", "[roots]\nclaude = \"~/.c\"\n\n[options]\nnope = 1\n", "unknown key(s): options.nope"},
		{"bad label", "[roots]\n\"~/x\" = \"~/.c\"\n", "bad root label"},
		{"empty path", "[roots]\nclaude = \"  \"\n", "must be a non-empty path"},
		{"same directory", "[roots]\na = \"~/.c\"\nb = \"~/.c/skills\"\n", "are the same directory"},
		{"store not a root", "store = \"nope\"\n[roots]\na = \"~/.c\"\n", "is not one of the roots"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.data, "t.toml")
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("error = %q, want it to contain %q", err, tc.wantSubstr)
			}
		})
	}
}

func TestParseConfigUnsetVariable(t *testing.T) {
	testHome(t)
	t.Setenv("SKILL_LINK_TEST_SET", "/opt/agents")
	tests := []struct{ name, data, want string }{
		{"root", "[roots]\nwork = \"$SKILL_LINK_TEST_UNSET/.claude\"\n", "roots.work: $SKILL_LINK_TEST_UNSET is not set"},
		{"braces", "[roots]\nwork = \"${SKILL_LINK_TEST_UNSET}/.claude\"\n", "roots.work: $SKILL_LINK_TEST_UNSET is not set"},
		{"store", "store = \"$SKILL_LINK_TEST_UNSET/x\"\n[roots]\na = \"~/.a\"\n", "store: $SKILL_LINK_TEST_UNSET is not set"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseConfig(tc.data, "t.toml")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}

	cfg, err := ParseConfig("[roots]\nwork = \"$SKILL_LINK_TEST_SET/.claude\"\n", "t.toml")
	if err != nil || cfg.Roots[0].Path != "/opt/agents/.claude/skills" {
		t.Errorf("cfg = %+v, err = %v; a set variable should expand", cfg, err)
	}
}

func TestRelativeRootsResolveAgainstTheConfigFile(t *testing.T) {
	home := testHome(t)
	path := filepath.Join(home, "conf", "c.toml")
	writeFile(t, path, "store = \"./x\"\n[roots]\nother = \"../y\"\nrel = \"./x\"\n")

	for _, cwd := range []string{home, "/"} {
		t.Chdir(cwd)
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		want := []Root{
			{"other", filepath.Join(home, "y", "skills")},
			{"rel", filepath.Join(home, "conf", "x", "skills")},
		}
		if !reflect.DeepEqual(cfg.Roots, want) || cfg.Store != "rel" {
			t.Errorf("from %s: roots = %v, store = %q; want %v, rel", cwd, cfg.Roots, cfg.Store, want)
		}
	}
}

func TestDiscoverRoots(t *testing.T) {
	home := testHome(t)
	mkDir(t, filepath.Join(home, ".codex"))
	mkDir(t, filepath.Join(home, ".agents"))
	mkDir(t, filepath.Join(home, ".claude-work")) // not a standard dir: ignored

	want := []Root{
		{"agents", filepath.Join(home, ".agents", "skills")},
		{"codex", filepath.Join(home, ".codex", "skills")},
	}
	if got := discoverRoots(); !reflect.DeepEqual(got, want) {
		t.Errorf("discoverRoots() = %v, want %v", got, want)
	}
}

func TestLoadConfigPrecedence(t *testing.T) {
	t.Run("explicit path wins", func(t *testing.T) {
		home := testHome(t)
		mkDir(t, filepath.Join(home, ".claude"))
		explicit := filepath.Join(home, "custom.toml")
		writeFile(t, explicit, "[roots]\nonly = \"~/.claude\"\n")
		writeFile(t, filepath.Join(home, ".config", configSubdir, configName),
			"[roots]\nxdg = \"~/.claude\"\n")

		cfg, err := LoadConfig(explicit)
		if err != nil {
			t.Fatal(err)
		}
		if labelsOf(cfg.Roots)[0] != "only" {
			t.Errorf("labels = %v, want the explicit file", labelsOf(cfg.Roots))
		}
	})

	t.Run("missing explicit path is an error", func(t *testing.T) {
		home := testHome(t)
		_, err := LoadConfig(filepath.Join(home, "nope.toml"))
		if err == nil || !strings.Contains(err.Error(), "no such config file") {
			t.Fatalf("err = %v, want a missing-file error", err)
		}
	})

	t.Run("env var is used and must exist", func(t *testing.T) {
		home := testHome(t)
		path := filepath.Join(home, "env.toml")
		t.Setenv(configEnv, path)
		if _, err := LoadConfig(""); err == nil {
			t.Fatal("expected an error for a missing $SKILL_LINK_CONFIG file")
		}
		writeFile(t, path, "[roots]\nfromenv = \"~/.claude\"\n")
		cfg, err := LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if labelsOf(cfg.Roots)[0] != "fromenv" {
			t.Errorf("labels = %v", labelsOf(cfg.Roots))
		}
	})

	t.Run("XDG_CONFIG_HOME beats ~/.config", func(t *testing.T) {
		home := testHome(t)
		xdg := mkDir(t, filepath.Join(home, "xdg"))
		t.Setenv("XDG_CONFIG_HOME", xdg)
		writeFile(t, filepath.Join(xdg, configSubdir, configName), "[roots]\nfromxdg = \"~/.claude\"\n")
		writeFile(t, filepath.Join(home, ".config", configSubdir, configName), "[roots]\nfromhome = \"~/.claude\"\n")

		cfg, err := LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if labelsOf(cfg.Roots)[0] != "fromxdg" {
			t.Errorf("labels = %v, want the XDG file", labelsOf(cfg.Roots))
		}
	})

	t.Run("a set XDG_CONFIG_HOME replaces ~/.config, as init does", func(t *testing.T) {
		home := testHome(t)
		mkDir(t, filepath.Join(home, ".claude"))
		xdg := filepath.Join(home, "xdg")
		t.Setenv("XDG_CONFIG_HOME", xdg)
		writeFile(t, filepath.Join(home, ".config", configSubdir, configName), "[roots]\nfromhome = \"~/.claude\"\n")

		cfg, err := LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.fromDefaults() {
			t.Errorf("source = %q, want the built-in defaults", cfg.Source)
		}

		if rc := capture2(t, func() int { return DoInit("", nil) }); rc != 0 {
			t.Fatalf("init rc = %d", rc)
		}
		cfg, err = LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if want := "~/xdg/skill-link/config.toml"; cfg.Source != want {
			t.Errorf("source = %q, want the file init wrote, %q", cfg.Source, want)
		}
	})

	t.Run("a relative XDG_CONFIG_HOME is ignored", func(t *testing.T) {
		home := testHome(t)
		t.Chdir(home)
		t.Setenv("XDG_CONFIG_HOME", "xdg")
		want := filepath.Join(home, ".config", configSubdir, configName)
		if got := defaultConfigPath(); got != want {
			t.Errorf("defaultConfigPath() = %q, want %q", got, want)
		}
	})

	t.Run("falls through to ~/.config then to the defaults", func(t *testing.T) {
		home := testHome(t)
		mkDir(t, filepath.Join(home, ".claude"))
		mkDir(t, filepath.Join(home, ".agents"))

		cfg, err := LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.fromDefaults() {
			t.Fatalf("source = %q, want the built-in defaults", cfg.Source)
		}
		if got := labelsOf(cfg.Roots); !reflect.DeepEqual(got, []string{"agents", "claude"}) {
			t.Errorf("labels = %v", got)
		}
		if cfg.Store != "agents" {
			t.Errorf("store = %q", cfg.Store)
		}

		writeFile(t, filepath.Join(home, ".config", configSubdir, configName), "[roots]\nfromhome = \"~/.claude\"\n")
		cfg, err = LoadConfig("")
		if err != nil {
			t.Fatal(err)
		}
		if labelsOf(cfg.Roots)[0] != "fromhome" {
			t.Errorf("labels = %v, want the ~/.config file", labelsOf(cfg.Roots))
		}
	})

	t.Run("no agent dirs at all", func(t *testing.T) {
		testHome(t)
		_, err := LoadConfig("")
		if err == nil || !strings.Contains(err.Error(), "no agent config dirs found") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestConfigAccessors(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")

	if got := cfg.StoreDir(); got != filepath.Join(home, ".agents", "skills") {
		t.Errorf("StoreDir() = %q", got)
	}
	if r, ok := cfg.Root("claude"); !ok || r.Label != "claude" {
		t.Errorf("Root(claude) = %v, %v", r, ok)
	}
	if _, ok := cfg.Root("nope"); ok {
		t.Error("Root(nope) should not resolve")
	}
	if !cfg.IgnoreSet()[".DS_Store"] {
		t.Error("IgnoreSet() should contain the defaults")
	}
}

func TestRenderConfigRoundTrips(t *testing.T) {
	home := testHome(t)
	mkDir(t, filepath.Join(home, ".agents"))
	mkDir(t, filepath.Join(home, ".claude"))

	roots := discoverRoots()
	out := renderConfig(roots, "agents")
	cfg, err := ParseConfig(out, "generated.toml")
	if err != nil {
		t.Fatalf("generated config does not parse: %v\n%s", err, out)
	}
	if !reflect.DeepEqual(cfg.Roots, roots) || cfg.Store != "agents" {
		t.Errorf("round trip changed the config: %+v", cfg)
	}
}

func TestDoInitWritesAndRefusesToClobber(t *testing.T) {
	home := testHome(t)
	mkDir(t, filepath.Join(home, ".claude"))

	if rc := capture2(t, func() int { return DoInit("", nil) }); rc != 0 {
		t.Fatalf("init rc = %d", rc)
	}
	path := filepath.Join(home, ".config", configSubdir, configName)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("init did not write the config: %v", err)
	}

	if rc := capture2(t, func() int { return DoInit("", nil) }); rc != 1 {
		t.Errorf("second init rc = %d, want 1", rc)
	}
	if rc := capture2(t, func() int { return DoInit("", []string{"--force"}) }); rc != 0 {
		t.Errorf("init --force rc = %d, want 0", rc)
	}
	if rc := capture2(t, func() int { return DoInit("", []string{"bogus"}) }); rc != 2 {
		t.Errorf("init bogus rc = %d, want 2", rc)
	}
}

// capture2 runs fn with stdout swallowed and returns its exit code.
func capture2(t *testing.T, fn func() int) int {
	t.Helper()
	var rc int
	capture(t, func() { rc = fn() })
	return rc
}
