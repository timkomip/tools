# worktree

`git worktree add` with the bookkeeping already decided: where the worktree goes, what it
branches from, and which local-only files come along. The location comes from your config, not
the current directory, so running it anywhere puts the worktree where that repo's worktrees live.

```
$ worktree add eng/8400/cache-ttl
Creating new branch eng/8400/cache-ttl from origin/main
✓ eng/8400/cache-ttl  a1b2c3d
  copied mise.toml

cd /Users/you/code/example-org/worktrees/example-api/eng-8400-cache-ttl
```

```
$ worktree list

▌ example-api  3 worktrees  ~/code/example-org
  * main                  a1b2c3d  repos/
    eng/8400-cache-ttl    4d5e6f7  worktrees/
    eng/8123-retry-fix    89abcde  worktrees/
```

## Build and install

Go 1.26 (pinned in `mise.toml`) and nothing else. With [mise](https://mise.jdx.dev) installed,
`mise install` gets the toolchain.

```sh
make                # build ./bin/worktree
make test           # run the tests
make install        # install to ~/bin
make check          # fmt, vet and test
```

`make install` writes to `$WORKTREE_INSTALL_DIR`, which defaults to `~/bin`:

```sh
WORKTREE_INSTALL_DIR=/usr/local/bin make install
```

## Commands

| Command | What it does |
| --- | --- |
| `worktree` | List this repo's worktrees (same as `list`) |
| `worktree add <branch>` | Create a worktree for the repo you are in |
| `worktree add <repo> <branch>` | Same, for a repo named in the config (or a path) |
| `worktree remove <branch>` | Remove a worktree (alias `rm`) |
| `worktree list [-f] [<repo>]` | List a repo's worktrees (alias `ls`) |
| `worktree config` | Show the resolved config and what applies to the repo you are in |
| `worktree init [--force]` | Write a starter config file |

`add` also answers to `create` and `new`.

If the branch exists locally it is checked out; if it only exists on origin you get a local
tracking branch; otherwise a new branch is created from the base ref. Slashes in a branch name
become dashes in the directory name.

Add options are `-b/--base REF` to set the base for a new branch and `--no-fetch` to skip the
fetch. The list option `-f/--full-path` disables path truncation, so long rows may wrap. Global
flags work anywhere on the line: `--config PATH`, `-n/--no-color`, and `-h`.

## Removing

```
$ worktree remove eng/8400/cache-ttl
✓ removed eng/8400/cache-ttl  ~/code/example-org/worktrees/example-api/eng-8400-cache-ttl
```

The argument is a branch name or the worktree's directory name. Removal stops if the worktree
has uncommitted changes — untracked files included — so nothing you have not committed is lost:

```
$ worktree rm eng/8400/cache-ttl
error: eng/8400/cache-ttl has uncommitted changes
       ~/code/example-org/worktrees/example-api/eng-8400-cache-ttl

        M src/cache.go
       ?? notes.md

       commit them, or pass --force to delete them
```

| Flag | What it does |
| --- | --- |
| `-f`, `--force` | Remove even with uncommitted changes |
| `-d` | Also delete the branch; refuses if it is not merged |
| `-D` | Also delete the branch, merged or not |

The branch is left alone unless you ask for `-d`/`-D`. `-d` checks that the branch is merged
into its upstream (or `HEAD`) *before* touching anything, so a refusal leaves the worktree where
it was and `-D` is still there to retry with.

Being inside a linked worktree is fine. Git points back at the main checkout, so every command
behaves the same from anywhere in the repo.

## Configuration

The config file is TOML. The first of these that exists wins:

1. `--config PATH`
2. `$WORKTREE_CONFIG`
3. `$XDG_CONFIG_HOME/worktree/config.toml` (default `~/.config/worktree/config.toml`)
4. Built-in defaults

With options 1 and 2, a missing file is an error. With option 3 it silently falls through to the
defaults, so `worktree` works with no config at all: worktrees land in `../worktrees/<repo>/<slug>`,
beside the checkout.

```toml
worktrees = "../worktrees/{repo}/{slug}"
base      = "origin/HEAD"
copy      = []
fetch     = true

[[repos]]
location  = "~/code/example-org/repos/*"
worktrees = "~/code/example-org/worktrees/{repo}/{slug}"
copy      = ["mise.toml"]

[[repos]]
name      = "relay"
location  = "~/code/example-org/repos/fluent-relay"
copy      = ["mise.toml", ".env.local"]
```

| Key | Meaning |
| --- | --- |
| `worktrees` | Where worktrees go. A relative path resolves from the repo root. `~` and `$VARS` are expanded. |
| `base` | Base ref for a new branch. `origin/HEAD` means whatever origin calls its default branch, worked out per repo (falling back to `origin/main`, `origin/master`, `main`, `master`). |
| `copy` | Local-only files copied from the main checkout into a new worktree. Missing ones are skipped. |
| `fetch` | Fetch origin before creating. Skipped anyway when the repo has no `origin`. |
| `[[repos]]` | The repos you can name on the command line, and what each one wants. Described below. |

The top-level keys are the globals. A `[[repos]]` block overrides them for one repo, or for a
directory of them.

### Repos

`[[repos]]` does two jobs: it decides which names `worktree add <repo> <branch>` accepts, and it
holds any settings that repo wants for itself.

```toml
# every repo in the dir, each named after its own directory
[[repos]]
location  = "~/code/example-org/repos/*"
worktrees = "~/code/example-org/worktrees/{repo}/{slug}"

# one repo, under a shorter name
[[repos]]
name      = "relay"
location  = "~/code/example-org/repos/fluent-relay"
```

| Key | Meaning |
| --- | --- |
| `location` | Required. An exact path — one repo — or a glob covering a directory of them. |
| `name` | What to call that one repo. Without it the directory name is the name. A glob location cannot take a name; each repo it finds is named after its own directory. |
| `worktrees`, `base`, `copy`, `fetch` | The same keys as the globals, for the repos this block covers. |

`location` globs match segment by segment: `*` stays inside one segment, `**` spans any number,
and a relative pattern matches any tail of the path, so `example-org/repos/*` works without
spelling out your home directory. `~/code/example-org/repos/*` therefore covers the repos in that
directory and not the directories inside them.

Names come only from here. `worktree add fluent-relay eng/8400` works because a block covers it;
a name nothing covers is an error, and the message lists what is configured:

```
$ worktree add invalidreponame eng/8400
error: no such repo: invalidreponame
       configured repos:
         fluent-relay
         ingest-api
         relay
```

A path is not a name and is taken as written, configured or not: `worktree add ../other-repo
eng/8400`.

### Precedence

For one repo, settings are the globals with its `[[repos]]` block layered on top, key by key —
a block that sets only `copy` still takes `worktrees` from the globals. When two blocks cover the
same repo, the one with an exact `location` wins over the one with a glob.

A repo no block covers is not an error. `worktree add <branch>` still works from inside it; it
just gets the globals. Only naming a repo on the command line needs a block.

### Templates

`worktrees` is a template. Placeholders:

| | |
| --- | --- |
| `{repo}` | The repo's name: the block's `name` if it has one, otherwise the directory name |
| `{branch}` | Branch name as typed, slashes and all |
| `{slug}` | Branch with `/` flattened to `-`, which is the usual directory name |
| `{repo_root}` | Absolute path of the main checkout |
| `{parent}` | Directory holding the main checkout |

An unknown placeholder is an error when the config loads, not when you first use it.

`worktree config` prints the blocks, which repos each one currently finds, and — when you are
inside a repo — what applies to it and where a worktree would land.
