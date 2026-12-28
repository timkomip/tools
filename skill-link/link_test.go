package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")

	skills, dests := splitArgs(cfg, []string{"commit", "claude", "~/.codex", "eli5", "./x", "/abs/p"})
	if !reflect.DeepEqual(skills, []string{"commit", "eli5"}) {
		t.Errorf("skills = %v", skills)
	}
	if !reflect.DeepEqual(dests, []string{"claude", "~/.codex", "./x", "/abs/p"}) {
		t.Errorf("dests = %v", dests)
	}
}

func TestResolveDest(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")

	t.Run("root label", func(t *testing.T) {
		d, err := ResolveDest(cfg, "claude", true)
		if err != nil || d.Path != cfg.Roots[1].Path || d.Created {
			t.Fatalf("d = %+v, err = %v", d, err)
		}
	})

	t.Run("config dir path", func(t *testing.T) {
		d, err := ResolveDest(cfg, filepath.Join(home, ".claude"), true)
		if err != nil || d.Label != "claude" {
			t.Fatalf("d = %+v, err = %v", d, err)
		}
	})

	t.Run("skills dir path", func(t *testing.T) {
		d, err := ResolveDest(cfg, cfg.Roots[1].Path, true)
		if err != nil || d.Label != "claude" {
			t.Fatalf("d = %+v, err = %v", d, err)
		}
	})

	t.Run("creates a missing skills dir in a config dir", func(t *testing.T) {
		codex := mkDir(t, filepath.Join(home, ".codex"))
		writeFile(t, filepath.Join(codex, "config.toml"), "") // marker

		d, err := ResolveDest(cfg, codex, true)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Created || !isDir(filepath.Join(codex, "skills")) {
			t.Fatalf("d = %+v; skills dir should have been created", d)
		}
	})

	t.Run("creates a missing skills dir named by a root label", func(t *testing.T) {
		gopher := mkDir(t, filepath.Join(home, ".gopher"))
		writeFile(t, filepath.Join(gopher, "AGENTS.md"), "")
		cfg := &Config{
			Roots:   append(append([]Root{}, cfg.Roots...), Root{"gopher", filepath.Join(gopher, "skills")}),
			Store:   "agents",
			Markers: defaultMarkers,
		}

		d, err := ResolveDest(cfg, "gopher", true)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Created || !isDir(d.Path) {
			t.Fatalf("d = %+v; skills dir should have been created", d)
		}
	})

	t.Run("refuses a dir that is not an agent config dir", func(t *testing.T) {
		bare := mkDir(t, filepath.Join(home, "random"))
		if _, err := ResolveDest(cfg, bare, true); err == nil ||
			!strings.Contains(err.Error(), "not an agent config dir") {
			t.Fatalf("err = %v", err)
		}
		if isDir(filepath.Join(bare, "skills")) {
			t.Error("no skills dir should have been created")
		}
	})

	t.Run("create=false never makes a directory", func(t *testing.T) {
		other := mkDir(t, filepath.Join(home, ".other"))
		writeFile(t, filepath.Join(other, "AGENTS.md"), "")
		if _, err := ResolveDest(cfg, other, false); err == nil {
			t.Fatal("expected an error")
		}
		if isDir(filepath.Join(other, "skills")) {
			t.Error("create=false should not have made a skills dir")
		}
	})

	t.Run("missing path", func(t *testing.T) {
		if _, err := ResolveDest(cfg, filepath.Join(home, "nope"), true); err == nil ||
			!strings.Contains(err.Error(), "no such directory") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("a file is not a dest", func(t *testing.T) {
		f := filepath.Join(home, "file.txt")
		writeFile(t, f, "x")
		if _, err := ResolveDest(cfg, f, true); err == nil ||
			!strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestLinkStyle(t *testing.T) {
	dir := t.TempDir()
	if got := linkStyle(dir); got != "abs" {
		t.Errorf("an empty dir should default to abs, got %q", got)
	}

	target := mkSkill(t, dir, "target", "x")
	if err := os.Symlink("target", filepath.Join(dir, "rel1")); err != nil {
		t.Fatal(err)
	}
	if got := linkStyle(dir); got != "rel" {
		t.Errorf("linkStyle = %q, want rel", got)
	}
	if err := os.Symlink(target, filepath.Join(dir, "abs1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "abs2")); err != nil {
		t.Fatal(err)
	}
	if got := linkStyle(dir); got != "abs" {
		t.Errorf("linkStyle = %q, want abs", got)
	}
}

func TestDoLink(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	store, claude, codex := cfg.Roots[0].Path, cfg.Roots[1].Path, cfg.Roots[2].Path
	src := mkSkill(t, store, "alpha", "a")

	t.Run("links into several dests at once", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"alpha", "claude", "codex"}); rc != 0 {
				t.Errorf("rc = %d", rc)
			}
		})
		for _, dir := range []string{claude, codex} {
			link := filepath.Join(dir, "alpha")
			if !isSymlink(t, link) {
				t.Fatalf("%s is not a symlink", link)
			}
			if realPath(link) != src {
				t.Errorf("%s -> %s, want %s", link, realPath(link), src)
			}
		}
		if !strings.Contains(out, "alpha -> claude") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("linking twice is a no-op", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"alpha", "claude"}); rc != 0 {
				t.Errorf("rc = %d", rc)
			}
		})
		if !strings.Contains(out, "already linked") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("replaces a broken link", func(t *testing.T) {
		link := filepath.Join(claude, "beta")
		if err := os.Symlink(filepath.Join(store, "gone"), link); err != nil {
			t.Fatal(err)
		}
		mkSkill(t, store, "beta", "b")

		out := capture(t, func() { DoLink(cfg, []string{"beta", "claude"}) })
		if !strings.Contains(out, "replaced broken link") {
			t.Errorf("output = %q", out)
		}
		if realPath(link) != filepath.Join(store, "beta") {
			t.Errorf("link -> %s", realPath(link))
		}
	})

	t.Run("never clobbers a real directory", func(t *testing.T) {
		mkSkill(t, store, "gamma", "g")
		mkSkill(t, codex, "gamma", "local edits")

		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"gamma", "codex"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "not clobbering") {
			t.Errorf("output = %q", out)
		}
		if isSymlink(t, filepath.Join(codex, "gamma")) {
			t.Error("the real directory was replaced")
		}
	})

	t.Run("reports a link pointing somewhere else", func(t *testing.T) {
		elsewhere := mkSkill(t, filepath.Join(home, "elsewhere"), "delta", "d")
		mkSkill(t, store, "delta", "d")
		if err := os.Symlink(elsewhere, filepath.Join(claude, "delta")); err != nil {
			t.Fatal(err)
		}
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"delta", "claude"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "points elsewhere") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("skill must live in the store", func(t *testing.T) {
		mkSkill(t, claude, "orphan", "o")
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"orphan", "codex"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "no such skill in the store") {
			t.Errorf("output = %q", out)
		}
		if !strings.Contains(out, "it is a real dir in: claude") {
			t.Errorf("output should point at the real copy, got %q", out)
		}
	})

	t.Run("refuses the store as a dest", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"alpha", "agents"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "that's the store itself") {
			t.Errorf("output = %q", out)
		}
	})

	t.Run("usage errors", func(t *testing.T) {
		if rc := DoLink(cfg, []string{"alpha"}); rc != 2 {
			t.Errorf("rc = %d, want 2", rc)
		}
		if rc := DoLink(cfg, []string{"claude"}); rc != 2 {
			t.Errorf("rc = %d, want 2", rc)
		}
	})
}

func TestDoLinkUsesRelativeStyle(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")

	// Seed the dir with a relative link so the tool matches that convention.
	mkSkill(t, claude, "seed", "s")
	if err := os.Symlink("seed", filepath.Join(claude, "seedlink")); err != nil {
		t.Fatal(err)
	}

	capture(t, func() { DoLink(cfg, []string{"alpha", "claude"}) })
	target, err := os.Readlink(filepath.Join(claude, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.IsAbs(target) {
		t.Errorf("link target = %q, want a relative path", target)
	}
	if realPath(filepath.Join(claude, "alpha")) != filepath.Join(store, "alpha") {
		t.Error("the relative link does not resolve back to the store")
	}
}

func TestDoUnlink(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")

	t.Run("removes a symlink", func(t *testing.T) {
		capture(t, func() { DoLink(cfg, []string{"alpha", "claude"}) })
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"alpha", "claude"}); rc != 0 {
				t.Errorf("rc = %d", rc)
			}
		})
		if !strings.Contains(out, "unlinked alpha from claude") {
			t.Errorf("output = %q", out)
		}
		if lexists(filepath.Join(claude, "alpha")) {
			t.Error("the link is still there")
		}
		if !isDir(filepath.Join(store, "alpha")) {
			t.Error("unlink must not touch the store copy")
		}
	})

	t.Run("removes a broken symlink", func(t *testing.T) {
		link := filepath.Join(claude, "ghost")
		if err := os.Symlink(filepath.Join(store, "gone"), link); err != nil {
			t.Fatal(err)
		}
		out := capture(t, func() { DoUnlink(cfg, []string{"ghost", "claude"}) })
		if !strings.Contains(out, "was broken") {
			t.Errorf("output = %q", out)
		}
		if lexists(link) {
			t.Error("the broken link is still there")
		}
	})

	t.Run("refuses to delete a real directory", func(t *testing.T) {
		mkSkill(t, claude, "local", "l")
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"local", "claude"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "refusing to delete") {
			t.Errorf("output = %q", out)
		}
		if !isDir(filepath.Join(claude, "local")) {
			t.Fatal("the real directory was deleted")
		}
	})

	t.Run("refuses to unlink from the store", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"alpha", "agents"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "refusing to unlink from the store") {
			t.Errorf("output = %q", out)
		}
		if !isDir(filepath.Join(store, "alpha")) {
			t.Fatal("the store copy was deleted")
		}
	})

	t.Run("nothing to do", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"absent", "claude"}); rc != 0 {
				t.Errorf("rc = %d", rc)
			}
		})
		if !strings.Contains(out, "not linked in claude") {
			t.Errorf("output = %q", out)
		}
	})
}

// readOnly makes dir unwritable for the rest of the test, so removes fail.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

func TestValidSkillName(t *testing.T) {
	for name, want := range map[string]bool{
		"commit": true, ".system": true, "a..b": true, "a-b": true,
		"": false, ".": false, "..": false, "-x": false, "a/b": false, "../x": false,
	} {
		if got := validSkillName(name); got != want {
			t.Errorf("validSkillName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestInvalidSkillNames(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "a")

	// One agent whose config dir is a symlink, one whose skills dir is.
	mkDir(t, filepath.Join(home, "dotfiles", "claude", "skills"))
	mkDir(t, filepath.Join(home, "dotfiles", "codex-skills"))
	mkDir(t, filepath.Join(home, ".codex"))
	claudeDir := filepath.Join(home, ".claude")
	codexSkills := filepath.Join(home, ".codex", "skills")
	symlink(t, filepath.Join("dotfiles", "claude"), claudeDir)
	symlink(t, filepath.Join("..", "dotfiles", "codex-skills"), codexSkills)
	cfg.Roots = append(cfg.Roots,
		Root{"claude", filepath.Join(claudeDir, "skills")}, Root{"codex", codexSkills})

	cmds := map[string]func(*Config, []string) int{"link": DoLink, "unlink": DoUnlink}
	for cmd, do := range cmds {
		for _, name := range []string{"..", ".", "", "-x"} {
			for _, dest := range []string{"claude", "codex"} {
				t.Run(cmd+" "+name+" "+dest, func(t *testing.T) {
					// A valid name alongside the bad one must not be acted on either.
					out := capture(t, func() {
						if rc := do(cfg, []string{"alpha", name, dest}); rc != 2 {
							t.Errorf("rc = %d, want 2", rc)
						}
					})
					if !strings.Contains(out, name+": not a valid skill name") {
						t.Errorf("output = %q", out)
					}
					if !isSymlink(t, claudeDir) || !isSymlink(t, codexSkills) {
						t.Fatal("an agent's own symlink was removed")
					}
					if lexists(filepath.Join(home, "."+dest, "skills", "alpha")) {
						t.Error("alpha was linked despite the invalid name")
					}
				})
			}
		}
	}

	t.Run("--force does not allow them", func(t *testing.T) {
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"--force", "..", "claude"}); rc != 2 {
				t.Errorf("rc = %d, want 2", rc)
			}
		})
		if !strings.Contains(out, "..: not a valid skill name") {
			t.Errorf("output = %q", out)
		}
		if !isSymlink(t, claudeDir) {
			t.Fatal("the config dir symlink was removed")
		}
	})
}

func TestDoUnlinkOwnership(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")
	elsewhere := mkSkill(t, filepath.Join(home, "elsewhere"), "mine", "m")
	symlink(t, elsewhere, filepath.Join(store, "alias"))

	tests := []struct {
		name, target string
		owned        bool
		shown        string // target named in the refusal
	}{
		{"live link into the store", filepath.Join(store, "alpha"), true, ""},
		{"live relative link into the store", "../../.agents/skills/alpha", true, ""},
		{"broken link into the store", filepath.Join(store, "gone"), true, ""},
		{"broken relative link into the store", "../../.agents/skills/gone", true, ""},
		{"live link outside the store", elsewhere, false, "~/elsewhere/mine"},
		{"broken link outside the store", filepath.Join(home, "nope", "x"), false, "~/nope/x"},
		{"broken relative link outside the store", "../nope", false, "~/.claude/nope"},
		{"link to the store itself", store, false, "~/.agents/skills"},
		{"broken link to a sibling sharing the store's prefix", store + "-old/x", false, "~/.agents/skills-old/x"},
		{"broken link leaving the store through a symlink", store + "/alias/../gone", false, "~/elsewhere/gone"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			link := filepath.Join(claude, "s")
			symlink(t, tc.target, link)
			t.Cleanup(func() { os.Remove(link) })

			wantRC := 1
			if tc.owned {
				wantRC = 0
			}
			out := capture(t, func() {
				if rc := DoUnlink(cfg, []string{"s", "claude"}); rc != wantRC {
					t.Errorf("rc = %d, want %d", rc, wantRC)
				}
			})
			if tc.owned {
				if lexists(link) {
					t.Errorf("the link is still there; output = %q", out)
				}
				return
			}
			want := "s: claude link points to " + tc.shown + ", not the store — pass --force to remove it"
			if !strings.Contains(out, want) {
				t.Errorf("output = %q, want %q", out, want)
			}
			if !isSymlink(t, link) {
				t.Fatal("a link the store does not own was removed")
			}

			out = capture(t, func() {
				if rc := DoUnlink(cfg, []string{"s", "claude", "--force"}); rc != 0 {
					t.Errorf("--force: rc = %d, want 0", rc)
				}
			})
			if lexists(link) || !strings.Contains(out, "unlinked s from claude") {
				t.Errorf("--force did not remove the link; output = %q", out)
			}
		})
	}

	t.Run("--force still refuses real directories and the store", func(t *testing.T) {
		local := mkSkill(t, claude, "local", "l")
		stored := filepath.Join(store, "linked")
		symlink(t, elsewhere, stored)
		capture(t, func() {
			if rc := DoUnlink(cfg, []string{"--force", "local", "claude"}); rc != 1 {
				t.Errorf("real dir: rc = %d, want 1", rc)
			}
			if rc := DoUnlink(cfg, []string{"--force", "linked", "agents"}); rc != 1 {
				t.Errorf("store: rc = %d, want 1", rc)
			}
		})
		if !isDir(local) || !isSymlink(t, stored) {
			t.Error("--force removed something it must not")
		}
	})
}

// Links are written with the store path as configured, which is not its real
// path when the store sits behind a symlink.
func TestDoUnlinkSymlinkedDirs(t *testing.T) {
	home := testHome(t)
	for _, l := range []string{"agents", "claude"} {
		mkDir(t, filepath.Join(home, "dotfiles", "deep", l, "skills"))
		symlink(t, filepath.Join("dotfiles", "deep", l), filepath.Join(home, "."+l))
	}
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path

	for name, target := range map[string]string{
		"absolute": filepath.Join(store, "gone"),
		"relative": "../../agents/skills/gone", // from the real dir, as the kernel reads it
	} {
		t.Run(name, func(t *testing.T) {
			link := filepath.Join(claude, "gone")
			symlink(t, target, link)
			t.Cleanup(func() { os.Remove(link) })
			out := capture(t, func() {
				if rc := DoUnlink(cfg, []string{"gone", "claude"}); rc != 0 {
					t.Errorf("rc = %d, want 0", rc)
				}
			})
			if lexists(link) {
				t.Errorf("the link is still there; output = %q", out)
			}
		})
	}
}

func TestRemoveFailures(t *testing.T) {
	setup := func(t *testing.T, target string) (*Config, string) {
		home := testHome(t)
		cfg := testConfig(t, home, "agents", "claude")
		mkSkill(t, cfg.Roots[0].Path, "alpha", "a")
		link := filepath.Join(cfg.Roots[1].Path, "alpha")
		if target == "" {
			target = filepath.Join(cfg.Roots[0].Path, "alpha")
		}
		symlink(t, target, link)
		readOnly(t, cfg.Roots[1].Path)
		return cfg, link
	}

	t.Run("unlink", func(t *testing.T) {
		cfg, link := setup(t, "")
		out := capture(t, func() {
			if rc := DoUnlink(cfg, []string{"alpha", "claude"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "err alpha: ") || !strings.Contains(out, "permission denied") ||
			strings.Contains(out, "unlinked") {
			t.Errorf("output = %q", out)
		}
		if !isSymlink(t, link) {
			t.Error("the link is gone")
		}
	})

	t.Run("link replacing a broken link", func(t *testing.T) {
		cfg, _ := setup(t, "/nonexistent")
		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"alpha", "claude"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.Contains(out, "err alpha: ") || !strings.Contains(out, "permission denied") ||
			strings.Contains(out, "file exists") {
			t.Errorf("output = %q", out)
		}
	})
}

func TestDoPrune(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")
	capture(t, func() { DoLink(cfg, []string{"alpha", "claude"}) })

	broken := filepath.Join(claude, "ghost")
	if err := os.Symlink(filepath.Join(store, "gone"), broken); err != nil {
		t.Fatal(err)
	}

	out := capture(t, func() { DoPrune(cfg, ScanRoots(cfg, false)) })
	if !strings.Contains(out, "removed broken ghost") {
		t.Errorf("output = %q", out)
	}
	if lexists(broken) {
		t.Error("the broken link survived")
	}
	if !isSymlink(t, filepath.Join(claude, "alpha")) {
		t.Error("prune removed a healthy link")
	}

	out = capture(t, func() { DoPrune(cfg, ScanRoots(cfg, false)) })
	if !strings.Contains(out, "no broken links") {
		t.Errorf("output = %q", out)
	}
}
