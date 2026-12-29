package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// renderCell draws one skill's state inside one root.
func renderCell(e *Entry, w int) string {
	switch {
	case e == nil:
		return dim(center("-", w))
	case e.Kind == KindBroken:
		return red(center("✗", w))
	case e.Kind == KindLink:
		target := e.TargetRoot
		if target == "" {
			target = "ext"
		}
		txt := "→" + target
		if width(txt) > w {
			txt = string([]rune(txt)[:w])
		}
		return cyan(center(txt, w))
	default:
		return centerAs("●"+e.Mark, green("●")+yellow(e.Mark), w)
	}
}

// PrintReport is the audit table plus the follow-up sections under it.
// only is "", "diffs" or "unique".
func PrintReport(cfg *Config, sc *Scan, diverged []string, only string) {
	fmt.Println()
	fmt.Println(bold("SKILLS") + dim("   store: "+tildePath(cfg.StoreDir())))
	fmt.Println(dim("         config: " + cfg.Source))
	fmt.Println()
	labelW := labelWidth(cfg.Roots)
	for _, r := range sc.Roots {
		status := red("missing")
		if r.Exists {
			status = fmt.Sprintf("%3d skills", r.Count)
			if r.Count == 1 {
				status = "  1 skill"
			}
			if r.Broken > 0 {
				status += red(fmt.Sprintf("  +%d broken", r.Broken))
			}
		}
		fmt.Printf("  %s  %s %s\n", blue(ljust(r.Label, labelW)), ljust(tildePath(r.Path), 34), status)
		if len(r.Strays) > 0 {
			fmt.Printf("  %s  %s\n", strings.Repeat(" ", labelW), dim("stray files: "+strings.Join(r.Strays, ", ")))
		}
	}
	fmt.Println()

	names := sc.Names()
	switch only {
	case "diffs":
		names = filterNames(names, func(n string) bool { return contains(diverged, n) })
		fmt.Println(bold("DIVERGENT SKILLS"))
	case "unique":
		names = filterNames(names, func(n string) bool { return len(sc.Skills[n]) == 1 })
		fmt.Println(bold("SINGLE-ROOT SKILLS"))
	}

	if len(names) == 0 {
		fmt.Println(dim("  (none)"))
		fmt.Println()
		return
	}

	labels := labelsOf(cfg.Roots)
	widths := make([]int, len(labels))
	for i, l := range labels {
		widths[i] = max(width(l), 8)
	}
	nameW := 12
	for _, n := range names {
		nameW = max(nameW, width(n))
	}
	nameW += 2

	header := strings.Repeat(" ", nameW)
	total := nameW
	for i, l := range labels {
		header += blue(center(l, widths[i]))
		total += widths[i]
	}
	fmt.Println(header)
	fmt.Println(dim(strings.Repeat("-", total)))

	for _, n := range names {
		row := bold(n) + strings.Repeat(" ", nameW-width(n))
		for i, l := range labels {
			row += renderCell(sc.Skills[n][l], widths[i])
		}
		fmt.Println(row)
	}
	fmt.Println()

	if only != "" {
		return
	}
	printBroken(cfg, sc)
	printDuplicates(cfg, sc)
	printDiverged(cfg, sc, diverged)

	fmt.Println(dim("legend: ") + green("●") + dim(" real dir   ") + cyan("→root") +
		dim(" symlink   ") + cyan("→ext") + dim(" symlink outside every root   ") + red("✗") + dim(" broken link   ") + dim("-") +
		dim(" absent   ") + yellow("a/b") + dim(" content group when copies differ"))
	fmt.Println()
}

func printBroken(cfg *Config, sc *Scan) {
	type row struct {
		name, label string
		e           *Entry
	}
	var rows []row
	for _, n := range sc.Names() {
		for _, r := range cfg.Roots {
			if e, ok := sc.Skills[n][r.Label]; ok && e.Kind == KindBroken {
				rows = append(rows, row{n, r.Label, e})
			}
		}
	}
	if len(rows) == 0 {
		return
	}
	fmt.Println(bold(red("BROKEN LINKS")) +
		dim("  (target gone — e.g. `skills remove` in another config dir)"))
	for _, r := range rows {
		fmt.Printf("  %s %s -> %s\n", bold(ljust(r.name, 24)), blue(r.label), dim(tildePath(r.e.Target)))
	}
	fmt.Println(dim("  prune them: skill-link --prune  (preview with --dry-run)"))
	fmt.Println()
}

func printDuplicates(cfg *Config, sc *Scan) {
	dupes := Duplicates(cfg, sc)
	if len(dupes) == 0 {
		return
	}
	names := make([]string, 0, len(dupes))
	for n := range dupes {
		names = append(names, n)
	}
	sort.Strings(names)

	fmt.Println(bold("IDENTICAL COPIES") + dim("  (duplicated content — could be symlinks)"))
	for _, n := range names {
		for _, group := range dupes[n] {
			colored := make([]string, len(group))
			for i, l := range group {
				colored[i] = blue(l)
			}
			fmt.Printf("  %s %s\n", bold(ljust(n, 24)), strings.Join(colored, " = "))
		}
	}
	fmt.Println()
}

func printDiverged(cfg *Config, sc *Scan, diverged []string) {
	if len(diverged) == 0 {
		return
	}
	fmt.Println(bold("CONTENT DIFFERS") + dim("  (same name, different real copies)"))
	for _, n := range diverged {
		groups := map[string][]string{}
		for _, r := range cfg.Roots {
			if e, ok := sc.Skills[n][r.Label]; ok && e.Kind == KindDir {
				groups[e.Mark] = append(groups[e.Mark], r.Label)
			}
		}
		marks := make([]string, 0, len(groups))
		for m := range groups {
			marks = append(marks, m)
		}
		sort.Strings(marks)
		parts := make([]string, len(marks))
		for i, m := range marks {
			parts[i] = yellow(m) + ":" + strings.Join(groups[m], "+")
		}
		fmt.Printf("  %s %s\n", bold(ljust(n, 24)), strings.Join(parts, "  "))
	}
	fmt.Println(dim("  diff one: skill-link --diff <name> [root | rootA rootB]"))
	fmt.Println()
}

// DoDiff shells out to diff(1) for two copies of one skill, and exits the way
// diff(1) does: 0 identical, 1 different, 2 trouble.
func DoDiff(cfg *Config, sc *Scan, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: skill-link --diff NAME [ROOT | ROOT ROOT]")
		return 2
	}
	name := args[0]
	perRoot, ok := sc.Skills[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "no skill named %q\n", name)
		return 2
	}

	var order []string
	for _, r := range cfg.Roots {
		if _, ok := perRoot[r.Label]; ok {
			order = append(order, r.Label)
		}
	}

	var a, b string
	if len(args) >= 3 {
		a, b = args[1], args[2]
	} else if len(args) == 2 {
		// One root: put it up against the store copy, or the first other real copy.
		b = args[1]
		if e, ok := perRoot[cfg.Store]; ok && b != cfg.Store && e.Kind != KindBroken {
			a = cfg.Store
		} else if other := filterNames(order, func(l string) bool {
			return l != b && perRoot[l].Kind == KindDir
		}); len(other) > 0 {
			a = other[0]
		} else {
			fmt.Fprintf(os.Stderr, "%s has no other real copy to compare with root %q\n", name, b)
			return 2
		}
	} else {
		pick := filterNames(order, func(l string) bool { return perRoot[l].Kind == KindDir })
		if len(pick) < 2 {
			pick = order
		}
		if len(pick) < 2 {
			fmt.Fprintf(os.Stderr, "%s exists in only one root (%s)\n", name, order[0])
			return 2
		}
		a, b = pick[0], pick[1]
		for _, l := range pick { // prefer a pair that differs over an identical one
			if perRoot[l].Kind == KindDir && perRoot[l].Hash != perRoot[a].Hash {
				b = l
				break
			}
		}
	}
	for _, l := range []string{a, b} {
		if _, ok := perRoot[l]; !ok {
			fmt.Fprintf(os.Stderr, "%s not in root %q (have: %s)\n", name, l, strings.Join(order, ", "))
			return 2
		}
		if perRoot[l].Kind == KindBroken {
			fmt.Fprintln(os.Stderr, errLine(fmt.Sprintf("%s: broken link in root %q", bold(name), l)))
			return 2
		}
	}

	if _, err := exec.LookPath("diff"); err != nil {
		fmt.Fprintln(os.Stderr, errLine("diff(1) not found"))
		return 2
	}

	pa, pb := perRoot[a].Target, perRoot[b].Target
	fmt.Println(bold(fmt.Sprintf("%s: %s vs %s", name, a, b)))
	fmt.Println(dim(fmt.Sprintf("  a = %s\n  b = %s", tildePath(pa), tildePath(pb))))
	fmt.Println()

	argv := []string{"-ru", "--label", a + "/" + name, "--label", b + "/" + name}
	for _, n := range cfg.Ignore { // so the verdict matches the report's
		argv = append(argv, "-x", n)
	}
	cmd := exec.Command("diff", append(argv, pa, pb)...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		fmt.Println(green("identical"))
		return 0
	case errors.As(err, &exit):
		if exit.ExitCode() == 1 {
			return 1
		}
		return 2 // diff(1) has already said why
	default:
		fmt.Fprintln(os.Stderr, errLine(err.Error()))
		return 2
	}
}

func filterNames(names []string, keep func(string) bool) []string {
	var out []string
	for _, n := range names {
		if keep(n) {
			out = append(out, n)
		}
	}
	return out
}
