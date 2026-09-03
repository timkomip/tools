package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Repo is a main checkout plus the settings that apply to it.
type Repo struct {
	Name     string // what {repo} expands to: the configured name, or the dir name
	Root     string // absolute path of the main checkout
	Settings Settings
}

// ResolveRepo finds the main checkout: from the arg if there is one, otherwise
// from the current directory. Being inside a linked worktree is fine — git
// points back at the main checkout either way.
func ResolveRepo(cfg *Config, arg string) (*Repo, error) {
	if arg == "" {
		root, err := repoFromCwd()
		if err != nil {
			return nil, err
		}
		return newRepo(cfg, realPath(root), ""), nil
	}
	if looksLikePath(arg) {
		root, err := repoFromPath(arg)
		if err != nil {
			return nil, err
		}
		return newRepo(cfg, realPath(root), ""), nil
	}
	entry, root, ok := cfg.RepoNamed(arg)
	if !ok {
		return nil, fmt.Errorf("no such repo: %s", arg)
	}
	return newRepo(cfg, realPath(root), entry.Name), nil
}

// newRepo pairs a checkout with its settings. The name is the one the config
// gave it, falling back to the directory it lives in.
func newRepo(cfg *Config, root, name string) *Repo {
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(root), ".git")
		if e := cfg.RepoAt(root); e != nil && e.Name != "" {
			name = e.Name
		}
	}
	return &Repo{Name: name, Root: root, Settings: cfg.For(root)}
}

func repoFromCwd() (string, error) {
	common, err := git(".", "rev-parse", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("not inside a git repository")
	}
	if !filepath.IsAbs(common) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		common = filepath.Join(cwd, common)
	}
	common = realPath(common)
	// A bare repo is its own root; otherwise the checkout is the .git dir's parent.
	if bare, _ := git(".", "rev-parse", "--is-bare-repository"); bare == "true" {
		return common, nil
	}
	return filepath.Dir(common), nil
}

// looksLikePath separates "worktree add ../other-repo foo" from a repo name,
// which is only ever looked up in the config.
func looksLikePath(arg string) bool {
	return strings.ContainsRune(arg, os.PathSeparator) || arg == "." || arg == ".." ||
		strings.HasPrefix(arg, "~")
}

// repoFromPath takes the user at their word: an explicit path is not a lookup,
// so it does not have to be a configured repo.
func repoFromPath(arg string) (string, error) {
	path := expandPath(arg)
	if !isDir(path) {
		return "", fmt.Errorf("no such directory: %s", tildePath(path))
	}
	if !isGitRepo(path) {
		return "", fmt.Errorf("not a git repository: %s", tildePath(path))
	}
	return path, nil
}

// DestFor expands the worktrees template for one branch. A relative template resolves
// from the repo root, so "../worktrees/{repo}/{slug}" lands beside the checkout.
func DestFor(s Settings, repo *Repo, branch string) (string, error) {
	tmpl := s.Worktrees
	if tmpl == "" {
		tmpl = defaultWorktrees
	}
	dir, err := expandTemplate(tmpl, map[string]string{
		"repo":      repo.Name,
		"branch":    branch,
		"slug":      slugify(branch),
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

// ---------------------------------------------------------------------------
// small filesystem helpers
// ---------------------------------------------------------------------------

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isGitRepo(p string) bool {
	if !isDir(p) {
		return false
	}
	return gitOK(p, "rev-parse", "--git-dir")
}

// lexists reports whether a path exists, symlinks included.
func lexists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// realPath resolves symlinks, falling back to the cleaned path when it does not
// exist yet.
func realPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}

// copyPath copies a file, symlink or directory tree.
func copyPath(src, dst string) error {
	fi, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		os.Remove(dst)
		return os.Symlink(target, dst)
	case fi.IsDir():
		if err := os.MkdirAll(dst, fi.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	default:
		data, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, fi.Mode().Perm())
	}
}
