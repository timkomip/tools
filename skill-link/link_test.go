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
	cfg := testConfig(t, home, "agents", "claude", "codex")
	mkSkill(t, cfg.Roots[0].Path, "commit", "c")
	mkSkill(t, cfg.Roots[0].Path, "eli5", "e")
	mkSkill(t, cfg.Roots[0].Path, "codex", "named like a root")

	proj := mkDir(t, filepath.Join(home, "proj"))
	writeFile(t, filepath.Join(proj, ".claude", "settings.json"), "")
	mkSkill(t, proj, "eli5", "a dir named like a skill")
	writeFile(t, filepath.Join(proj, "eli5", "AGENTS.md"), "")
	writeFile(t, filepath.Join(proj, "api", "AGENTS.md"), "")
	mkDir(t, filepath.Join(proj, "api", "skills"))
	mkDir(t, filepath.Join(proj, "skills"))
	t.Chdir(proj)

	tests := []struct {
		name          string
		args          []string
		skills, dests []string
	}{
		{"skills then dests", []string{"commit", "eli5", "claude", "~/.codex", "./x", "/abs/p"},
			[]string{"commit", "eli5"}, []string{"claude", "~/.codex", "./x", "/abs/p"}},
		{"skill named like a root", []string{"codex", "claude"}, []string{"codex"}, []string{"claude"}},
		{"skill named like a root before another skill", []string{"codex", "eli5", "claude"},
			[]string{"codex", "eli5"}, []string{"claude"}},
		{"trailing labels are all dests", []string{"commit", "codex", "claude"},
			[]string{"commit"}, []string{"codex", "claude"}},
		{"bare relative config dir", []string{"commit", ".claude"}, []string{"commit"}, []string{".claude"}},
		{"bare skills dir", []string{"commit", "skills"}, []string{"commit"}, []string{"skills"}},
		{"any other bare name is a skill, even if such a dir exists", []string{"commit", "api", "claude"},
			[]string{"commit", "api"}, []string{"claude"}},
		{"a known skill wins over a dir of that name", []string{"commit", "eli5", "claude"},
			[]string{"commit", "eli5"}, []string{"claude"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			skills, dests, err := splitArgs(cfg, tc.args)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(skills, tc.skills) || !reflect.DeepEqual(dests, tc.dests) {
				t.Errorf("skills = %v, dests = %v; want %v, %v", skills, dests, tc.skills, tc.dests)
			}
		})
	}

	errs := []struct {
		name string
		args []string
		want string // the argument the message must name
	}{
		{"no dest", []string{"commit", "eli5"}, `"eli5"`},
		{"bare dir that needs a ./", []string{"commit", "api"}, "./api"},
		{"only labels, none a skill", []string{"claude", "agents"}, `"claude"`},
		{"only one argument", []string{"claude"}, `"claude"`},
		{"only one argument, both a label and a skill", []string{"codex"}, "only argument"},
		{"dest before a skill", []string{"commit", "claude", "eli5", "~/.codex"}, `"claude"`},
		{"path where a skill belongs", []string{"../x", "claude"}, `"../x"`},
	}
	for _, tc := range errs {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := splitArgs(cfg, tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to name %s", err, tc.want)
			}
		})
	}
}

func TestDoLinkPositionalArgs(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "commit", "c")
	mkSkill(t, store, "codex", "named like a root")

	if out, stderr, rc := captureAll(t, func() int { return DoLink(cfg, []string{"codex", "claude"}) }); rc != 0 {
		t.Errorf("rc = %d, stdout = %q, stderr = %q", rc, out, stderr)
	}
	if got := realPath(filepath.Join(claude, "codex")); got != filepath.Join(store, "codex") {
		t.Errorf("codex -> %s, want the store copy", got)
	}

	proj := mkDir(t, filepath.Join(home, "proj"))
	writeFile(t, filepath.Join(proj, ".claude", "settings.json"), "")
	t.Chdir(proj)
	if out, stderr, rc := captureAll(t, func() int { return DoLink(cfg, []string{"commit", ".claude"}) }); rc != 0 {
		t.Errorf("rc = %d, stdout = %q, stderr = %q", rc, out, stderr)
	}
	if got := realPath(filepath.Join(proj, ".claude", "skills", "commit")); got != filepath.Join(store, "commit") {
		t.Errorf("commit -> %s, want the store copy", got)
	}

	_, stderr, rc := captureAll(t, func() int { return DoUnlink(cfg, []string{"claude", "codex"}) })
	if rc != 2 || !strings.Contains(stderr, `"claude"`) || !strings.Contains(stderr, "usage:") {
		t.Errorf("rc = %d, stderr = %q; want 2 and the ambiguous argument named", rc, stderr)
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

		out := captureStderr(t, func() {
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
		out := captureStderr(t, func() {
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
		out := captureStderr(t, func() {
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
		out := captureStderr(t, func() {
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

func TestDoLinkForce(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	src := mkSkill(t, store, "alpha", "a")
	elsewhere := mkSkill(t, filepath.Join(home, "elsewhere"), "alpha", "other")
	link := filepath.Join(claude, "alpha")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}

	_, stderr, rc := captureAll(t, func() int { return DoLink(cfg, []string{"alpha", "claude"}) })
	if rc != 1 || !strings.Contains(stderr, "--force") || realPath(link) != elsewhere {
		t.Errorf("without --force: rc = %d, stderr = %q, link -> %s", rc, stderr, realPath(link))
	}

	for _, args := range [][]string{{"--force", "alpha", "claude"}, {"alpha", "claude", "-f"}} {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, link); err != nil {
			t.Fatal(err)
		}
		out, stderr, rc := captureAll(t, func() int { return DoLink(cfg, args) })
		if rc != 0 || realPath(link) != src {
			t.Errorf("%v: rc = %d, stderr = %q, link -> %s", args, rc, stderr, realPath(link))
		}
		if !strings.Contains(out, "~/elsewhere/alpha") {
			t.Errorf("%v: output should name the old target, got %q", args, out)
		}
	}
	if !isDir(elsewhere) {
		t.Error("the old target itself must survive")
	}

	// A real directory is never replaced.
	mkSkill(t, store, "beta", "b")
	local := mkSkill(t, claude, "beta", "local edits")
	_, stderr, rc = captureAll(t, func() int { return DoLink(cfg, []string{"--force", "beta", "claude"}) })
	if rc != 1 || !strings.Contains(stderr, "not clobbering") || isSymlink(t, local) || !lexists(filepath.Join(local, "SKILL.md")) {
		t.Errorf("real dir with --force: rc = %d, stderr = %q", rc, stderr)
	}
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
		out := captureStderr(t, func() {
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
		out := captureStderr(t, func() {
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

func TestErrorsGoToStderr(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[1].Path, "orphan", "real dir outside the store")

	tests := []struct {
		name string
		run  func() int
		want string
	}{
		{"link", func() int { return DoLink(cfg, []string{"orphan", "claude"}) }, "it is a real dir in: claude"},
		{"unlink", func() int { return DoUnlink(cfg, []string{"orphan", "claude"}) }, "refusing to delete"},
		{"dest", func() int { return DoUnlink(cfg, []string{"orphan", "/nope"}) }, "no such directory"},
		{"init", func() int { return DoInit(writeTemp(t), nil) }, "already exists"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, rc := captureAll(t, tc.run)
			if rc != 1 || stdout != "" || !strings.Contains(stderr, "err ") || !strings.Contains(stderr, tc.want) {
				t.Errorf("rc = %d, stdout = %q, stderr = %q; want 1 and %q on stderr only", rc, stdout, stderr, tc.want)
			}
		})
	}
}

func writeTemp(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	writeFile(t, path, "")
	return path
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
