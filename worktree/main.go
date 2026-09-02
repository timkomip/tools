// Command worktree creates git worktrees in a configured location.
package main

import (
	"fmt"
	"os"
	"strings"
)

const usage = `worktree — create git worktrees in a configured location.

Where a worktree lands comes from the config, not the cwd: a global dir template
plus per-location rules. Slashes in a branch name become dashes in the directory.

Usage:
  worktree                              list this repo's worktrees (same as 'list')
  worktree add [options] <branch>       create a worktree for the repo you are in
  worktree add [options] <repo> <branch>  same, for a repo in one of the search dirs
  worktree remove [options] [<repo>] <branch>  remove a worktree
  worktree list [-f] [<repo>]           list a repo's worktrees
  worktree config                       show the resolved config and what applies here
  worktree init [--force]               write a starter config file

Aliases: add/create/new, remove/rm, list/ls.

On add, if the branch exists (locally or on origin) it is checked out; otherwise a
new branch is created from the base ref. A branch already checked out somewhere is
an error, as is a destination that already exists.

Add options:
  -b, --base REF   base ref for a new branch (default: the configured base)
      --no-fetch   skip 'git fetch origin'

Remove options:
  -f, --force      remove even though the worktree has uncommitted changes
  -d               also delete the branch (refuses if it is not merged)
  -D               also delete the branch, merged or not

Remove takes a branch name, or the worktree's directory name. It refuses to throw
away uncommitted work — including untracked files — unless --force.

List options:
  -f, --full-path  show full untruncated paths (may wrap)

Global flags (accepted anywhere on the line):
  --config PATH    config file to use
  -n, --no-color
  -h, --help

CONFIG
  TOML. The first of these that exists wins:
    1. --config PATH
    2. $WORKTREE_CONFIG
    3. $XDG_CONFIG_HOME/worktree/config.toml  (default ~/.config/worktree/config.toml)
    4. built-in defaults

    dir    = "../worktrees/{repo}/{slug}"
    base   = "origin/HEAD"
    copy   = ["mise.toml"]
    fetch  = true
    search = ["~/code/some-org/repos"]

    [[rule]]
    match = "~/code/some-org/repos/*"
    dir   = "~/code/some-org/worktrees/{repo}/{slug}"
    copy  = ["mise.toml"]

  dir     where worktrees go. Placeholders: {repo} {branch} {slug} {repo_root}
          {parent}. A relative path resolves from the repo root.
  base    base ref for a new branch. origin/HEAD means origin's default branch.
  copy    local-only files copied from the main checkout into a new worktree.
  fetch   fetch origin before creating.
  search  dirs scanned (one level) so <repo> works from anywhere.
  rule    per-location overrides. match is a path prefix or glob (* within a
          segment, ** across them); a relative pattern matches any tail of the
          path. First match wins; unset keys fall back to the globals.

  ` + "`worktree init`" + ` writes a starter config you can edit.
`

// takeGlobalFlags pulls --config/--no-color out of argv wherever they appear.
func takeGlobalFlags(argv []string) (configPath string, rest []string, err error) {
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "--config":
			i++
			if i >= len(argv) {
				return "", nil, fmt.Errorf("--config needs a path")
			}
			configPath = argv[i]
		case len(a) > 9 && a[:9] == "--config=":
			configPath = a[9:]
		case a == "-n" || a == "--no-color":
			useColor = false
		default:
			rest = append(rest, a)
		}
	}
	return configPath, rest, nil
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func run() int {
	configPath, args, err := takeGlobalFlags(os.Args[1:])
	if err != nil {
		fatalf("%v", err)
	}

	// -h anywhere wins, so `worktree add --help` explains itself.
	for _, a := range args {
		if a == "-h" || a == "--help" || a == "help" {
			fmt.Print(usage)
			return 0
		}
	}

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}

	switch cmd {
	case "init":
		return DoInit(configPath, args[1:])
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		fatalf("%v", err)
	}

	switch cmd {
	case "":
		return DoList(cfg, nil)
	case "config":
		return DoConfig(cfg)
	case "list", "ls":
		return DoList(cfg, args[1:])
	case "-l", "--list", "-f", "--full-path":
		// `worktree -l` and `worktree -f` keep working as bare list flags.
		return DoList(cfg, args)
	case "add", "create", "new":
		return DoCreate(cfg, args[1:])
	case "remove", "rm", "delete":
		return DoRemove(cfg, args[1:])
	}
	return failUnknownCommand(cmd)
}

// failUnknownCommand points at the subcommand, since a bare branch name used to
// mean "create" and no longer does.
func failUnknownCommand(cmd string) int {
	if strings.HasPrefix(cmd, "-") {
		return fail(fmt.Sprintf("unknown option: %s", cmd), "try: worktree --help")
	}
	return fail(fmt.Sprintf("unknown command: %s", cmd),
		"to create a worktree: worktree add "+cmd,
		"commands: add, remove, list, config, init")
}

func main() { os.Exit(run()) }
