// Command skill-link manages agent skills that live in one store and are
// symlinked out to every agent config dir.
package main

import (
	"fmt"
	"os"
	"strings"
)

const usage = `skill-link — manage agent skills that live in one store and are symlinked out.

Real skill directories live in the STORE (by default ~/.agents/skills). Every
other agent config dir gets a symlink into it.

Usage:
  skill-link                              audit report (same as ` + "`list`" + `)
  skill-link list [flags]                 audit report
  skill-link link [--force] <skill>... <dest>...
                                          symlink skill(s) from the store into dest(s);
                                          --force (-f) replaces a link that points
                                          elsewhere, never a real directory
  skill-link unlink <skill>... <dest>...  remove those symlink(s)
  skill-link init [--force]               write a starter config file; --force (-f)
                                          overwrites an existing one
  skill-link config                       show the resolved config and where it came from

` + destHelp + `
` + listFlagsHelp + `
Global flags (accepted anywhere on the line):
  --config PATH       config file to use
  --all               include dot-entries (.system, etc.)
  --no-color

CONFIG
  TOML. The first of these that exists wins:
    1. --config PATH
    2. $SKILL_LINK_CONFIG
    3. $XDG_CONFIG_HOME/skill-link/config.toml, or ~/.config/skill-link/config.toml
       when XDG_CONFIG_HOME is unset or relative (only one of the two is checked)
    4. built-in defaults — ~/.agents, ~/.claude, ~/.codex, whichever exist

    store = "agents"

    [roots]
    agents = "~/.agents/skills"
    claude = "~/.claude/skills"
    codex  = "~/.codex/skills"

    [options]
    ignore_names   = [".DS_Store", ".git", "__pycache__", ".skill-lock.json"]
    config_markers = ["skills", "settings.json", "settings.local.json", "config.toml",
                      "projects", "plugins", "AGENTS.md", "CLAUDE.md"]

  roots   label = path. The key is the column label in the table, and the key
          order is the column order. A path whose last component is not "skills"
          gets "skills" appended, so "~/.claude" and "~/.claude/skills" mean the
          same thing. A relative path starts at the config file's directory, and
          an unset $VAR is an error.
  store   which root holds the real directories — a label, or a path matching one
          of the roots. Defaults to the root labelled "agents", else the first root.
  options optional. ignore_names: skipped when hashing a skill for comparison.
          config_markers: what makes a path look like an agent config dir.

  ` + "`skill-link init`" + ` writes the defaults out as a config file you can edit.
`

const destHelp = `A dest is either a root label from the table (claude, codex, ...) or a path — an
agent config dir (~/.claude) or a skills dir itself (~/.claude/skills). Skills come
first and dests last: the first argument is always a skill, even when a root has the
same name.
`

const listFlagsHelp = `List flags:
  --diffs             only skills whose copies differ
  --unique, -u        only skills that live in a single root
  --diff NAME [A B]   (or -d) unified diff of NAME between two roots; with only A,
                      between the store copy and A. Exits like diff(1): 0 identical,
                      1 different, 2 trouble
  --prune             delete broken symlinks that point into a root. Links in the
                      store, links pointing outside every root or into a missing
                      one, and (without --all) dot-entries are kept and reported
    --dry-run, -n     with --prune: show what would be removed, remove nothing
    --include-store   with --prune: also delete every broken link in the store
  --check             exit 1 if any link is broken or any copies differ, 2 if the
                      config cannot be loaded; goes with the plain report, --diffs
                      or --unique
`

const (
	linkUsage   = "usage: skill-link link [--force] <skill>... <dest>...\n"
	unlinkUsage = "usage: skill-link unlink <skill>... <dest>...\n"
)

// commandHelp is what `skill-link <command> --help` prints.
var commandHelp = map[string]string{
	"list": "usage: skill-link list [flags]\n\nShow the audit report.\n\n" + listFlagsHelp,
	"link": linkUsage + "\nSymlink skills from the store into each dest. --force (-f) replaces a symlink that\n" +
		"points elsewhere, never a real directory.\n\n" + destHelp,
	"unlink": unlinkUsage + "\nRemove those symlinks. Real directories are never touched.\n\n" + destHelp,
	"init":   "usage: skill-link init [--force]\n\nWrite a starter config file. --force (-f) overwrites an existing one.\n",
	"config": "usage: skill-link config\n\nShow the resolved config and where it came from.\n",
}

// printHelp prints one command's help, or the full usage without a known command.
func printHelp(cmd string) {
	if strings.HasPrefix(cmd, "-") && cmd != "-h" && cmd != "--help" {
		cmd = "list" // a bare list flag, as in `skill-link --diff --help`
	}
	if text, ok := commandHelp[cmd]; ok {
		fmt.Print(text)
		return
	}
	fmt.Print(usage)
}

// showHidden includes dot-entries such as .system in the report.
var showHidden bool

// takeGlobalFlags pulls --config/--all/--no-color out of argv wherever they appear.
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
		case a == "--no-color":
			useColor = false
		case a == "--all":
			showHidden = true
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

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}

	if cmd == "help" || contains(args, "-h") || contains(args, "--help") {
		printHelp(cmd)
		return 0
	}

	switch cmd {
	case "init":
		return DoInit(configPath, args[1:])
	case "", "config", "link", "unlink", "list":
	default:
		if !strings.HasPrefix(cmd, "-") {
			fmt.Fprintf(os.Stderr, "unknown command %q; try --help\n", cmd)
			return 2
		}
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if contains(args, "--diff") || contains(args, "-d") || contains(args, "--check") {
			return 2 // 1 already means "different" or "problems found"
		}
		return 1
	}

	switch cmd {
	case "config":
		return DoConfig(cfg)
	case "link":
		return DoLink(cfg, args[1:])
	case "unlink":
		return DoUnlink(cfg, args[1:])
	case "list":
		return DoList(cfg, args[1:])
	}
	return DoList(cfg, args)
}

func main() { os.Exit(run()) }
