package main

import (
	"io"
	"os"
	"os/exec"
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
// every test gets an isolated view of the world — git's included.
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
	t.Setenv("COLUMNS", "100")
	return dir
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}

// sh executes a command in dir and fails the test if it errors.
func sh(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v in %s: %v\n%s", name, args, dir, err, out)
	}
	return string(out)
}

// initRepo makes a repo with one commit on main. Identity and signing are set
// locally so the test never depends on the machine's git config.
func initRepo(t *testing.T, path string) string {
	t.Helper()
	requireGit(t)
	mkDir(t, path)
	sh(t, path, "git", "init", "--quiet", "-b", "main")
	sh(t, path, "git", "config", "user.email", "test@example.com")
	sh(t, path, "git", "config", "user.name", "Test")
	sh(t, path, "git", "config", "commit.gpgsign", "false")
	writeFile(t, filepath.Join(path, "README.md"), "hello\n")
	sh(t, path, "git", "add", "-A")
	sh(t, path, "git", "commit", "--quiet", "-m", "init")
	return path
}

// cloneRepo clones src to dst, which gives dst a real origin and origin/HEAD.
func cloneRepo(t *testing.T, src, dst string) string {
	t.Helper()
	requireGit(t)
	mkDir(t, filepath.Dir(dst))
	sh(t, filepath.Dir(dst), "git", "clone", "--quiet", src, filepath.Base(dst))
	sh(t, dst, "git", "config", "user.email", "test@example.com")
	sh(t, dst, "git", "config", "user.name", "Test")
	sh(t, dst, "git", "config", "commit.gpgsign", "false")
	return dst
}

// commitOn creates a branch in a repo and returns to the previous one.
func commitOn(t *testing.T, repo, branch string) {
	t.Helper()
	prev := gitOut(t, repo, "rev-parse", "--abbrev-ref", "HEAD")
	sh(t, repo, "git", "checkout", "--quiet", "-b", branch)
	writeFile(t, filepath.Join(repo, branch+".txt"), "x\n")
	sh(t, repo, "git", "add", "-A")
	sh(t, repo, "git", "commit", "--quiet", "-m", branch)
	sh(t, repo, "git", "checkout", "--quiet", prev)
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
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

// quiet runs fn with stderr swallowed, for the error paths.
func quiet(t *testing.T, fn func() int) int {
	t.Helper()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devnull.Close()
	old := os.Stderr
	os.Stderr = devnull
	defer func() { os.Stderr = old }()
	return fn()
}

func rmFile(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
