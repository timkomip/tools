package main

import (
	"os"
	"path/filepath"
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
	}{
		{
			name:      "no flags",
			argv:      []string{"eng/123"},
			wantRest:  []string{"eng/123"},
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
			argv:       []string{"list", "--config", "/tmp/c.toml", "-f"},
			wantConfig: "/tmp/c.toml",
			wantRest:   []string{"list", "-f"},
			wantColor:  true,
		},
		{
			name:       "config with an equals sign",
			argv:       []string{"--config=/tmp/c.toml"},
			wantConfig: "/tmp/c.toml",
			wantColor:  true,
		},
		{
			name:      "color flag anywhere",
			argv:      []string{"relay", "--no-color", "eng/1"},
			wantRest:  []string{"relay", "eng/1"},
			wantColor: false,
		},
		{
			name:      "short color flag",
			argv:      []string{"-n", "eng/1"},
			wantRest:  []string{"eng/1"},
			wantColor: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			useColor = true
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
		})
	}
	useColor = false
}

func TestTakeGlobalFlagsNeedsAPath(t *testing.T) {
	if _, _, err := takeGlobalFlags([]string{"list", "--config"}); err == nil {
		t.Fatal("expected an error when --config has no value")
	}
}

func TestRunRejectsABareBranchName(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "relay"))
	t.Chdir(repo)
	writeFile(t, filepath.Join(home, "c.toml"), "worktrees = \"~/wt/{repo}/{slug}\"\n")

	os.Args = []string{"worktree", "eng/123", "--config=" + filepath.Join(home, "c.toml")}
	rc := quiet(t, func() int { return capturedRC(t, run) })
	if rc == 0 {
		t.Error("a bare branch name should now be an unknown command")
	}
}

func TestRunDispatch(t *testing.T) {
	home := testHome(t)
	repo := initRepo(t, filepath.Join(home, "code", "relay"))
	t.Chdir(repo)
	writeFile(t, filepath.Join(home, "c.toml"), "worktrees = \"~/wt/{repo}/{slug}\"\n")
	cfgArg := "--config=" + filepath.Join(home, "c.toml")

	tests := []struct {
		name string
		argv []string
		want string
	}{
		{"bare command lists", []string{cfgArg}, "1 worktree"},
		{"explicit list", []string{"list", cfgArg}, "1 worktree"},
		{"list alias", []string{"ls", cfgArg}, "1 worktree"},
		{"bare list flag", []string{"-l", cfgArg}, "1 worktree"},
		{"config", []string{"config", cfgArg}, "HERE"},
		{"help", []string{"--help"}, "Usage:"},
		{"help after a command", []string{"add", "--help"}, "Usage:"},
		{"add", []string{"add", "--no-fetch", "eng/1", cfgArg}, "cd "},
		{"remove", []string{"remove", "eng/1", cfgArg}, "removed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			os.Args = append([]string{"worktree"}, tc.argv...)
			out := capture(t, func() {
				if rc := run(); rc != 0 {
					t.Fatalf("exit %d", rc)
				}
			})
			if !strings.Contains(out, tc.want) {
				t.Errorf("output is missing %q:\n%s", tc.want, out)
			}
		})
	}
}
