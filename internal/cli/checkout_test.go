package cli

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/checkout"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/github"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/tui"
)

// checkoutEnv is an env in a clone of JetBrains/kotlin at /src/kotlin that records the
// checkouts instead of making them.
func checkoutEnv(t *testing.T, configYAML string) (env, *[]checkout.PR, *strings.Builder, *strings.Builder) {
	t.Helper()
	e, out, errOut := testEnv(t, nil, configYAML)
	e.findClone = func(_ context.Context, repo string) (string, error) {
		if repo != "JetBrains/kotlin" {
			return "", errors.New("/src/kotlin has no remote for " + repo)
		}
		return "/src/kotlin", nil
	}
	var made []checkout.PR
	e.checkout = func(_ context.Context, pr checkout.PR, _ io.Reader, _, errOut io.Writer) error {
		made = append(made, pr)
		writef(errOut, "git's output\n")
		return nil
	}
	return e, &made, out, errOut
}

// checkout needs neither a GitHub client (testEnv fails on one) nor a terminal.
func TestCheckout(t *testing.T) {
	for _, number := range []string{"90006", "#90006"} {
		e, made, out, errOut := checkoutEnv(t, "")
		if got := run(context.Background(), []string{"checkout", number}, e); got != exitOK {
			t.Fatalf("exit %d, stderr %q", got, errOut.String())
		}
		want := []checkout.PR{{GH: "/opt/homebrew/bin/gh", Dir: "/src/kotlin", Repo: "JetBrains/kotlin", Number: 90006}}
		if !slices.Equal(*made, want) {
			t.Errorf("checked out %+v, want %+v", *made, want)
		}
		if out.String() != "checked out #90006 in /src/kotlin\n" || errOut.String() != "git's output\n" {
			t.Errorf("stdout %q, stderr %q", out.String(), errOut.String())
		}
	}
}

func TestCheckoutRefuses(t *testing.T) {
	for _, tt := range []struct {
		name   string
		args   []string
		config string
		edit   func(e *env)
		exit   int
		stderr string
	}{
		{"no number", []string{"checkout"}, "", nil, exitUsage, "checkout takes exactly one PR number"},
		{"two numbers", []string{"checkout", "1", "2"}, "", nil, exitUsage, "checkout takes exactly one PR number"},
		{"not a number", []string{"checkout", "topic/x"}, "", nil, exitUsage, `not a PR number: "topic/x"`},
		{"another repo's clone", []string{"checkout", "90006"}, "repo: JetBrains/intellij\n", nil, exitError, "/src/kotlin has no remote for JetBrains/intellij"},
		{"demo mode", []string{"checkout", "90006"}, "", func(e *env) { e.demo = true }, exitError, "not checked out: demo mode's PRs don't exist"},
		{"no gh", []string{"checkout", "90006"}, "", func(e *env) {
			e.lookGH = func() (string, error) { return "", errors.New("gh isn't in $PATH") }
		}, exitError, "gh isn't in $PATH"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e, made, out, errOut := checkoutEnv(t, tt.config)
			if tt.edit != nil {
				tt.edit(&e)
			}
			if got := run(context.Background(), tt.args, e); got != tt.exit || !strings.Contains(errOut.String(), tt.stderr) {
				t.Errorf("exit %d, stderr %q; want %d, %q", got, errOut.String(), tt.exit, tt.stderr)
			}
			if len(*made) != 0 || out.Len() != 0 {
				t.Errorf("checked out %+v, stdout %q", *made, out.String())
			}
		})
	}
}

func TestCheckoutFails(t *testing.T) {
	e, _, out, errOut := checkoutEnv(t, "")
	e.checkout = func(context.Context, checkout.PR, io.Reader, io.Writer, io.Writer) error {
		return errors.New("gh pr checkout 90006: exit status 1")
	}
	if got := run(context.Background(), []string{"checkout", "90006"}, e); got != exitError ||
		errOut.String() != "error: gh pr checkout 90006: exit status 1\n" || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", got, out.String(), errOut.String())
	}
}

// The TUI checks out like the command; in demo mode it gets no way to.
func TestTUIChecksOut(t *testing.T) {
	e, made, _, errOut := checkoutEnv(t, "")
	e.newClient = func() (github.Client, string, error) { return &fakeClient{t: t}, "test-account", nil }
	e.interactive = func() bool { return true }
	var opts tui.Options
	e.runTUI = func(_ context.Context, o tui.Options) error { opts = o; return nil }
	if got := run(context.Background(), nil, e); got != exitOK || opts.FindClone == nil || opts.Checkout == nil {
		t.Fatalf("exit %d, stderr %q", got, errOut.String())
	}
	dir, err := opts.FindClone(context.Background())
	if err != nil || dir != "/src/kotlin" {
		t.Errorf("the clone: %q, %v", dir, err)
	}
	if err := opts.Checkout(context.Background(), "/src/worktree", 90006, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Error(err)
	}
	if want := []checkout.PR{{GH: "/opt/homebrew/bin/gh", Dir: "/src/worktree", Repo: "JetBrains/kotlin", Number: 90006}}; !slices.Equal(*made, want) {
		t.Errorf("checked out %+v, want %+v", *made, want)
	}
	e.demo = true
	if got := run(context.Background(), nil, e); got != exitOK || opts.FindClone != nil || opts.Checkout != nil {
		t.Errorf("demo mode: exit %d, clone %v, checkout %v", got, opts.FindClone != nil, opts.Checkout != nil)
	}
}
