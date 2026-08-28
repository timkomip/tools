package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Repo is a main checkout plus the settings that apply to it.
type Repo struct {
	Name     string // directory name of the main checkout
	Root     string // absolute path of the main checkout
	Settings Settings
}

// ResolveRepo finds the main checkout: from the arg if there is one, otherwise
// from the current directory. Being inside a linked worktree is fine — git
// points back at the main checkout either way.
func ResolveRepo(cfg *Config, arg string) (*Repo, error) {
	var root string
	var err error
	if arg == "" {
		root, err = repoFromCwd()
	} else {
		root, err = repoFromArg(cfg, arg)
	}
	if err != nil {
		return nil, err
	}
	root = realPath(root)
	name := strings.TrimSuffix(filepath.Base(root), ".git")
	return &Repo{Name: name, Root: root, Settings: cfg.For(root)}, nil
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

// repoFromArg accepts a path, or a repo name to look up in the search dirs.
func repoFromArg(cfg *Config, arg string) (string, error) {
	if strings.ContainsRune(arg, os.PathSeparator) || arg == "." || arg == ".." ||
		strings.HasPrefix(arg, "~") {
		path := expandPath(arg)
		if !isDir(path) {
			return "", fmt.Errorf("no such directory: %s", tildePath(path))
		}
		if !isGitRepo(path) {
			return "", fmt.Errorf("not a git repository: %s", tildePath(path))
		}
		return path, nil
	}

	for _, dir := range cfg.Search {
		path := filepath.Join(expandPath(dir), arg)
		if isGitRepo(path) {
			return path, nil
		}
	}
	return "", fmt.Errorf("no such repo: %s", arg)
}

// knownRepos lists what the search dirs hold, for the "no such repo" hint.
func knownRepos(cfg *Config) []string {
	seen := map[string]bool{}
	var names []string
	for _, dir := range cfg.Search {
		entries, err := os.ReadDir(expandPath(dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			path := filepath.Join(expandPath(dir), e.Name())
			if !isGitRepo(path) || seen[e.Name()] {
				continue
			}
			seen[e.Name()] = true
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// DestFor expands the dir template for one branch. A relative template resolves
// from the repo root, so "../worktrees/{repo}/{slug}" lands beside the checkout.
func DestFor(s Settings, repo *Repo, branch string) (string, error) {
	tmpl := s.Dir
	if tmpl == "" {
		tmpl = defaultDir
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
