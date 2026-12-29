package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCenter(t *testing.T) {
	// The layout matches the original tool's, so the padding rule has to match
	// Python's str.center exactly, including which side gets the odd space.
	tests := []struct {
		s    string
		w    int
		want string
	}{
		{"a", 4, " a  "},
		{"ab", 5, "  ab "},
		{"-", 8, "   -    "},
		{"●", 8, "   ●    "},
		{"→agents", 8, "→agents "},
		{"x", 3, " x "},
		{"abc", 9, "   abc   "},
		{"toolong", 4, "toolong"},
	}
	for _, tc := range tests {
		if got := center(tc.s, tc.w); got != tc.want {
			t.Errorf("center(%q, %d) = %q, want %q", tc.s, tc.w, got, tc.want)
		}
	}
}

func TestLjust(t *testing.T) {
	if got := ljust("ab", 5); got != "ab   " {
		t.Errorf("ljust = %q", got)
	}
	if got := ljust("abcdef", 3); got != "abcdef" {
		t.Errorf("ljust should not truncate, got %q", got)
	}
}

func TestRenderCell(t *testing.T) {
	tests := []struct {
		name string
		e    *Entry
		want string
	}{
		{"absent", nil, "   -    "},
		{"broken", &Entry{Kind: KindBroken}, "   ✗    "},
		{"link", &Entry{Kind: KindLink, TargetRoot: "agents"}, "→agents "},
		{"link outside every root", &Entry{Kind: KindLink}, "  →ext  "},
		{"real dir", &Entry{Kind: KindDir}, "   ●    "},
		{"marked real dir", &Entry{Kind: KindDir, Mark: "b"}, "   ●b   "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := renderCell(tc.e, 8); got != tc.want {
				t.Errorf("renderCell = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRenderCellTruncatesLongTarget(t *testing.T) {
	got := renderCell(&Entry{Kind: KindLink, TargetRoot: "averylongrootlabel"}, 8)
	if width(got) != 8 {
		t.Errorf("renderCell = %q (width %d), want width 8", got, width(got))
	}
}

func TestPrintReport(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	cfg.Source = "test config"
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path

	mkSkill(t, store, "alpha", "a")
	mkSkill(t, claude, "alpha", "different")
	mkSkill(t, claude, "beta", "b")
	writeFile(t, claude+"/loose.md", "x")

	sc := ScanRoots(cfg, false)
	diverged := MarkDivergence(cfg, sc)
	out := capture(t, func() { PrintReport(cfg, sc, diverged, "") })

	for _, want := range []string{
		"store: ~/.agents/skills",
		"config: test config",
		"stray files: loose.md",
		"CONTENT DIFFERS",
		"alpha",
		"legend:",
		"→ext",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q\n%s", want, out)
		}
	}

	// The header line and every row must be the same width.
	lines := strings.Split(out, "\n")
	var ruler string
	for _, l := range lines {
		if strings.HasPrefix(l, "---") {
			ruler = l
		}
	}
	if ruler == "" {
		t.Fatalf("no table ruler found in:\n%s", out)
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "alpha") || strings.HasPrefix(l, "beta") {
			if width(l) != width(ruler) {
				t.Errorf("row %q has width %d, ruler is %d", l, width(l), width(ruler))
			}
		}
	}
}

func TestPrintReportRootLines(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "a-rather-long-label")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "a")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "a")
	mkSkill(t, cfg.Roots[1].Path, "beta", "b")

	sc := ScanRoots(cfg, false)
	out := capture(t, func() { PrintReport(cfg, sc, nil, "") })

	var one, two string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(l, "  1 skill") {
			one = l
		}
		if strings.HasSuffix(l, "  2 skills") {
			two = l
		}
	}
	if one == "" || two == "" {
		t.Fatalf("want a line ending in `1 skill` and one in `2 skills`:\n%s", out)
	}
	if strings.Index(one, "~/") != strings.Index(two, "~/") {
		t.Errorf("paths do not line up:\n%s\n%s", one, two)
	}
}

func TestPrintReportFilters(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path

	mkSkill(t, store, "alpha", "a")
	mkSkill(t, claude, "alpha", "different")
	mkSkill(t, claude, "solo", "s")

	sc := ScanRoots(cfg, false)
	diverged := MarkDivergence(cfg, sc)

	diffs := capture(t, func() { PrintReport(cfg, sc, diverged, "diffs") })
	if !strings.Contains(diffs, "DIVERGENT SKILLS") || !strings.Contains(diffs, "alpha") {
		t.Errorf("--diffs output = %q", diffs)
	}
	if strings.Contains(diffs, "solo") {
		t.Error("--diffs should not list identical skills")
	}

	unique := capture(t, func() { PrintReport(cfg, sc, diverged, "unique") })
	if !strings.Contains(unique, "SINGLE-ROOT SKILLS") || !strings.Contains(unique, "solo") {
		t.Errorf("--unique output = %q", unique)
	}
	if strings.Contains(unique, "alpha") {
		t.Error("--unique should not list skills present in two roots")
	}
}

func TestPrintReportEmpty(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	sc := ScanRoots(cfg, false)
	out := capture(t, func() { PrintReport(cfg, sc, nil, "") })
	if !strings.Contains(out, "(none)") {
		t.Errorf("output = %q", out)
	}
}

func TestPrintReportBrokenAndDuplicates(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path

	mkSkill(t, store, "dup", "same")
	mkSkill(t, claude, "dup", "same")
	symlinkBroken(t, store, claude, "ghost")

	sc := ScanRoots(cfg, false)
	out := capture(t, func() { PrintReport(cfg, sc, MarkDivergence(cfg, sc), "") })

	if !strings.Contains(out, "BROKEN LINKS") || !strings.Contains(out, "ghost") {
		t.Errorf("missing broken links section:\n%s", out)
	}
	if !strings.Contains(out, "IDENTICAL COPIES") || !strings.Contains(out, "agents = claude") {
		t.Errorf("missing identical copies section:\n%s", out)
	}
}

func TestDoList(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "a")

	if rc := capture2(t, func() int { return DoList(cfg, nil) }); rc != 0 {
		t.Errorf("rc = %d", rc)
	}
	if rc := capture2(t, func() int { return DoList(cfg, []string{"--bogus"}) }); rc != 2 {
		t.Errorf("unknown option rc = %d, want 2", rc)
	}
	if rc := capture2(t, func() int { return DoList(cfg, []string{"--unique"}) }); rc != 0 {
		t.Errorf("--unique rc = %d", rc)
	}
}

func TestDoListCheck(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	store, claude := cfg.Roots[0].Path, cfg.Roots[1].Path
	mkSkill(t, store, "alpha", "a")
	check := func(args ...string) int {
		_, _, rc := captureAll(t, func() int { return DoList(cfg, args) })
		return rc
	}

	if rc := check("--check"); rc != 0 {
		t.Errorf("clean: rc = %d, want 0", rc)
	}

	symlinkBroken(t, store, claude, "ghost")
	for _, args := range [][]string{{"--check"}, {"--check", "--unique"}, {"--diffs", "--check"}} {
		if rc := check(args...); rc != 1 {
			t.Errorf("broken link, %v: rc = %d, want 1", args, rc)
		}
	}
	if rc := check(); rc != 0 {
		t.Errorf("without --check: rc = %d, want 0", rc)
	}

	if err := os.Remove(filepath.Join(claude, "ghost")); err != nil {
		t.Fatal(err)
	}
	mkSkill(t, claude, "alpha", "different")
	if rc := check("--check"); rc != 1 {
		t.Errorf("diverged copies: rc = %d, want 1", rc)
	}

	// --check describes the report, so it does not combine with an action.
	for _, args := range [][]string{{"--prune", "--check"}, {"--check", "--diff", "alpha"}} {
		if rc := check(args...); rc != 2 {
			t.Errorf("%v: rc = %d, want 2", args, rc)
		}
	}
}

func TestDoDiff(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "one")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "two")
	mkSkill(t, cfg.Roots[0].Path, "solo", "s")
	sc := ScanRoots(cfg, false)

	out := capture(t, func() {
		if rc := DoDiff(cfg, sc, []string{"alpha"}); rc != 1 {
			t.Errorf("rc = %d, want 1 when the copies differ", rc)
		}
	})
	if !strings.Contains(out, "alpha: agents vs claude") {
		t.Errorf("output = %q", out)
	}

	if rc := capture2(t, func() int { return DoDiff(cfg, sc, nil) }); rc != 2 {
		t.Error("a missing NAME should be a usage error")
	}
	if rc := capture2(t, func() int { return DoDiff(cfg, sc, []string{"nope"}) }); rc != 2 {
		t.Error("an unknown skill should exit 2")
	}
	if rc := capture2(t, func() int { return DoDiff(cfg, sc, []string{"solo"}) }); rc != 2 {
		t.Error("a skill in one root should exit 2")
	}
	if rc := capture2(t, func() int { return DoDiff(cfg, sc, []string{"alpha", "agents", "nope"}) }); rc != 2 {
		t.Error("an unknown root should exit 2")
	}
}

func TestDoDiffIdentical(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "same")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "same")
	sc := ScanRoots(cfg, false)

	out, _, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"alpha"}) })
	if rc != 0 || !strings.Contains(out, "identical") {
		t.Errorf("rc = %d, output = %q; want 0 and identical", rc, out)
	}
}

func TestDoDiffTrouble(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "one")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "two")
	symlinkBroken(t, cfg.Roots[0].Path, cfg.Roots[1].Path, "half")
	mkSkill(t, cfg.Roots[0].Path, "half", "h")
	sc := ScanRoots(cfg, false)

	// diff(1) itself exits 2 when it cannot read a side.
	if _, _, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"half"}) }); rc != 2 {
		t.Errorf("unreadable copy rc = %d, want 2", rc)
	}

	t.Setenv("PATH", "/nonexistent")
	out, stderr, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"alpha"}) })
	if rc != 2 || !strings.Contains(stderr, "diff(1) not found") {
		t.Errorf("rc = %d, stderr = %q; want 2 and a missing diff(1) error", rc, stderr)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestDoDiffPicksCopiesThatDiffer(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "same")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "same")
	mkSkill(t, cfg.Roots[2].Path, "alpha", "different")
	sc := ScanRoots(cfg, false)

	out, _, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"alpha"}) })
	if rc != 1 || !strings.Contains(out, "alpha: agents vs codex") {
		t.Errorf("rc = %d, output = %q; want 1 and the copy that differs", rc, out)
	}
}

func TestDoDiffSkipsIgnoredNames(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "same")
	writeFile(t, filepath.Join(mkSkill(t, cfg.Roots[1].Path, "alpha", "same"), ".DS_Store"), "junk")
	sc := ScanRoots(cfg, false)

	out, _, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"alpha"}) })
	if rc != 0 || !strings.Contains(out, "identical") {
		t.Errorf("rc = %d, output = %q; want the same verdict as the report", rc, out)
	}
}

func TestDoDiffRefusesABrokenLink(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "same")
	if err := os.Symlink("copy/alpha", filepath.Join(cfg.Roots[1].Path, "alpha")); err != nil {
		t.Fatal(err)
	}
	// The raw link text happens to resolve from here, but not from the root.
	mkSkill(t, filepath.Join(home, "copy"), "alpha", "same")
	t.Chdir(home)
	sc := ScanRoots(cfg, false)

	_, stderr, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{"alpha", "claude"}) })
	if rc != 2 || !strings.Contains(stderr, "broken link") {
		t.Errorf("rc = %d, stderr = %q; want 2 and a broken link error", rc, stderr)
	}
}

func TestDoDiffOneRoot(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude", "codex")
	mkSkill(t, cfg.Roots[0].Path, "alpha", "one")
	mkSkill(t, cfg.Roots[1].Path, "alpha", "two")
	mkSkill(t, cfg.Roots[2].Path, "alpha", "three")
	mkSkill(t, cfg.Roots[1].Path, "outside", "x") // not in the store
	mkSkill(t, cfg.Roots[2].Path, "outside", "y")
	mkSkill(t, cfg.Roots[0].Path, "solo", "s")
	sc := ScanRoots(cfg, false)

	tests := []struct {
		name, root, want string
		rc               int
	}{
		{"alpha", "codex", "alpha: agents vs codex", 1},
		{"alpha", "agents", "alpha: claude vs agents", 1}, // the store against the first other copy
		{"outside", "codex", "outside: claude vs codex", 1},
		{"solo", "agents", "", 2},
		{"alpha", "nope", "", 2},
	}
	for _, tc := range tests {
		out, _, rc := captureAll(t, func() int { return DoDiff(cfg, sc, []string{tc.name, tc.root}) })
		if rc != tc.rc || !strings.Contains(out, tc.want) {
			t.Errorf("--diff %s %s: rc = %d, output = %q; want %d, %q", tc.name, tc.root, rc, out, tc.rc, tc.want)
		}
	}
}

func TestDoConfig(t *testing.T) {
	home := testHome(t)
	cfg := testConfig(t, home, "agents", "claude")
	cfg.Roots = append(cfg.Roots, Root{"ghost", home + "/.ghost/skills"})
	cfg.Source = "built-in defaults (no config file)"

	out := capture(t, func() { DoConfig(cfg) })
	for _, want := range []string{"(store)", "~/.agents/skills", "missing", "ignored when hashing", "skill-link init"} {
		if !strings.Contains(out, want) {
			t.Errorf("config output missing %q\n%s", want, out)
		}
	}
}

func symlinkBroken(t *testing.T, store, dir, name string) {
	t.Helper()
	if err := os.Symlink(filepath.Join(store, "gone"), filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}
