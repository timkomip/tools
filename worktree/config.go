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
	// Where worktrees go when nothing else applies: a worktrees/ dir beside the
	// checkout. Relative templates resolve from the repo root.
	defaultWorktrees = "../worktrees/{repo}/{slug}"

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

	// maxGlobDepth bounds how far a ** descends, so a stray pattern cannot crawl
	// the whole disk.
	maxGlobDepth = 8
)

// templateVars are the placeholders a worktrees template may use.
var templateVars = []string{"repo", "branch", "slug", "repo_root", "parent"}

// Overrides are the settings a [[repos]] or [[rules]] block may replace. An
// unset key falls through to the layer below.
type Overrides struct {
	Worktrees string
	Base      string
	Copy      []string
	Fetch     *bool
}

// RepoEntry is one [[repos]] block: the registry of names `worktree add <repo>
// <branch>` accepts, plus any settings that repo wants for itself.
//
// Location is either an exact path — one repo, named by Name or by the
// directory — or a glob, which registers every repo it matches under its own
// directory name.
type RepoEntry struct {
	Name     string
	Location string
	Overrides
}

// Glob reports whether this entry stands for a directory of repos.
func (r RepoEntry) Glob() bool { return hasGlobMeta(r.Location) }

// Matches reports whether a main checkout is the repo this entry describes. An
// exact location has to be that very directory; a glob matches segment by
// segment, so ".../repos/*" covers the repos and not what is inside them.
func (r RepoEntry) Matches(root string) bool {
	if r.Glob() {
		return matchPath(r.Location, root)
	}
	return realPath(expandPath(r.Location)) == realPath(root)
}

// Settings is what actually applies to one repo: the globals, with the repo's
// own [[repos]] block layered on top.
type Settings struct {
	Worktrees string
	Base      string
	Copy      []string
	Fetch     bool
	Repo      string // location of the [[repos]] block that applied, if any
}

// Config is the resolved configuration.
type Config struct {
	Worktrees string
	Base      string
	Copy      []string
	Fetch     bool
	Repos     []RepoEntry
	Source    string // where this came from, for `worktree config`
}

// For layers the repo's own block over the globals. A repo no block covers gets
// the globals as they are.
func (c *Config) For(repoRoot string) Settings {
	s := Settings{Worktrees: c.Worktrees, Base: c.Base, Copy: c.Copy, Fetch: c.Fetch}
	if e := c.RepoAt(repoRoot); e != nil {
		s.Repo = e.Location
		s.apply(e.Overrides)
	}
	return s
}

func (s *Settings) apply(o Overrides) {
	if o.Worktrees != "" {
		s.Worktrees = o.Worktrees
	}
	if o.Base != "" {
		s.Base = o.Base
	}
	if o.Copy != nil {
		s.Copy = o.Copy
	}
	if o.Fetch != nil {
		s.Fetch = *o.Fetch
	}
}

// RepoAt finds the [[repos]] block describing a checkout. Exact locations are
// tried before globs, so a block written for one repo beats the block that
// covers its whole directory.
func (c *Config) RepoAt(root string) *RepoEntry {
	for _, glob := range []bool{false, true} {
		for i := range c.Repos {
			if c.Repos[i].Glob() == glob && c.Repos[i].Matches(root) {
				return &c.Repos[i]
			}
		}
	}
	return nil
}

// RepoNamed resolves a name typed on the command line. Nothing outside the
// config is consulted: an explicit block wins, then the directory name of an
// exact location, then the directories a glob location expands to.
func (c *Config) RepoNamed(name string) (*RepoEntry, string, bool) {
	for i := range c.Repos {
		if c.Repos[i].Name == name && isGitRepo(expandPath(c.Repos[i].Location)) {
			return &c.Repos[i], expandPath(c.Repos[i].Location), true
		}
	}
	for i := range c.Repos {
		e := &c.Repos[i]
		if e.Glob() || e.Name != "" {
			continue
		}
		path := expandPath(e.Location)
		if filepath.Base(path) == name && isGitRepo(path) {
			return e, path, true
		}
	}
	for i := range c.Repos {
		e := &c.Repos[i]
		if !e.Glob() {
			continue
		}
		for _, path := range expandGlobDirs(e.Location) {
			if filepath.Base(path) == name && isGitRepo(path) {
				return e, path, true
			}
		}
	}
	return nil, "", false
}

// RepoNames lists every name the config accepts, for the "no such repo" hint.
func (c *Config) RepoNames() []string {
	seen := map[string]bool{}
	var names []string
	add := func(n string) {
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	for _, e := range c.Repos {
		if e.Glob() {
			for _, path := range expandGlobDirs(e.Location) {
				if isGitRepo(path) {
					add(filepath.Base(path))
				}
			}
			continue
		}
		path := expandPath(e.Location)
		if !isGitRepo(path) {
			continue
		}
		if e.Name != "" {
			add(e.Name)
		} else {
			add(filepath.Base(path))
		}
	}
	sort.Strings(names)
	return names
}

func (c *Config) fromDefaults() bool { return strings.HasPrefix(c.Source, "built-in") }

func defaultConfig() *Config {
	return &Config{
		Worktrees: defaultWorktrees,
		Base:      defaultBase,
		Copy:      defaultCopy,
		Fetch:     defaultFetch,
		Source:    "built-in defaults (no config file)",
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

// matchPath reports whether a glob location covers a repo path. It matches
// segment by segment, where * stays inside one segment and ** spans any number,
// so ".../repos/*" covers the repos and not what is inside them. A relative
// pattern may match any tail of the path, so "example-org/repos/*" works without
// spelling out the home dir.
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

// expandGlobDirs lists the directories a glob location matches. Only what the
// pattern names is read: this is the one place the tool touches the filesystem
// looking for repos, and the config decides where it looks.
func expandGlobDirs(pattern string) []string {
	pat := filepath.Clean(expandPath(pattern))
	segs := strings.Split(pat, string(os.PathSeparator))
	start := string(os.PathSeparator)
	if segs[0] == "" {
		segs = segs[1:]
	} else {
		start = "" // no leading separator: a relative pattern we could not absolutize
	}
	found := map[string]bool{}
	walkGlob(start, segs, 0, found)
	if len(found) == 0 {
		return nil
	}

	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// walkGlob matches one pattern segment at a time. Only ** recursion counts
// against the depth budget: every other segment is bounded by the pattern.
func walkGlob(dir string, segs []string, depth int, found map[string]bool) {
	if len(segs) == 0 {
		if isDir(dir) {
			found[dir] = true
		}
		return
	}
	seg, rest := segs[0], segs[1:]
	switch {
	case seg == "**":
		walkGlob(dir, rest, depth, found) // ** also matches nothing
		if depth >= maxGlobDepth {
			return
		}
		for _, name := range subdirs(dir) {
			walkGlob(filepath.Join(dir, name), segs, depth+1, found)
		}
	case !hasGlobMeta(seg):
		walkGlob(filepath.Join(dir, seg), rest, depth, found)
	default:
		for _, name := range subdirs(dir) {
			if ok, err := filepath.Match(seg, name); err == nil && ok {
				walkGlob(filepath.Join(dir, name), rest, depth, found)
			}
		}
	}
}

// subdirs lists a directory's subdirectories, skipping dotfiles — no config
// points a glob at ~/.cache, and skipping them keeps a ** walk cheap.
func subdirs(dir string) []string {
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if e.IsDir() {
			names = append(names, e.Name())
			continue
		}
		// A symlinked repo dir is still a repo dir.
		if e.Type()&os.ModeSymlink != 0 && isDir(filepath.Join(dir, e.Name())) {
			names = append(names, e.Name())
		}
	}
	return names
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

type tomlOverrides struct {
	Worktrees string   `toml:"worktrees"`
	Base      string   `toml:"base"`
	Copy      []string `toml:"copy"`
	Fetch     *bool    `toml:"fetch"`
}

func (o tomlOverrides) overrides() Overrides {
	return Overrides{Worktrees: o.Worktrees, Base: o.Base, Copy: o.Copy, Fetch: o.Fetch}
}

type tomlRepo struct {
	Name     string `toml:"name"`
	Location string `toml:"location"`
	tomlOverrides
}

type tomlFile struct {
	Worktrees string     `toml:"worktrees"`
	Base      string     `toml:"base"`
	Copy      []string   `toml:"copy"`
	Fetch     *bool      `toml:"fetch"`
	Repos     []tomlRepo `toml:"repos"`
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
		return nil, fmt.Errorf("%s: unknown key(s): %s%s", where,
			strings.Join(keys, ", "), renameHint(keys))
	}

	cfg := defaultConfig()
	cfg.Source = where
	if f.Worktrees != "" {
		cfg.Worktrees = f.Worktrees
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

	if err := checkTemplate(where, "worktrees", cfg.Worktrees); err != nil {
		return nil, err
	}

	seen := map[string]string{} // name -> location, for the duplicate check
	for i, r := range f.Repos {
		if strings.TrimSpace(r.Location) == "" {
			return nil, fmt.Errorf("%s: [[repos]] #%d needs a location", where, i+1)
		}
		if r.Name != "" && hasGlobMeta(r.Location) {
			return nil, fmt.Errorf("%s: [[repos]] %q: a glob location matches many repos, "+
				"so it cannot have one name — drop name, or point location at one repo",
				where, r.Name)
		}
		name := r.Name
		if name == "" && !hasGlobMeta(r.Location) {
			name = filepath.Base(expandPath(r.Location))
		}
		if name != "" {
			if prev, dup := seen[name]; dup {
				return nil, fmt.Errorf("%s: two [[repos]] blocks are both named %q (%s and %s)",
					where, name, prev, r.Location)
			}
			seen[name] = r.Location
		}
		label := fmt.Sprintf("repos %q worktrees", r.Location)
		if err := checkTemplate(where, label, r.Worktrees); err != nil {
			return nil, err
		}
		cfg.Repos = append(cfg.Repos, RepoEntry{
			Name: r.Name, Location: r.Location, Overrides: r.overrides(),
		})
	}

	return cfg, nil
}

// renameHint names the keys this config format used to have, since an old file
// otherwise fails with nothing but "unknown key".
func renameHint(keys []string) string {
	var hints []string
	for _, k := range keys {
		switch {
		case k == "dir" || strings.HasSuffix(k, ".dir"):
			hints = append(hints, "dir is now worktrees")
		case k == "search":
			hints = append(hints, "search is now a [[repos]] block with a glob location")
		case k == "rule" || strings.HasPrefix(k, "rule.") ||
			k == "rules" || strings.HasPrefix(k, "rules."):
			hints = append(hints, "[[rule]] is now [[repos]], with a location instead of a match")
		}
	}
	if len(hints) == 0 {
		return ""
	}
	sort.Strings(hints)
	return "\n       " + strings.Join(dedupe(hints), "\n       ")
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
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
