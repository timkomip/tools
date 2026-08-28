package main

import (
	"reflect"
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
