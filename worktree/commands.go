package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DoInit writes a starter config file, seeded from the current repo when there
// is one so the example rule is about somewhere real.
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
		return fail(fmt.Sprintf("unknown argument %q", rest[0]), "usage: worktree init [--force]")
	}

	path := defaultConfigPath()
	if explicit != "" {
		path = expandPath(explicit)
	}
	if lexists(path) && !force {
		return fail(tildePath(path)+" already exists", "pass --force to overwrite")
	}

	// The parent of the current checkout is the most likely place to scope a rule.
	sample := "~/code/some-org/repos"
	if root, err := repoFromCwd(); err == nil {
		sample = tildePath(filepath.Dir(realPath(root)))
	}

	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fail(err.Error())
		}
	}
	if err := os.WriteFile(path, []byte(renderConfig(sample)), 0o644); err != nil {
		return fail(err.Error())
	}

	fmt.Println(okLine("wrote " + tildePath(path)))
	fmt.Println(dim("  edit it to add rules, then check the result: worktree config"))
	return 0
}

// renderConfig writes the TOML by hand so the file keeps its comments.
func renderConfig(sample string) string {
	var b strings.Builder
	b.WriteString("# worktree config — see the README for every key.\n")
	b.WriteString("# These globals apply to any repo no [[rule]] matches.\n\n")
	fmt.Fprintf(&b, "# Where worktrees go. Placeholders: {repo} {branch} {slug} {repo_root} {parent}\n")
	fmt.Fprintf(&b, "# A relative path resolves from the repo root.\n")
	fmt.Fprintf(&b, "dir   = %q\n", defaultDir)
	fmt.Fprintf(&b, "base  = %q   # base ref for a new branch; origin/HEAD = origin's default\n", defaultBase)
	fmt.Fprintf(&b, "copy  = []            # local-only files copied into each new worktree\n")
	fmt.Fprintf(&b, "fetch = %v          # fetch origin before creating\n\n", defaultFetch)
	b.WriteString("# Dirs scanned so `worktree <repo> <branch>` works from anywhere.\n")
	fmt.Fprintf(&b, "search = [%q]\n\n", sample)
	b.WriteString("# Per-location overrides. The first rule whose match hits the repo path wins;\n")
	b.WriteString("# keys it leaves out fall back to the globals above.\n")
	b.WriteString("# [[rule]]\n")
	fmt.Fprintf(&b, "# match = %q\n", sample+"/*")
	fmt.Fprintf(&b, "# dir   = %q\n", filepath.Dir(sample)+"/worktrees/{repo}/{slug}")
	b.WriteString("# copy  = [\"mise.toml\"]\n")
	return b.String()
}

// DoConfig shows what the tool resolved, and what it means for the repo you are
// standing in.
func DoConfig(cfg *Config) int {
	fmt.Println()
	fmt.Println(bold("CONFIG") + dim("   "+cfg.Source))
	fmt.Println()
	fmt.Printf("  %s %s\n", blue(ljust("dir", 7)), cfg.Dir)
	fmt.Printf("  %s %s\n", blue(ljust("base", 7)), cfg.Base)
	fmt.Printf("  %s %s\n", blue(ljust("copy", 7)), listOrNone(cfg.Copy))
	fmt.Printf("  %s %v\n", blue(ljust("fetch", 7)), cfg.Fetch)

	if len(cfg.Search) > 0 {
		fmt.Println()
		fmt.Println(blue("  search"))
		for _, d := range cfg.Search {
			note := ""
			if !isDir(expandPath(d)) {
				note = red("  missing")
			}
			fmt.Printf("    %s%s\n", tildePath(expandPath(d)), note)
		}
	}

	if len(cfg.Rules) > 0 {
		fmt.Println()
		fmt.Println(blue("  rules") + dim("   (first match wins)"))
		for _, r := range cfg.Rules {
			fmt.Printf("    %s\n", bold(r.Match))
			for _, kv := range [][2]string{
				{"dir", r.Dir},
				{"base", r.Base},
				{"copy", strings.Join(r.Copy, " ")},
				{"fetch", boolOrEmpty(r.Fetch)},
			} {
				if kv[1] != "" {
					fmt.Printf("      %s %s\n", dim(ljust(kv[0], 6)), kv[1])
				}
			}
		}
	}

	if cfg.fromDefaults() {
		fmt.Println()
		fmt.Println(dim("  write a config file:  worktree init  ->  " + tildePath(defaultConfigPath())))
	}

	printHere(cfg)
	fmt.Println()
	return 0
}

// printHere resolves the current directory against the config, which is the
// question you actually have when you run `worktree config`.
func printHere(cfg *Config) {
	repo, err := ResolveRepo(cfg, "")
	if err != nil {
		fmt.Println()
		fmt.Println(dim("  not inside a git repository — cd into one to see what applies"))
		return
	}
	s := repo.Settings
	fmt.Println()
	fmt.Println(bold("HERE") + dim("   "+tildePath(repo.Root)))
	fmt.Println()
	rule := dim("(globals)")
	if s.Rule != "" {
		rule = s.Rule
	}
	fmt.Printf("  %s %s\n", blue(ljust("rule", 7)), rule)
	if dest, err := destPreview(s, repo); err == nil {
		fmt.Printf("  %s %s\n", blue(ljust("dest", 7)), tildePath(dest))
	}
	fmt.Printf("  %s %s\n", blue(ljust("base", 7)), s.Base)
	fmt.Printf("  %s %s\n", blue(ljust("copy", 7)), listOrNone(s.Copy))
}

// destPreview expands everything the branch does not decide, so the placeholders
// left in the path are exactly the ones a real branch fills in.
func destPreview(s Settings, repo *Repo) (string, error) {
	dir, err := expandTemplate(s.Dir, map[string]string{
		"repo":      repo.Name,
		"branch":    "{branch}",
		"slug":      "{slug}",
		"repo_root": repo.Root,
		"parent":    filepath.Dir(repo.Root),
	})
	if err != nil {
		return "", err
	}
	dir = expandTilde(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repo.Root, dir)
	}
	return filepath.Clean(dir), nil
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return dim("(none)")
	}
	return strings.Join(items, " ")
}

func boolOrEmpty(b *bool) string {
	if b == nil {
		return ""
	}
	return fmt.Sprintf("%v", *b)
}
