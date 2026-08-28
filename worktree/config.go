package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Defaults. Override them in the config file, not here.
var (
	// Where worktrees go when no rule matches: a worktrees/ dir beside the
	// checkout. Relative templates resolve from the repo root.
	defaultDir = "../worktrees/{repo}/{slug}"

	// Base ref for a brand-new branch. origin/HEAD means "whatever origin calls
	// its default branch", worked out per repo.
	defaultBase = "origin/HEAD"

	// Local-only files copied from the main checkout into a new worktree.
	defaultCopy []string

	defaultFetch = true
)

const (
	configSubdir = "worktree"
	configName   = "config.toml"
	configEnv    = "WORKTREE_CONFIG"
)

// templateVars are the placeholders a dir template may use.
var templateVars = []string{"repo", "branch", "slug", "repo_root", "parent"}

// Rule overrides the globals for repos whose path matches. Unset keys fall
// through to the globals; the first matching rule wins.
type Rule struct {
	Match string
	Dir   string
	Base  string
	Copy  []string
	Fetch *bool
}

// Settings is what actually applies to one repo: the globals with the first
// matching rule layered on top.
type Settings struct {
	Dir   string
	Base  string
	Copy  []string
	Fetch bool
	Rule  string // match pattern of the rule that applied; empty means globals
}

// Config is the resolved configuration.
type Config struct {
	Dir    string
	Base   string
	Copy   []string
	Fetch  bool
	Search []string // dirs scanned so `worktree <repo> <branch>` works anywhere
	Rules  []Rule
	Source string // where this came from, for `worktree config`
}

// For layers the first matching rule over the globals.
func (c *Config) For(repoRoot string) Settings {
	s := Settings{Dir: c.Dir, Base: c.Base, Copy: c.Copy, Fetch: c.Fetch}
	for _, r := range c.Rules {
		if !matchPath(r.Match, repoRoot) {
			continue
		}
		s.Rule = r.Match
		if r.Dir != "" {
			s.Dir = r.Dir
		}
		if r.Base != "" {
			s.Base = r.Base
		}
		if r.Copy != nil {
			s.Copy = r.Copy
		}
		if r.Fetch != nil {
			s.Fetch = *r.Fetch
		}
		break
	}
	return s
}

func (c *Config) fromDefaults() bool { return strings.HasPrefix(c.Source, "built-in") }

func defaultConfig() *Config {
	return &Config{
		Dir:    defaultDir,
		Base:   defaultBase,
		Copy:   defaultCopy,
		Fetch:  defaultFetch,
		Source: "built-in defaults (no config file)",
	}
}

// ---------------------------------------------------------------------------
// paths and templates
// ---------------------------------------------------------------------------

// expandTilde resolves $VARS and a leading ~, leaving relative paths relative.
func expandTilde(p string) string {
	p = os.ExpandEnv(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// expandPath is expandTilde plus absolutization, for paths that must be real.
func expandPath(p string) string {
	p = expandTilde(p)
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return abs
}

// tildePath is expandPath's inverse, for display.
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(os.PathSeparator)) {
		return "~" + p[len(home):]
	}
	return p
}

// slugify turns a branch name into a directory name.
func slugify(branch string) string { return strings.ReplaceAll(branch, "/", "-") }

// expandTemplate substitutes {repo}, {slug} and friends. An unknown placeholder
// is an error rather than a silently empty path component.
func expandTemplate(tmpl string, vars map[string]string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(tmpl); {
		if tmpl[i] != '{' {
			b.WriteByte(tmpl[i])
			i++
			continue
		}
		end := strings.IndexByte(tmpl[i:], '}')
		if end < 0 {
			return "", fmt.Errorf("unclosed { in %q", tmpl)
		}
		name := tmpl[i+1 : i+end]
		val, ok := vars[name]
		if !ok {
			return "", fmt.Errorf("unknown placeholder {%s} in %q — known: {%s}",
				name, tmpl, strings.Join(templateVars, "} {"))
		}
		b.WriteString(val)
		i += end + 1
	}
	return b.String(), nil
}

// hasGlobMeta reports whether a pattern is a glob rather than a plain path.
func hasGlobMeta(p string) bool { return strings.ContainsAny(p, "*?[") }

// matchPath reports whether a rule's pattern covers a repo path.
//
// A pattern with no glob characters matches that directory and everything under
// it. Otherwise it matches segment by segment, where * stays inside one segment
// and ** spans any number. A relative pattern may match any tail of the path, so
// "example-org/repos/*" works without spelling out the home dir.
func matchPath(pattern, path string) bool {
	pat := strings.TrimSpace(expandTilde(pattern))
	if pat == "" || path == "" {
		return false
	}
	if len(pat) > 1 {
		pat = strings.TrimRight(pat, "/")
	}
	segs := strings.Split(pat, "/")
	if !hasGlobMeta(pat) {
		segs = append(segs, "**") // plain path: also match everything under it
	}
	pathSegs := strings.Split(filepath.Clean(path), string(os.PathSeparator))
	if filepath.IsAbs(pat) {
		return matchSegs(segs, pathSegs)
	}
	for i := range pathSegs {
		if matchSegs(segs, pathSegs[i:]) {
			return true
		}
	}
	return false
}

func matchSegs(pat, path []string) bool {
	if len(pat) == 0 {
		return len(path) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(path); i++ {
			if matchSegs(pat[1:], path[i:]) {
				return true
			}
		}
		return false
	}
	if len(path) == 0 {
		return false
	}
	ok, err := filepath.Match(pat[0], path[0])
	if err != nil || !ok {
		return false
	}
	return matchSegs(pat[1:], path[1:])
}

// ---------------------------------------------------------------------------
// where the config lives
// ---------------------------------------------------------------------------

type candidate struct {
	path     string
	required bool // a missing file here is an error, not a fallthrough
}

func configCandidates(explicit string) []candidate {
	if explicit != "" {
		return []candidate{{expandPath(explicit), true}}
	}
	if env := os.Getenv(configEnv); env != "" {
		return []candidate{{expandPath(env), true}}
	}
	var out []candidate
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		out = append(out, candidate{expandPath(filepath.Join(xdg, configSubdir, configName)), false})
	}
	home := expandPath(filepath.Join("~/.config", configSubdir, configName))
	if len(out) == 0 || out[0].path != home {
		out = append(out, candidate{home, false})
	}
	return out
}

func defaultConfigPath() string { return configCandidates("")[0].path }

// ---------------------------------------------------------------------------
// loading
// ---------------------------------------------------------------------------

// LoadConfig walks the candidate list and falls back to the built-in defaults.
func LoadConfig(explicit string) (*Config, error) {
	for _, cand := range configCandidates(explicit) {
		fi, err := os.Stat(cand.path)
		if err == nil && !fi.IsDir() {
			return loadConfigFile(cand.path)
		}
		if cand.required {
			return nil, fmt.Errorf("%s: no such config file", tildePath(cand.path))
		}
	}
	return defaultConfig(), nil
}

func loadConfigFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tildePath(path), err)
	}
	cfg, err := ParseConfig(string(data), path)
	if err != nil {
		return nil, err
	}
	cfg.Source = tildePath(path)
	return cfg, nil
}

type tomlRule struct {
	Match string   `toml:"match"`
	Dir   string   `toml:"dir"`
	Base  string   `toml:"base"`
	Copy  []string `toml:"copy"`
	Fetch *bool    `toml:"fetch"`
}

type tomlFile struct {
	Dir    string     `toml:"dir"`
	Base   string     `toml:"base"`
	Copy   []string   `toml:"copy"`
	Fetch  *bool      `toml:"fetch"`
	Search []string   `toml:"search"`
	Rules  []tomlRule `toml:"rule"`
}

// ParseConfig decodes and validates a config file. path is only used in messages.
func ParseConfig(data, path string) (*Config, error) {
	where := tildePath(path)

	var f tomlFile
	md, err := toml.Decode(data, &f)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", where, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, 0, len(undecoded))
		for _, k := range undecoded {
			keys = append(keys, k.String())
		}
		sort.Strings(keys)
		return nil, fmt.Errorf("%s: unknown key(s): %s", where, strings.Join(keys, ", "))
	}

	cfg := defaultConfig()
	cfg.Source = where
	if f.Dir != "" {
		cfg.Dir = f.Dir
	}
	if f.Base != "" {
		cfg.Base = f.Base
	}
	if f.Copy != nil {
		cfg.Copy = f.Copy
	}
	if f.Fetch != nil {
		cfg.Fetch = *f.Fetch
	}
	cfg.Search = f.Search

	if err := checkTemplate(where, "dir", cfg.Dir); err != nil {
		return nil, err
	}
	for i, r := range f.Rules {
		if strings.TrimSpace(r.Match) == "" {
			return nil, fmt.Errorf("%s: [[rule]] #%d needs a match pattern", where, i+1)
		}
		if err := checkTemplate(where, fmt.Sprintf("rule %q dir", r.Match), r.Dir); err != nil {
			return nil, err
		}
		cfg.Rules = append(cfg.Rules, Rule{
			Match: r.Match, Dir: r.Dir, Base: r.Base, Copy: r.Copy, Fetch: r.Fetch,
		})
	}
	return cfg, nil
}

// checkTemplate catches typo'd placeholders at load time, not on the first use.
func checkTemplate(where, what, tmpl string) error {
	if tmpl == "" {
		return nil
	}
	probe := map[string]string{}
	for _, v := range templateVars {
		probe[v] = "x"
	}
	if _, err := expandTemplate(tmpl, probe); err != nil {
		return fmt.Errorf("%s: %s: %v", where, what, err)
	}
	return nil
}
