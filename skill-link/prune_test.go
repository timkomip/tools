package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkLink(t *testing.T, target, path string) string {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// prune runs `skill-link --prune args...` the way the command line does.
func prune(t *testing.T, cfg *Config, wantRC int, args ...string) string {
	t.Helper()
	return capture(t, func() {
		if rc := DoList(cfg, append([]string{"--prune"}, args...)); rc != wantRC {
			t.Errorf("rc = %d, want %d", rc, wantRC)
		}
	})
}

func wantOutput(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

func TestPruneSkipsTheStore(t *testing.T) {
	cfg := testConfig(t, testHome(t), "agents", "claude")
	link := mkLink(t, "/nonexistent/usb/big-skill", filepath.Join(cfg.StoreDir(), "big-skill"))

	out := prune(t, cfg, 0)
	wantOutput(t, out, "skipped 1 broken link(s) in the store (agents); "+
		"remove them by hand or pass --include-store", "big-skill -> /nonexistent/usb/big-skill")
	if strings.Contains(out, "no broken links") {
		t.Errorf("output = %q", out)
	}
	if !isSymlink(t, link) {
		t.Fatal("prune removed a link from the store")
	}

	wantOutput(t, prune(t, cfg, 0, "--include-store"), "removed broken big-skill from agents")
	if lexists(link) {
		t.Error("--include-store left the broken link behind")
	}
}

// Built-in defaults do not reject two roots that are the same directory.
func TestPruneSkipsTheStoreUnderAnotherLabel(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	store := cfg.StoreDir()
	alias := mkLink(t, store, filepath.Join(mkDir(t, filepath.Join(home, ".claude")), "skills"))
	cfg.Roots = append(cfg.Roots, Root{"claude", alias})
	link := mkLink(t, filepath.Join(store, "gone"), filepath.Join(store, "ghost"))

	wantOutput(t, prune(t, cfg, 0), "skipped 1 broken link(s) in the store (agents)")
	if !isSymlink(t, link) {
		t.Fatal("prune removed a store link through its other label")
	}
	prune(t, cfg, 0, "--include-store") // must not trip over the second label
	if lexists(link) {
		t.Error("--include-store left the broken link behind")
	}
}

func TestPruneOnlyTakesLinksIntoRoots(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path

	outside := mkLink(t, "/nonexistent/repo/ext", filepath.Join(claude, "ext"))
	sibling := mkLink(t, store+"-old/x", filepath.Join(claude, "sibling"))
	abs := mkLink(t, filepath.Join(store, "gone"), filepath.Join(claude, "abs"))
	rel := mkLink(t, "../../.agents/skills/gone", filepath.Join(claude, "rel"))

	out := prune(t, cfg, 0)
	wantOutput(t, out,
		"kept ext in claude: points outside every root (/nonexistent/repo/ext)",
		"kept sibling in claude: points outside every root (~/.agents/skills-old/x)",
		"removed broken abs from claude", "removed broken rel from claude")
	for _, p := range []string{outside, sibling} {
		if !isSymlink(t, p) {
			t.Errorf("%s was removed", p)
		}
	}
	for _, p := range []string{abs, rel} {
		if lexists(p) {
			t.Errorf("%s survived", p)
		}
	}
}

// Roots often sit behind symlinks (a dotfiles repo), on either end of the link.
func TestPruneOwnershipThroughSymlinkedRoots(t *testing.T) {
	home := testHome(t)
	dots := mkDir(t, filepath.Join(home, "src", "dotfiles"))
	mkDir(t, filepath.Join(dots, "agents", "skills"))
	mkDir(t, filepath.Join(dots, "claude", "skills"))
	mkLink(t, filepath.Join(dots, "agents"), filepath.Join(home, ".agents"))
	mkLink(t, filepath.Join(dots, "claude"), filepath.Join(home, ".claude"))
	cfg := testConfig(t, home, "agents", "claude")
	claude := cfg.Roots[1].Path

	links := []string{
		mkLink(t, filepath.Join(home, ".agents", "skills", "gone"), filepath.Join(claude, "configured")),
		mkLink(t, filepath.Join(dots, "agents", "skills", "gone"), filepath.Join(claude, "real")),
		// Relative to the real dir this is the store; relative to ~/.claude it is not.
		mkLink(t, "../../agents/skills/gone", filepath.Join(claude, "rel")),
	}
	// The other way round: only a naive join against ~/.claude lands in the store.
	kept := mkLink(t, "../../.agents/skills/gone", filepath.Join(claude, "naive"))

	prune(t, cfg, 0)
	for _, p := range links {
		if lexists(p) {
			t.Errorf("%s survived", p)
		}
	}
	if !isSymlink(t, kept) {
		t.Error("a link pointing outside every root was removed")
	}
}

func TestPruneDryRun(t *testing.T) {
	cfg := testConfig(t, testHome(t), "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	links := []string{
		mkLink(t, "/nonexistent/s", filepath.Join(store, "stored")),
		mkLink(t, filepath.Join(store, "gone"), filepath.Join(claude, "one")),
		mkLink(t, filepath.Join(store, "gone"), filepath.Join(claude, "two")),
	}

	for _, flag := range []string{"--dry-run", "-n"} {
		out := prune(t, cfg, 0, flag)
		wantOutput(t, out, "would remove broken one from claude", "would remove broken two from claude")
		if strings.Contains(out, "would remove broken stored") {
			t.Errorf("a real prune would skip the store: %q", out)
		}
		wantOutput(t, prune(t, cfg, 0, flag, "--include-store"), "would remove broken stored from agents")
	}
	for _, p := range links {
		if !isSymlink(t, p) {
			t.Errorf("dry run removed %s", p)
		}
	}
}

func TestPruneRejectsUnknownArguments(t *testing.T) {
	cfg := testConfig(t, testHome(t), "agents", "claude")
	link := mkLink(t, filepath.Join(cfg.StoreDir(), "gone"), filepath.Join(cfg.Roots[1].Path, "ghost"))

	prune(t, cfg, 2, "--dryrun")
	if !isSymlink(t, link) {
		t.Fatal("a mistyped flag must not turn into a real prune")
	}
}

func TestPruneReportsHiddenLinks(t *testing.T) {
	cfg := testConfig(t, testHome(t), "agents", "claude")
	link := mkLink(t, filepath.Join(cfg.StoreDir(), "gone"), filepath.Join(cfg.Roots[1].Path, ".ghost"))

	out := prune(t, cfg, 0)
	wantOutput(t, out, "1 hidden broken link(s) skipped; pass --all")
	if strings.Contains(out, "no broken links") {
		t.Errorf("output = %q", out)
	}
	if !isSymlink(t, link) {
		t.Fatal("a hidden link was removed without --all")
	}

	showHidden = true
	defer func() { showHidden = false }()
	out = prune(t, cfg, 0)
	wantOutput(t, out, "removed broken .ghost from claude")
	if strings.Contains(out, "hidden") {
		t.Errorf("output = %q", out)
	}
}

func TestPruneContinuesPastErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete from a read-only dir")
	}
	cfg := testConfig(t, testHome(t), "agents", "claude", "codex")
	gone, claude, codex := filepath.Join(cfg.StoreDir(), "gone"), cfg.Roots[1].Path, cfg.Roots[2].Path
	stuck := mkLink(t, gone, filepath.Join(claude, "b"))
	others := []string{
		mkLink(t, gone, filepath.Join(codex, "a")),
		mkLink(t, gone, filepath.Join(codex, "c")),
	}
	if err := os.Chmod(claude, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(claude, 0o755) })

	out, stderr, rc := captureAll(t, func() int { return DoList(cfg, []string{"--prune"}) })
	if rc != 1 {
		t.Errorf("rc = %d, want 1", rc)
	}
	wantOutput(t, stderr, "permission denied")
	wantOutput(t, out, "removed broken a from codex", "removed broken c from codex")
	for _, p := range others {
		if lexists(p) {
			t.Errorf("%s survived", p)
		}
	}
	if !isSymlink(t, stuck) {
		t.Error("the unremovable link is gone")
	}
}

// A store that is away (unmounted, unreadable) makes every healthy link into it
// look broken. Those skills are not gone, so their links must survive.
func TestPruneKeepsLinksIntoAnUnavailableRoot(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	link := mkLink(t, mkSkill(t, store, "alpha", "a"), filepath.Join(claude, "alpha"))

	t.Run("missing", func(t *testing.T) {
		if err := os.Rename(store, store+".away"); err != nil {
			t.Fatal(err)
		}
		defer os.Rename(store+".away", store)
		wantOutput(t, prune(t, cfg, 0), "kept alpha in claude: root agents is not available (~/.agents/skills/alpha)")
	})

	t.Run("dangling symlink", func(t *testing.T) {
		if err := os.Rename(store, store+".away"); err != nil {
			t.Fatal(err)
		}
		mkLink(t, filepath.Join(home, "usb", "skills"), store)
		defer func() { os.Remove(store); os.Rename(store+".away", store) }()
		wantOutput(t, prune(t, cfg, 0), "kept alpha in claude: root agents is not available")
	})

	t.Run("unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can read everything")
		}
		if err := os.Chmod(store, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(store, 0o755)
		wantOutput(t, prune(t, cfg, 0), "kept alpha in claude: no permission to check its target")
	})

	if !isSymlink(t, link) || !pathExists(link) {
		t.Fatal("prune removed a link whose skill still exists")
	}
}

func TestPruneTakesLinksIntoOtherRoots(t *testing.T) {
	cfg := testConfig(t, testHome(t), "agents", "claude", "codex")
	target := filepath.Join(cfg.Roots[1].Path, "gone")
	link := mkLink(t, target, filepath.Join(cfg.Roots[2].Path, "ghost"))

	// The line records the old target, so a removed link can be recreated.
	wantOutput(t, prune(t, cfg, 0), "removed broken ghost from codex  ~/.codex/skills/ghost -> ~/.claude/skills/gone")
	if lexists(link) {
		t.Error("the link survived")
	}
}
