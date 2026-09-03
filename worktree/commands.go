package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DoInit writes a starter config file, seeded from the current repo when there
// is one so the example block is about somewhere real.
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

	// The parent of the current checkout is the most likely dir of repos.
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
	fmt.Println(dim("  edit it, then check the result: worktree config"))
	return 0
}

// renderConfig writes the TOML by hand so the file keeps its comments.
func renderConfig(sample string) string {
	var b strings.Builder
	b.WriteString("# worktree config — see the README for every key.\n")
	b.WriteString("# These globals apply to any repo no [[repos]] block covers.\n\n")
	b.WriteString("# Where worktrees go. Placeholders: {repo} {branch} {slug} {repo_root} {parent}\n")
	b.WriteString("# A relative path resolves from the repo root.\n")
	fmt.Fprintf(&b, "worktrees = %q\n", defaultWorktrees)
	fmt.Fprintf(&b, "base      = %q   # base ref for a new branch; origin/HEAD = origin's default\n", defaultBase)
	b.WriteString("copy      = []              # local-only files copied into each new worktree\n")
	fmt.Fprintf(&b, "fetch     = %v            # fetch origin before creating\n\n", defaultFetch)
	b.WriteString("# The repos `worktree add <repo> <branch>` accepts. A location with a * covers\n")
	b.WriteString("# every repo in the dir, each named after its own directory. Nothing here means\n")
	b.WriteString("# no name lookup: only `worktree add <branch>` inside a repo, or a path.\n")
	b.WriteString("[[repos]]\n")
	fmt.Fprintf(&b, "location  = %q\n", sample+"/*")
	fmt.Fprintf(&b, "# worktrees = %q\n\n", filepath.Dir(sample)+"/worktrees/{repo}/{slug}")
	b.WriteString("# One repo that wants its own settings. name is optional — without it the repo\n")
	b.WriteString("# is called after its directory.\n")
	b.WriteString("# [[repos]]\n")
	b.WriteString("# name      = \"relay\"\n")
	fmt.Fprintf(&b, "# location  = %q\n", sample+"/fluent-relay")
	b.WriteString("# copy      = [\"mise.toml\", \".env.local\"]\n")
	return b.String()
}

// DoConfig shows what the tool resolved, and what it means for the repo you are
// standing in.
func DoConfig(cfg *Config) int {
	fmt.Println()
	fmt.Println(bold("CONFIG") + dim("   "+cfg.Source))
	fmt.Println()
	fmt.Printf("  %s %s\n", blue(ljust("worktrees", 10)), cfg.Worktrees)
	fmt.Printf("  %s %s\n", blue(ljust("base", 10)), cfg.Base)
	fmt.Printf("  %s %s\n", blue(ljust("copy", 10)), listOrNone(cfg.Copy))
	fmt.Printf("  %s %v\n", blue(ljust("fetch", 10)), cfg.Fetch)

	printRepos(cfg)

	if cfg.fromDefaults() {
		fmt.Println()
		fmt.Println(dim("  write a config file:  worktree init  ->  " + tildePath(defaultConfigPath())))
	}

	printHere(cfg)
	fmt.Println()
	return 0
}

// printRepos shows the registry, and what each block resolves to right now —
// a glob is only worth as much as the directories it actually finds.
func printRepos(cfg *Config) {
	if len(cfg.Repos) == 0 {
		fmt.Println()
		fmt.Println(blue("  repos") + dim("   (none — `worktree add <repo> <branch>` has nothing to look up)"))
		return
	}
	fmt.Println()
	fmt.Println(blue("  repos") + dim("   (names `worktree add <repo> <branch>` accepts)"))
	for _, e := range cfg.Repos {
		label := tildePath(expandPath(e.Location))
		if e.Glob() {
			label = e.Location
		}
		if e.Name != "" {
			label = e.Name + dim("  "+label)
		}
		fmt.Printf("    %s\n", bold(label))
		if e.Glob() {
			names := globNames(e.Location)
			if len(names) == 0 {
				fmt.Printf("      %s %s\n", dim(ljust("matches", 9)), red("no repos found"))
			} else {
				fmt.Printf("      %s %s\n", dim(ljust("matches", 9)), strings.Join(names, " "))
			}
		} else if !isGitRepo(expandPath(e.Location)) {
			fmt.Printf("      %s %s\n", dim(ljust("location", 9)), red("not a git repo"))
		}
		printOverrides(e.Overrides)
	}
}

// globNames is what a glob location registers, for `worktree config`.
func globNames(location string) []string {
	var names []string
	for _, path := range expandGlobDirs(location) {
		if isGitRepo(path) {
			names = append(names, filepath.Base(path))
		}
	}
	return names
}

func printOverrides(o Overrides) {
	for _, kv := range [][2]string{
		{"worktrees", o.Worktrees},
		{"base", o.Base},
		{"copy", strings.Join(o.Copy, " ")},
		{"fetch", boolOrEmpty(o.Fetch)},
	} {
		if kv[1] != "" {
			fmt.Printf("      %s %s\n", dim(ljust(kv[0], 9)), kv[1])
		}
	}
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
	fmt.Printf("  %s %s\n", blue(ljust("repo", 10)), repo.Name+dim("  ("+source(s)+")"))
	if dest, err := destPreview(s, repo); err == nil {
		fmt.Printf("  %s %s\n", blue(ljust("dest", 10)), tildePath(dest))
	}
	fmt.Printf("  %s %s\n", blue(ljust("base", 10)), s.Base)
	fmt.Printf("  %s %s\n", blue(ljust("copy", 10)), listOrNone(s.Copy))
}

// source names where this repo's settings came from.
func source(s Settings) string {
	if s.Repo == "" {
		return "globals"
	}
	return "[[repos]] " + s.Repo
}

// destPreview expands everything the branch does not decide, so the placeholders
// left in the path are exactly the ones a real branch fills in.
func destPreview(s Settings, repo *Repo) (string, error) {
	dir, err := expandTemplate(s.Worktrees, map[string]string{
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
