package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTakeGlobalFlags(t *testing.T) {
	tests := []struct {
		name       string
		argv       []string
		wantConfig string
		wantRest   []string
		wantColor  bool
		wantHidden bool
	}{
		{
			name:      "no flags",
			argv:      []string{"link", "commit", "claude"},
			wantRest:  []string{"link", "commit", "claude"},
			wantColor: true,
		},
		{
			name:       "config before the command",
			argv:       []string{"--config", "/tmp/c.toml", "list"},
			wantConfig: "/tmp/c.toml",
			wantRest:   []string{"list"},
			wantColor:  true,
		},
		{
			name:       "config after the command",
			argv:       []string{"list", "--config", "/tmp/c.toml", "--unique"},
			wantConfig: "/tmp/c.toml",
			wantRest:   []string{"list", "--unique"},
			wantColor:  true,
		},
		{
			name:       "config with an equals sign",
			argv:       []string{"--config=/tmp/c.toml"},
			wantConfig: "/tmp/c.toml",
			wantColor:  true,
		},
		{
			name:       "color and hidden flags anywhere",
			argv:       []string{"list", "--no-color", "--diffs", "--all"},
			wantRest:   []string{"list", "--diffs"},
			wantColor:  false,
			wantHidden: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			useColor, showHidden = true, false
			gotConfig, gotRest, err := takeGlobalFlags(tc.argv)
			if err != nil {
				t.Fatal(err)
			}
			if gotConfig != tc.wantConfig {
				t.Errorf("config = %q, want %q", gotConfig, tc.wantConfig)
			}
			if !reflect.DeepEqual(gotRest, tc.wantRest) {
				t.Errorf("rest = %v, want %v", gotRest, tc.wantRest)
			}
			if useColor != tc.wantColor {
				t.Errorf("useColor = %v, want %v", useColor, tc.wantColor)
			}
			if showHidden != tc.wantHidden {
				t.Errorf("showHidden = %v, want %v", showHidden, tc.wantHidden)
			}
		})
	}
	useColor, showHidden = false, false
}

func TestTakeGlobalFlagsNeedsAPath(t *testing.T) {
	if _, _, err := takeGlobalFlags([]string{"list", "--config"}); err == nil {
		t.Fatal("expected an error when --config has no value")
	}
}

// runMain runs the whole command line the way main does.
func runMain(t *testing.T, args ...string) (stdout, stderr string, rc int) {
	t.Helper()
	old := os.Args
	defer func() { os.Args = old }()
	os.Args = append([]string{"skill-link"}, args...)
	return captureAll(t, run)
}

func TestUnknownCommand(t *testing.T) {
	testHome(t) // no agent dirs: the typo must be reported before the config is loaded
	stdout, stderr, rc := runMain(t, "lnik", "commit", "claude")
	if rc != 2 || stdout != "" || !strings.Contains(stderr, `unknown command "lnik"`) {
		t.Errorf("rc = %d, stdout = %q, stderr = %q", rc, stdout, stderr)
	}
}

func TestUnknownOption(t *testing.T) {
	home := testHome(t)
	mkDir(t, home+"/.claude")
	_, stderr, rc := runMain(t, "--lnik")
	if rc != 2 || !strings.Contains(stderr, `unknown option "--lnik"`) {
		t.Errorf("rc = %d, stderr = %q", rc, stderr)
	}
}

func TestHelpAnywhere(t *testing.T) {
	testHome(t) // no agent dirs: help must not need a config
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"link", "--help"}, "usage: skill-link link [--force] <skill>... <dest>..."},
		{[]string{"link", "commit", "claude", "-h"}, "usage: skill-link link [--force] <skill>... <dest>..."},
		{[]string{"unlink", "--help"}, "usage: skill-link unlink <skill>... <dest>..."},
		{[]string{"list", "-h"}, "usage: skill-link list"},
		{[]string{"--diff", "--help"}, "usage: skill-link list"},
		{[]string{"init", "--help"}, "usage: skill-link init [--force]"},
		{[]string{"config", "--help"}, "usage: skill-link config"},
		{[]string{"--help"}, "Usage:\n  skill-link "},
		{[]string{"help"}, "Usage:\n  skill-link "},
	}
	for _, tc := range tests {
		stdout, stderr, rc := runMain(t, tc.args...)
		if rc != 0 || stderr != "" || !strings.Contains(stdout, tc.want) {
			t.Errorf("%v: rc = %d, stderr = %q, stdout = %q; want %q on stdout", tc.args, rc, stderr, stdout, tc.want)
		}
	}
}

func TestConfigErrorExitCode(t *testing.T) {
	testHome(t)
	tests := []struct {
		args []string
		want int
	}{
		{[]string{"list"}, 1},
		{[]string{"--diff", "commit"}, 2}, // 1 would mean "different"
		{[]string{"list", "-d", "commit"}, 2},
		{[]string{"--check"}, 2}, // 1 would mean "problems found"
	}
	for _, tc := range tests {
		_, stderr, rc := runMain(t, append([]string{"--config", "/nonexistent.toml"}, tc.args...)...)
		if rc != tc.want || !strings.Contains(stderr, "no such config file") {
			t.Errorf("%v: rc = %d, stderr = %q; want %d", tc.args, rc, stderr, tc.want)
		}
	}
}
