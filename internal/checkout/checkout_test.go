package checkout

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGH makes the test binary stand in for gh: it prints its arguments and folder,
// echoes its stdin to stderr, and fails when the variable says so.
const fakeGH = "GH_KOTLIN_PRS_FAKE_GH"

func TestMain(m *testing.M) {
	mode := os.Getenv(fakeGH)
	if mode == "" {
		os.Exit(m.Run())
	}
	dir, _ := os.Getwd()
	fmt.Printf("%s in %s\n", strings.Join(os.Args[1:], " "), filepath.Base(dir))
	var answer string
	_, _ = fmt.Scanln(&answer)
	_, _ = fmt.Fprintln(os.Stderr, "git says", answer)
	if mode == "fail" {
		os.Exit(1)
	}
}

func TestIsRepo(t *testing.T) {
	for url, want := range map[string]bool{
		"https://github.com/JetBrains/kotlin.git":       true,
		"https://github.com/JetBrains/kotlin":           true,
		"https://github.com/jetbrains/Kotlin/":          true,
		"https://user@github.com/JetBrains/kotlin":      true,
		"git@github.com:JetBrains/kotlin.git":           true,
		"work-alias:JetBrains/kotlin.git":               true,
		"ssh://git@github.com/JetBrains/kotlin.git":     true,
		"ssh://git@ssh.github.com:443/JetBrains/kotlin": true,
		"https://github.com/alice_user/kotlin.git":      false,
		"https://github.com/JetBrains/kotlin-web-site":  false,
		"https://github.com/JetBrains/kotlin/wiki":      false,
		"https://github.com/NotJetBrains/kotlin":        false,
		"kotlin":                                        false,
		"":                                              false,
	} {
		if got := isRepo(url, "JetBrains/kotlin"); got != want {
			t.Errorf("isRepo(%q) = %v, want %v", url, got, want)
		}
	}
}

func TestHasRemote(t *testing.T) {
	const fork = "origin\thttps://github.com/alice_user/kotlin.git (fetch)\norigin\thttps://github.com/alice_user/kotlin.git (push)\n"
	for remotes, want := range map[string]bool{
		"":   false,
		fork: false,
		fork + "upstream\tgit@github.com:JetBrains/kotlin.git (fetch)\nupstream\tno-push (push)\n": true,
		// A partial clone's remote names its filter.
		"gh\thttps://github.com/JetBrains/kotlin.git (fetch) [blob:none]\n": true,
		// Only pushed to: not what it was cloned from.
		"x\thttps://github.com/alice_user/kotlin.git (fetch)\nx\thttps://github.com/JetBrains/kotlin.git (push)\n": false,
	} {
		if got := hasRemote(remotes, "JetBrains/kotlin"); got != want {
			t.Errorf("hasRemote(%q) = %v, want %v", remotes, got, want)
		}
	}
}

// isolateGit keeps git to the repositories of the test: not the user's config, nor a
// repository around the temp dir, nor the one whose commit hook runs the tests.
func isolateGit(t *testing.T, ceiling string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", ceiling)
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_PREFIX"} {
		t.Setenv(name, "") // restores it after the test
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFindClone(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	isolateGit(t, root)
	initRepo := func(name, url string) string {
		t.Helper()
		dir := filepath.Join(root, name)
		for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "gh", url}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("git %q: %v\n%s", args, err, out)
			}
		}
		return dir
	}
	clone := initRepo("my clone", "https://github.com/JetBrains/kotlin.git")
	other := initRepo("other", "https://github.com/alice_user/tool.git")
	sub := filepath.Join(clone, "compiler", "fir")
	plain := filepath.Join(root, "plain")
	for _, dir := range []string{sub, plain} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, from := range []string{clone, sub} {
		if got, err := findClone(context.Background(), from, "JetBrains/kotlin"); err != nil || got != clone {
			t.Errorf("from %s: %q, %v, want %q", from, got, err, clone)
		}
	}
	for from, want := range map[string]string{
		other: "other has no remote for JetBrains/kotlin",
		plain: "not in a clone of JetBrains/kotlin: not a git repository",
	} {
		if got, err := findClone(context.Background(), from, "JetBrains/kotlin"); err == nil || got != "" || !strings.Contains(err.Error(), want) {
			t.Errorf("from %s: %q, %v, want %q", from, got, err, want)
		}
	}
	// The process's own folder is where the tool was started.
	t.Chdir(sub)
	if got, err := FindClone(context.Background(), "JetBrains/kotlin"); err != nil || got != clone {
		t.Errorf("from the current folder: %q, %v, want %q", got, err, clone)
	}
}

// Run starts gh in the clone, on the terminal it's given, and never forces.
func TestRun(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "clone")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]string{"ok": "", "fail": "gh pr checkout 90006: exit status 1"} {
		t.Setenv(fakeGH, mode)
		var out, errOut strings.Builder
		err := Run(context.Background(), PR{GH: self, Dir: dir, Repo: "JetBrains/kotlin", Number: 90006}, strings.NewReader("hello\n"), &out, &errOut)
		if got := fmt.Sprint(err); (err != nil || want != "") && got != want {
			t.Errorf("%s: %v, want %q", mode, err, want)
		}
		if got := out.String(); got != "pr checkout 90006 --repo JetBrains/kotlin in clone\n" {
			t.Errorf("%s: gh ran as %q", mode, got)
		}
		if got := errOut.String(); got != "git says hello\n" {
			t.Errorf("%s: stderr %q", mode, got)
		}
	}
}
