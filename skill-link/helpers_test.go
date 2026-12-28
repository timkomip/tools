package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestMain pins the color state so output assertions do not depend on whether
// the test binary is attached to a terminal.
func TestMain(m *testing.M) {
	useColor = false
	os.Exit(m.Run())
}

// testHome points HOME at a fresh temp dir and clears the config env vars, so
// every test gets an isolated view of the world.
func testHome(t *testing.T) string {
	t.Helper()
	// macOS temp dirs live behind a symlink; resolve it so paths compare equal.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv(configEnv, "")
	return dir
}

// mkSkill creates a skill directory with one file in it.
func mkSkill(t *testing.T, skillsDir, name, body string) string {
	t.Helper()
	dir := filepath.Join(skillsDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "SKILL.md"), body)
	return dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mkDir(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// testConfig builds a config over a temp home with the given labels, creating
// each skills dir. The first label is the store.
func testConfig(t *testing.T, home string, labels ...string) *Config {
	t.Helper()
	cfg := &Config{Markers: defaultMarkers, Ignore: defaultIgnore, Source: "test"}
	for _, l := range labels {
		path := filepath.Join(home, "."+l, "skills")
		mkDir(t, path)
		cfg.Roots = append(cfg.Roots, Root{Label: l, Path: path})
	}
	cfg.Store = labels[0]
	return cfg
}

// capture collects everything fn writes to stdout.
func capture(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w

	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()

	fn()
	os.Stdout = old
	w.Close()
	return <-done
}

// captureStderr is capture for stderr.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w

	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()

	fn()
	os.Stderr = old
	w.Close()
	return <-done
}

// captureAll runs fn and returns stdout, stderr and the exit code separately.
func captureAll(t *testing.T, fn func() int) (stdout, stderr string, rc int) {
	t.Helper()
	stderr = captureStderr(t, func() {
		stdout = capture(t, func() { rc = fn() })
	})
	return stdout, stderr, rc
}

func isSymlink(t *testing.T, path string) bool {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}
