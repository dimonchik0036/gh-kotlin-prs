package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
)

func TestCheckoutAfterConfirming(t *testing.T) {
	h := newHarness(t, nil)
	h.start()
	h.keys("B")
	if got := h.statusBar(); got != "Check out topic/KT-990004-example of #90006 in /src/kotlin? [y/N]" {
		t.Errorf("prompt %q", got)
	}
	if len(h.checkedOut) != 0 {
		t.Fatal("checked out before y")
	}
	h.keys("y")
	if want := []string{"#90006 in /src/kotlin"}; !slices.Equal(h.checkedOut, want) || len(h.posted) != 0 {
		t.Errorf("checked out %q, want %q; posted %q", h.checkedOut, want, h.posted)
	}
	h.contains("checked out #90006 in /src/kotlin")
	if got := h.terminal.String(); got != "git's output\n" {
		t.Errorf("on the terminal: %q", got)
	}
	// From the details too.
	h.keys("j", "enter", "B", "y")
	if want := []string{"#90006 in /src/kotlin", "#90007 in /src/kotlin"}; !slices.Equal(h.checkedOut, want) || h.m.screen != screenDetail {
		t.Errorf("checked out %q, want %q; screen %v", h.checkedOut, want, h.m.screen)
	}
}

// Anyone's PR can be checked out, a reviewed one above all.
func TestCheckoutOfSomeoneElsesPR(t *testing.T) {
	h := newHarness(t, nil)
	h.start()
	h.keys("a", "tab", "B", "y") // Review: #90001, alice_user's
	if want := []string{"#90001 in /src/kotlin"}; !slices.Equal(h.checkedOut, want) {
		t.Errorf("checked out %q, want %q", h.checkedOut, want)
	}
}

func TestCheckoutCancels(t *testing.T) {
	for _, key := range []string{"n", "enter", "esc", "Y", "q", "B"} {
		h := newHarness(t, nil)
		h.start()
		h.keys("B", key)
		if len(h.checkedOut) != 0 || h.quit || h.m.confirm != nil || !strings.Contains(h.statusBar(), "not checked out") {
			t.Errorf("%s after the prompt: checked out %q, quit %v, status bar %q", key, h.checkedOut, h.quit, h.statusBar())
		}
	}
}

// Without a clone, or in demo mode, the status bar says why and nothing asks.
func TestCheckoutRefusals(t *testing.T) {
	for want, configure := range map[string]func(h *harness, opts *Options){
		"not checked out: /src/tool has no remote for JetBrains/kotlin": func(h *harness, _ *Options) {
			h.cloneErr = errors.New("/src/tool has no remote for JetBrains/kotlin")
		},
		"not checked out: demo mode's PRs don't exist": func(_ *harness, opts *Options) {
			opts.Demo, opts.FindClone, opts.Checkout = true, nil, nil
		},
		"not checked out: nothing to check out with": func(_ *harness, opts *Options) { opts.Checkout = nil },
	} {
		h := newHarness(t, configure)
		h.start()
		h.keys("B")
		if h.m.confirm != nil || !strings.Contains(h.statusBar(), want) {
			t.Errorf("status bar %q, want %q", h.statusBar(), want)
		}
		h.keys("y")
		if len(h.checkedOut) != 0 {
			t.Errorf("checked out %q", h.checkedOut)
		}
	}
}

// After a failure git's message stays on the terminal until enter; then the TUI is back.
func TestCheckoutFails(t *testing.T) {
	h := newHarness(t, nil)
	h.start()
	h.checkoutErr = errors.New("gh pr checkout 90006: exit status 1")
	h.stdin = strings.NewReader("\n")
	h.keys("B", "y")
	if got, want := h.terminal.String(), "git's output\n\ngh pr checkout 90006: exit status 1\nPress enter to go back to the interactive view. "; got != want {
		t.Errorf("on the terminal: %q, want %q", got, want)
	}
	if h.stdin.Len() != 0 {
		t.Error("didn't wait for enter")
	}
	h.contains("✗ couldn't check out #90006: gh pr checkout 90006: exit status 1", "Mine (3)")
}

// The clone is looked up in the background: its answer asks nothing once the user went on.
func TestLateClone(t *testing.T) {
	for _, keys := range [][]string{{"j"}, {"?"}, {"/"}, {"x"}, {"A"}, {"F"}} {
		h := newHarness(t, nil)
		h.start()
		_, find := h.m.Update(tea.KeyPressMsg{Code: 'B', Text: "B"})
		h.keys(keys...)
		h.run(find)
		if c := h.m.confirm; c != nil && c.clone != "" {
			t.Errorf("%q, then the clone: asked to check out #%d", keys, c.pr.Number)
		}
	}
}

// The question ends in [y/N] on a narrow terminal: the folder and the branch are cut.
func TestCheckoutPromptFits(t *testing.T) {
	c := &confirmation{clone: "/home/alice_user/projects/jetbrains/kotlin-worktree",
		pr: model.PR{Number: 90006, Branch: "alice_user/KT-990004-a-rather-long-description-of-the-change"}}
	for _, width := range []int{70, 80, 100, 200} {
		got := checkoutPrompt(c, width, "⋯")
		if ansi.StringWidth(got) > width || !strings.HasPrefix(got, "Check out alice_user") ||
			!strings.HasSuffix(got, "kotlin-worktree? [y/N]") || !strings.Contains(got, " of #90006 in ") {
			t.Errorf("%d columns: %q (%d)", width, got, ansi.StringWidth(got))
		}
	}
	if got := checkoutPrompt(&confirmation{clone: "/src", pr: model.PR{Number: 1}}, 80, "⋯"); got != "Check out the branch of #1 in /src? [y/N]" {
		t.Errorf("without a branch name: %q", got)
	}
}
