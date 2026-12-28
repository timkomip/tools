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

// A relative link is read from the directory it physically lives in, so a
// symlinked config dir (~/.claude -> dotfiles/claude) must not skew the target.
func TestDoLinkRelativeThroughSymlinkedConfigDir(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	store := cfg.Roots[0].Path
	src := mkSkill(t, store, "commit", "c")
	mkSkill(t, store, "eli5", "e")

	real := mkDir(t, filepath.Join(home, "dotfiles", "claude", "skills"))
	if err := os.Symlink("dotfiles/claude", filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	// Seed the dir with a relative link so the tool matches that convention.
	if err := os.Symlink("../../../.agents/skills/eli5", filepath.Join(real, "eli5")); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(home, ".claude", "skills")
	cfg.Roots = append(cfg.Roots, Root{Label: "claude", Path: claude})
	link := filepath.Join(claude, "commit")

	out := capture(t, func() {
		if rc := DoLink(cfg, []string{"commit", "claude"}); rc != 0 {
			t.Errorf("rc = %d", rc)
		}
	})
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("%v; output = %q", err, out)
	}
	if filepath.IsAbs(target) {
		t.Errorf("link target = %q, want a relative path", target)
	}
	if _, err := os.Stat(link); err != nil {
		t.Errorf("the link to %q dangles: %v", target, err)
	}
	if realPath(link) != src {
		t.Errorf("link -> %s, want %s", realPath(link), src)
	}

	out = capture(t, func() {
		if rc := DoLink(cfg, []string{"commit", "claude"}); rc != 0 {
			t.Errorf("second run: rc = %d", rc)
		}
	})
	if !strings.Contains(out, "already linked") {
		t.Errorf("second run: output = %q", out)
	}
}

// With the store behind a symlink too, the target spells out the real layout.
func TestDoLinkRelativeToSymlinkedStore(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "claude")
	claude := cfg.Roots[0].Path
	src := mkSkill(t, filepath.Join(home, "dotfiles", "agents", "skills"), "alpha", "a")
	if err := os.Symlink("dotfiles/agents", filepath.Join(home, ".agents")); err != nil {
		t.Fatal(err)
	}
	cfg.Roots = append(cfg.Roots, Root{Label: "agents", Path: filepath.Join(home, ".agents", "skills")})
	cfg.Store = "agents"
	mkSkill(t, claude, "seed", "s")
	if err := os.Symlink("seed", filepath.Join(claude, "seedlink")); err != nil {
		t.Fatal(err)
	}

	capture(t, func() {
		if rc := DoLink(cfg, []string{"alpha", "claude"}); rc != 0 {
			t.Errorf("rc = %d", rc)
		}
	})
	link := filepath.Join(claude, "alpha")
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	if want := "../../dotfiles/agents/skills/alpha"; target != want {
		t.Errorf("link target = %q, want %q", target, want)
	}
	if realPath(link) != src {
		t.Errorf("link -> %s, want %s", realPath(link), src)
	}
}

func TestDoLinkRemovesLinkThatDoesNotResolve(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")
	other := mkSkill(t, store, "other", "o")
	link := filepath.Join(claude, "alpha")

	run := func(t *testing.T, badTarget string) {
		t.Helper()
		symlink = func(_, path string) error { return os.Symlink(badTarget, path) }
		t.Cleanup(func() { symlink = os.Symlink })

		out := capture(t, func() {
			if rc := DoLink(cfg, []string{"alpha", "claude"}); rc != 1 {
				t.Errorf("rc = %d, want 1", rc)
			}
		})
		if !strings.HasPrefix(out, "err") || !strings.Contains(out, "does not resolve to") {
			t.Errorf("output = %q", out)
		}
		if strings.Contains(out, "ok ") {
			t.Errorf("a failed link must not be reported as ok: %q", out)
		}
		if lexists(link) {
			t.Error("the bad link was left behind")
		}
	}

	t.Run("dangling", func(t *testing.T) { run(t, "../nowhere/alpha") })
	t.Run("wrong skill", func(t *testing.T) { run(t, other) })
	t.Run("while replacing a broken link", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(store, "gone"), link); err != nil {
			t.Fatal(err)
		}
		run(t, "../nowhere/alpha")
	})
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
