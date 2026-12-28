package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Defaults. Override them in the config file, not here.
var (
	// Agent config dirs used when there is no config file. Fixed list, no globbing.
	defaultRootDirs = []string{"~/.agents", "~/.claude", "~/.codex"}

	// Preferred store label when it is among the roots; otherwise the first root wins.
	defaultStore = "agents"

	// A path is a plausible agent config dir if it contains any of these.
	defaultMarkers = []string{"skills", "settings.json", "settings.local.json", "config.toml",
		"projects", "plugins", "AGENTS.md", "CLAUDE.md"}

	// Files and dirs ignored when hashing a skill for content comparison.
	defaultIgnore = []string{".DS_Store", ".git", "__pycache__", ".skill-lock.json"}
)

const (
	configSubdir = "skill-link"
	configName   = "config.toml"
	configEnv    = "SKILL_LINK_CONFIG"
)

var labelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Root is one agent's skills dir, under the label it shows up as in the table.
type Root struct {
	Label string
	Path  string // absolute path to the skills dir
}

// Config is the resolved configuration: where the roots are, which one is the
// store, and the two comparison knobs.
type Config struct {
	Roots   []Root
	Store   string // label of the root holding the real directories
	Markers []string
	Ignore  []string
	Source  string // where this came from, for `skill-link config`
}

func (c *Config) Labels() []string {
	out := make([]string, len(c.Roots))
	for i, r := range c.Roots {
		out[i] = r.Label
	}
	return out
}

func (c *Config) Root(label string) (Root, bool) {
	for _, r := range c.Roots {
		if r.Label == label {
			return r, true
		}
	}
	return Root{}, false
}

// StoreDir is the skills dir holding the real skill directories.
func (c *Config) StoreDir() string {
	r, ok := c.Root(c.Store)
	if !ok {
		fatalf("store %q is not one of the roots", c.Store)
	}
	return r.Path
}

func (c *Config) IgnoreSet() map[string]bool {
	set := make(map[string]bool, len(c.Ignore))
	for _, n := range c.Ignore {
		set[n] = true
	}
	return set
}

func (c *Config) fromDefaults() bool { return strings.HasPrefix(c.Source, "built-in") }

// ---------------------------------------------------------------------------
// paths
// ---------------------------------------------------------------------------

// expandPath resolves $VARS and a leading ~, then makes the path absolute.
func expandPath(p string) string { return absPath(os.ExpandEnv(p), "") }

// expandConfigPath is expandPath for a path written in a config file: an unset
// $VAR is an error, since it would silently collapse the path, and a relative
// path starts at dir, the config file's directory.
func expandConfigPath(p, dir string) (string, error) {
	unset := ""
	p = os.Expand(p, func(name string) string {
		v, ok := os.LookupEnv(name)
		if !ok && unset == "" {
			unset = name
		}
		return v
	})
	if unset != "" {
		return "", fmt.Errorf("$%s is not set", unset)
	}
	return absPath(p, dir), nil
}

// absPath resolves a leading ~, then makes the path absolute, starting at dir or
// at the current directory when dir is empty.
func absPath(p, dir string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	if dir != "" && !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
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

// skillsDirFor lets a root be written as a config dir or as the skills dir itself.
func skillsDirFor(path string) string {
	if filepath.Base(path) == "skills" {
		return path
	}
	return filepath.Join(path, "skills")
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

// discoverRoots returns the standard agent config dirs that exist.
func discoverRoots() []Root {
	var roots []Root
	for _, raw := range defaultRootDirs {
		path := expandPath(raw)
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
			continue
		}
		label := strings.TrimPrefix(filepath.Base(path), ".")
		roots = append(roots, Root{Label: label, Path: skillsDirFor(path)})
	}
	return roots
}

func storeFor(labels []string) string {
	for _, l := range labels {
		if l == defaultStore {
			return defaultStore
		}
	}
	return labels[0]
}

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

	roots := discoverRoots()
	if len(roots) == 0 {
		return nil, fmt.Errorf("no agent config dirs found (looked for %s)\n"+
			"write a config first: skill-link init", strings.Join(defaultRootDirs, ", "))
	}
	return &Config{
		Roots:   roots,
		Store:   storeFor(labelsOf(roots)),
		Markers: defaultMarkers,
		Ignore:  defaultIgnore,
		Source:  "built-in defaults (no config file)",
	}, nil
}

func labelsOf(roots []Root) []string {
	out := make([]string, len(roots))
	for i, r := range roots {
		out[i] = r.Label
	}
	return out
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

type tomlFile struct {
	Store   string            `toml:"store"`
	Roots   map[string]string `toml:"roots"`
	Options struct {
		IgnoreNames   []string `toml:"ignore_names"`
		ConfigMarkers []string `toml:"config_markers"`
	} `toml:"options"`
}

// ParseConfig decodes and validates a config file. path is used in messages
// and as the base for relative root paths.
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
	if len(f.Roots) == 0 {
		return nil, fmt.Errorf("%s: [roots] must list at least one label = path", where)
	}

	// TOML tables decode into a map, so recover the document order from the
	// metadata: the key order is the column order in the table.
	var roots []Root
	byDir := map[string]string{}
	for _, key := range md.Keys() {
		if len(key) != 2 || key[0] != "roots" {
			continue
		}
		label := key[1]
		raw := f.Roots[label]
		if !labelRe.MatchString(label) {
			return nil, fmt.Errorf("%s: bad root label %q — letters, digits, dot, dash "+
				"and underscore only", where, label)
		}
		if strings.TrimSpace(raw) == "" {
			return nil, fmt.Errorf("%s: roots.%s must be a non-empty path", where, label)
		}
		expanded, err := expandConfigPath(raw, filepath.Dir(path))
		if err != nil {
			return nil, fmt.Errorf("%s: roots.%s: %v", where, label, err)
		}
		dir := skillsDirFor(expanded)
		real := realPath(dir)
		if other, dup := byDir[real]; dup {
			return nil, fmt.Errorf("%s: roots %q and %q are the same directory (%s)",
				where, other, label, tildePath(dir))
		}
		byDir[real] = label
		roots = append(roots, Root{Label: label, Path: dir})
	}

	labels := labelsOf(roots)
	store := storeFor(labels)
	if f.Store != "" {
		store = ""
		for _, l := range labels {
			if l == f.Store {
				store = l
			}
		}
		if store == "" {
			// Not a label — accept a path that names one of the roots.
			expanded, err := expandConfigPath(f.Store, filepath.Dir(path))
			if err != nil {
				return nil, fmt.Errorf("%s: store: %v", where, err)
			}
			store = byDir[realPath(skillsDirFor(expanded))]
		}
		if store == "" {
			return nil, fmt.Errorf("%s: store %q is not one of the roots (%s)",
				where, f.Store, strings.Join(labels, ", "))
		}
	}

	cfg := &Config{Roots: roots, Store: store, Markers: defaultMarkers, Ignore: defaultIgnore}
	if f.Options.ConfigMarkers != nil {
		cfg.Markers = f.Options.ConfigMarkers
	}
	if f.Options.IgnoreNames != nil {
		cfg.Ignore = f.Options.IgnoreNames
	}
	return cfg, nil
}

// realPath resolves symlinks, falling back to the cleaned path when it does not
// exist yet (which is fine: a not-yet-created dir cannot collide with a real one).
func realPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}
