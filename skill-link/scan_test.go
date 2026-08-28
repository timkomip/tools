package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestTreeHash(t *testing.T) {
	dir := t.TempDir()
	a := mkSkill(t, dir, "a", "hello")
	b := mkSkill(t, dir, "b", "hello")
	ignore := map[string]bool{".DS_Store": true, ".git": true}

	if treeHash(a, ignore) != treeHash(b, ignore) {
		t.Error("identical trees should hash the same")
	}

	// Ignored names must not move the hash, in a file or a whole directory.
	before := treeHash(a, ignore)
	writeFile(t, filepath.Join(a, ".DS_Store"), "junk")
	writeFile(t, filepath.Join(a, ".git", "HEAD"), "ref: refs/heads/main")
	if treeHash(a, ignore) != before {
		t.Error("ignored entries changed the hash")
	}

	// Content and file names must move it.
	writeFile(t, filepath.Join(a, "SKILL.md"), "hello world")
	if treeHash(a, ignore) == before {
		t.Error("changed content should change the hash")
	}
	writeFile(t, filepath.Join(b, "extra.md"), "x")
	if treeHash(b, ignore) == before {
		t.Error("an added file should change the hash")
	}
}

func TestTreeHashUsesRelativePaths(t *testing.T) {
	dir := t.TempDir()
	a := mkSkill(t, dir, "a", "same")
	b := mkSkill(t, dir, "b", "same")
	// The hash must describe the tree, not where the tree happens to live.
	if treeHash(a, nil) != treeHash(b, nil) {
		t.Error("hash should not depend on the directory name")
	}
}

func TestScanRootsClassifiesEntries(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	store := cfg.Roots[0].Path
	claude := cfg.Roots[1].Path

	real := mkSkill(t, store, "alpha", "a")
	mkSkill(t, claude, "beta", "b") // a real dir only claude has

	// a good symlink, a broken one, a stray file and a hidden entry
	if err := os.Symlink(real, filepath.Join(claude, "alpha")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(store, "gone"), filepath.Join(claude, "gamma")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(claude, "loose.md"), "x")
	mkSkill(t, claude, ".system", "hidden")

	sc := ScanRoots(cfg, false)

	if e := sc.Skills["alpha"]["agents"]; e == nil || e.Kind != KindDir {
		t.Fatalf("alpha in the store = %+v, want a real dir", e)
	}
	e := sc.Skills["alpha"]["claude"]
	if e == nil || e.Kind != KindLink {
		t.Fatalf("alpha in claude = %+v, want a link", e)
	}
	if e.TargetRoot != "agents" {
		t.Errorf("alpha link target root = %q, want agents", e.TargetRoot)
	}
	if g := sc.Skills["gamma"]["claude"]; g == nil || g.Kind != KindBroken {
		t.Fatalf("gamma = %+v, want a broken link", g)
	}
	if _, ok := sc.Skills[".system"]; ok {
		t.Error("hidden entries should be skipped without --all")
	}

	claudeStatus := sc.Roots[1]
	if claudeStatus.Count != 2 || claudeStatus.Broken != 1 {
		t.Errorf("claude counts = %d skills, %d broken; want 2, 1", claudeStatus.Count, claudeStatus.Broken)
	}
	if !reflect.DeepEqual(claudeStatus.Strays, []string{"loose.md"}) {
		t.Errorf("strays = %v", claudeStatus.Strays)
	}
	if sc.Roots[2].Exists != true || sc.Roots[2].Count != 0 {
		t.Errorf("codex should exist and be empty: %+v", sc.Roots[2])
	}

	// --all includes dot entries.
	if sc := ScanRoots(cfg, true); sc.Skills[".system"]["claude"] == nil {
		t.Error("--all should include dot entries")
	}
}

func TestScanRootsMissingRoot(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	cfg.Roots = append(cfg.Roots, Root{Label: "ghost", Path: filepath.Join(home, ".ghost", "skills")})

	sc := ScanRoots(cfg, false)
	if sc.Roots[1].Exists {
		t.Error("a missing root should be reported as not existing")
	}
}

func TestMarkDivergenceAndDuplicates(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	store, claude, codex := cfg.Roots[0].Path, cfg.Roots[1].Path, cfg.Roots[2].Path

	// same name, different content in claude
	mkSkill(t, store, "alpha", "one")
	mkSkill(t, claude, "alpha", "two")
	mkSkill(t, codex, "alpha", "one")

	// identical copies in two roots
	mkSkill(t, store, "beta", "same")
	mkSkill(t, claude, "beta", "same")

	sc := ScanRoots(cfg, false)
	diverged := MarkDivergence(cfg, sc)

	if !reflect.DeepEqual(diverged, []string{"alpha"}) {
		t.Fatalf("diverged = %v, want [alpha]", diverged)
	}
	marks := map[string]string{}
	for label, e := range sc.Skills["alpha"] {
		marks[label] = e.Mark
	}
	if marks["agents"] != "a" || marks["codex"] != "a" || marks["claude"] != "b" {
		t.Errorf("marks = %v, want agents/codex 'a' and claude 'b'", marks)
	}
	if sc.Skills["beta"]["agents"].Mark != "" {
		t.Error("identical copies should not be marked")
	}

	dupes := Duplicates(cfg, sc)
	if got, ok := dupes["beta"]; !ok || !reflect.DeepEqual(got, [][]string{{"agents", "claude"}}) {
		t.Errorf("duplicates[beta] = %v", got)
	}
	if _, ok := dupes["alpha"]; !ok {
		t.Error("alpha's two identical copies (agents, codex) should be listed")
	}
}
