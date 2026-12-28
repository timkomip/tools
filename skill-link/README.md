# skill-link

Agent skills duplicated across `~/.claude/skills`, `~/.codex/skills`, and so on drift apart.
`skill-link` keeps one real copy of each skill in a **store** and symlinks it into every other
agent config dir, then audits the result.

```
$ skill-link

SKILLS   store: ~/.agents/skills
         config: ~/.config/skill-link/config.toml

  agents       ~/.agents/skills                    17 skills
  claude       ~/.claude/skills                    10 skills
  codex        ~/.codex/skills                      2 skills

               agents  claude  codex
------------------------------------
acli             ●    →agents    -
commit           ●    →agents →agents
eli5             -       ●       -

legend: ● real dir   →root symlink   ✗ broken link   - absent   a/b content group when copies differ
```

## Build and install

Go 1.26 (pinned in `mise.toml`) and nothing else. With [mise](https://mise.jdx.dev) installed,
`mise install` gets the toolchain.

```sh
make                # build ./bin/skill-link
make test           # run the tests
make install        # install to ~/bin
make check          # fmt, vet and test
```

`make install` writes to `$SKILL_LINK_INSTALL_DIR`, which defaults to `~/bin`:

```sh
SKILL_LINK_INSTALL_DIR=/usr/local/bin make install
```

## Commands

| Command | What it does |
| --- | --- |
| `skill-link` | Audit report (same as `list`) |
| `skill-link link <skill>... <dest>...` | Symlink skills from the store into one or more dests |
| `skill-link unlink <skill>... <dest>...` | Remove those symlinks (never touches real directories) |
| `skill-link init [--force]` | Write a starter config file |
| `skill-link config` | Show the resolved config and where it came from |

A `<dest>` is either a root label from the table (`claude`, `codex`, ...) or a path. Paths may
point to an agent config dir (`~/.claude`) or directly to a skills dir (`~/.claude/skills`). If a
config dir has no `skills/` yet, the tool creates it.

List flags are `--diffs` for skills whose copies differ, `--unique` for skills in a single root,
`--diff NAME [A B]` for a unified diff between two roots, and `--prune` to delete broken symlinks.

`--prune` only deletes broken links that point into one of the configured roots, the kind `link`
creates. It keeps and reports the rest:

- Broken links in the store. You put those there yourself, perhaps for a drive that is not mounted.
  `--prune --include-store` deletes them too, wherever they point.
- Links pointing outside every root. Remove them by hand.
- Links into a root that is missing or unreadable right now, since the skills may still exist.
- Dot-entries, unless you pass `--all`.

`--prune --dry-run` (or `-n`) lists what would be removed and removes nothing. If a link cannot be
removed, prune reports it, carries on with the others and exits 1.

Global flags work anywhere on the line. They are `--config PATH`, `--all` to include dot-entries
such as `.system`, and `--no-color`.

## Configuration

The config file is TOML. The first of these that exists wins:

1. `--config PATH`
2. `$SKILL_LINK_CONFIG`
3. `$XDG_CONFIG_HOME/skill-link/config.toml` (default `~/.config/skill-link/config.toml`)
4. Built-in defaults: whichever of `~/.agents`, `~/.claude`, and `~/.codex` exist

With options 1 and 2, a missing file is an error. With option 3 it silently falls through to the
defaults, so `skill-link` works with no config at all.

Have custom config dirs? Run `skill-link init` and edit the file it writes:

```toml
store = "agents"

[roots]
agents      = "~/.agents/skills"
claude      = "~/.claude/skills"
claude-work = "~/.claude-work"
codex       = "~/.codex/skills"

[options]
ignore_names   = [".DS_Store", ".git", "__pycache__", ".skill-lock.json"]
config_markers = ["skills", "settings.json", "config.toml", "AGENTS.md", "CLAUDE.md"]
```

| Key | Meaning |
| --- | --- |
| `roots` | Label → path. The label is the column heading and the name you pass to `link`/`unlink`; key order is column order. A path whose last component is not `skills` gets `skills` appended, so `~/.claude-work` and `~/.claude-work/skills` are the same thing. `~` and `$VARS` are expanded. |
| `store` | Which root holds the real directories; everything else symlinks into it. A label, or a path matching one of the roots. Defaults to the first root. |
| `options.ignore_names` | Skipped when hashing a skill to compare copies. Optional. |
| `options.config_markers` | What makes a path look like an agent config dir, which is what `link` checks before creating a `skills/` dir in it. Optional. |

Missing roots are reported as `missing` in the table rather than being an error, so you can list
every machine's dirs in one shared config.

See `config.example.toml`, or run `skill-link --help`.
