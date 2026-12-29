package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DoInit writes a starter config file seeded from whatever agent dirs exist.
func DoInit(explicit string, args []string) int {
	force := false
	var rest []string
	for _, a := range args {
		if a == "--force" || a == "-f" {
			force = true
			continue
		}
		rest = append(rest, a)
	}
	if len(rest) > 0 {
		fmt.Fprintf(os.Stderr, "unknown argument %q; usage: skill-link init [--force]\n", rest[0])
		return 2
	}

	path := defaultConfigPath()
	if explicit != "" {
		path = expandPath(explicit)
	}
	if lexists(path) && !force {
		fmt.Fprintln(os.Stderr, errLine(tildePath(path)+" already exists — pass --force to overwrite"))
		return 1
	}

	roots := discoverRoots()
	if len(roots) == 0 {
		for _, raw := range defaultRootDirs {
			p := expandPath(raw)
			roots = append(roots, Root{
				Label: strings.TrimPrefix(filepath.Base(p), "."),
				Path:  skillsDirFor(p),
			})
		}
		fmt.Println(dim("none of " + strings.Join(defaultRootDirs, ", ") +
			" exist — writing them out as a starting point"))
	}
	store := storeFor(labelsOf(roots))

	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	if err := os.WriteFile(path, []byte(renderConfig(roots, store)), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	fmt.Println(okLine("wrote " + tildePath(path)))
	w := labelWidth(roots)
	for _, r := range roots {
		tag := ""
		if r.Label == store {
			tag = green("  (store)")
		}
		fmt.Printf("  %s  %s%s\n", blue(ljust(r.Label, w)), tildePath(r.Path), tag)
	}
	fmt.Println(dim("  edit that file to add, rename or reorder roots, then run: skill-link"))
	return 0
}

// renderConfig writes the TOML by hand so the file keeps its comments and the
// root order the user sees in the table.
func renderConfig(roots []Root, store string) string {
	var b strings.Builder
	b.WriteString("# skill-link config — see the README for every key.\n")
	b.WriteString("# The store holds the real skill directories; every other root symlinks into it.\n\n")
	fmt.Fprintf(&b, "store = %q\n\n", store)
	b.WriteString("# label = path. Key order is the column order in the table.\n")
	b.WriteString("[roots]\n")
	w := labelWidth(roots)
	for _, r := range roots {
		fmt.Fprintf(&b, "%s = %q\n", ljust(r.Label, w), tildePath(r.Path))
	}
	return b.String()
}

func labelWidth(roots []Root) int {
	w := 0
	for _, r := range roots {
		w = max(w, width(r.Label))
	}
	return w
}

// DoConfig shows what the tool actually resolved, and where it came from.
func DoConfig(cfg *Config) int {
	fmt.Println()
	fmt.Println(bold("CONFIG") + dim("   "+cfg.Source))
	fmt.Println()
	w := labelWidth(cfg.Roots)
	for _, r := range cfg.Roots {
		line := fmt.Sprintf("  %s  %s", blue(ljust(r.Label, w)), ljust(tildePath(r.Path), 34))
		if r.Label == cfg.Store {
			line += green("  (store)")
		}
		if !isDir(r.Path) {
			line += red("  missing")
		}
		fmt.Println(strings.TrimRight(line, " "))
	}
	fmt.Println()
	ignore := append([]string(nil), cfg.Ignore...)
	sort.Strings(ignore)
	fmt.Println(dim("  ignored when hashing:  " + strings.Join(ignore, ", ")))
	fmt.Println(dim("  config dir markers:    " + strings.Join(cfg.Markers, ", ")))
	if cfg.fromDefaults() {
		fmt.Println(dim("  write a config file:   skill-link init  ->  " + tildePath(defaultConfigPath())))
	}
	fmt.Println()
	return 0
}

// DoList is the default command: the audit report and its variants.
func DoList(cfg *Config, args []string) int {
	sc := ScanRoots(cfg, showHidden)
	diverged := MarkDivergence(cfg, sc)

	// --check turns the problems the report shows into exit code 1.
	reportRC := 0
	if rest := filterNames(args, func(a string) bool { return a != "--check" }); len(rest) < len(args) {
		args = rest
		if len(args) > 0 && (args[0] == "--diff" || args[0] == "-d" || args[0] == "--prune") {
			fmt.Fprintf(os.Stderr, "--check does not go with %s\n", args[0])
			return 2
		}
		if len(diverged) > 0 || hasBroken(sc) {
			reportRC = 1
		}
	}

	if len(args) == 0 {
		PrintReport(cfg, sc, diverged, "")
		return reportRC
	}
	switch args[0] {
	case "--diff", "-d":
		return DoDiff(cfg, sc, args[1:])
	case "--diffs":
		PrintReport(cfg, sc, diverged, "diffs")
		return reportRC
	case "--unique", "-u":
		PrintReport(cfg, sc, diverged, "unique")
		return reportRC
	case "--prune":
		return DoPrune(cfg, sc)
	}
	fmt.Fprintf(os.Stderr, "unknown option %q; try --help\n", args[0])
	return 2
}

func hasBroken(sc *Scan) bool {
	for _, r := range sc.Roots {
		if r.Broken > 0 {
			return true
		}
	}
	return false
}

// DoPrune deletes symlinks whose target is gone.
func DoPrune(cfg *Config, sc *Scan) int {
	found := false
	for _, n := range sc.Names() {
		for _, r := range cfg.Roots {
			e, ok := sc.Skills[n][r.Label]
			if !ok || e.Kind != KindBroken {
				continue
			}
			found = true
			if err := os.Remove(e.Path); err != nil {
				fmt.Fprintln(os.Stderr, errLine(err.Error()))
				return 1
			}
			fmt.Println(okLine(fmt.Sprintf("removed broken %s from %s  %s",
				bold(n), blue(r.Label), dim(tildePath(e.Path)))))
		}
	}
	if !found {
		fmt.Println("no broken links")
	}
	return 0
}
