// Package actions are the bot commands the tool can post on a PR, and when it may: the
// local checks before anything is posted. Posting is internal/github's (PostComment).
package actions

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
)

// Command is a bot command as the tool posts it.
type Command struct {
	// Name is the command's name for `run`: "dry-run-retry".
	Name string
	// Action is the TUI key action that posts it (config.Actions): "dryRunRetry".
	Action string
	// Text is the comment posted, exactly: "/dry-run --retry".
	Text string
	// Doc says what it does.
	Doc string
}

// The commands, in menu order.
var (
	DryRun = Command{Name: "dry-run", Action: "dryRun", Text: "/dry-run",
		Doc: "run the checks on the PR rebased onto the latest master, without merging"}
	DryRunRetry = Command{Name: "dry-run-retry", Action: "dryRunRetry", Text: "/dry-run --retry",
		Doc: "a dry-run that restarts once on a failure"}
	SafeMerge = Command{Name: "safe-merge", Action: "safeMerge", Text: "/safe-merge",
		Doc: "run the checks, then rebase-merge into master (fixup! commits are squashed first)"}
	CancelCoordinator = Command{Name: "cancel-coordinator", Action: "cancelCoordinator", Text: "/cancel-coordinator",
		Doc: "cancel the running dry-run or safe-merge"}
	Fixup = Command{Name: "fixup", Action: "fixup", Text: "/fixup",
		Doc: "squash fixup! commits into their targets and force-push the branch, without the checks"}
	CodeOwners = Command{Name: "codeowners", Action: "codeowners", Text: "/codeowners",
		Doc: "re-run the code-owners check and refresh the bot's table"}
	TestPublic = Command{Name: "test-public", Action: "testPublic", Text: "/test-public",
		Doc: "run the public Aggregate on the PR's head, without rebasing (the release Aggregate on a release branch)"}
	Review = Command{Name: "review", Action: "review", Text: "/review",
		Doc: "run the auto code review"}
	RequestSuperApprovers = Command{Name: "request-super-approvers", Action: "requestSuperApprovers", Text: "/request-super-approvers",
		Doc: "take the code owners from SUPER_CODEOWNERS"}
	CancelSuperApprovers = Command{Name: "cancel-super-approvers", Action: "cancelSuperApprovers", Text: "/cancel-super-approvers",
		Doc: "take the code owners from CODEOWNERS again"}
)

// Commands lists every command.
var Commands = []Command{DryRun, DryRunRetry, SafeMerge, CancelCoordinator, Fixup, CodeOwners, TestPublic,
	Review, RequestSuperApprovers, CancelSuperApprovers}

// Find returns the command named name.
func Find(name string) (Command, bool) {
	for _, c := range Commands {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}

// Names lists the commands' names, for usage messages.
func Names() string {
	names := make([]string, len(Commands))
	for i, c := range Commands {
		names[i] = c.Name
	}
	return strings.Join(names, ", ")
}

// Kind is the run a command starts: dry-run, safe-merge or test-public, "" for the others.
func (c Command) Kind() model.RunKind {
	switch c {
	case DryRun, DryRunRetry:
		return model.DryRun
	case SafeMerge:
		return model.SafeMerge
	case TestPublic:
		return model.TestPublic
	}
	return ""
}

// ErrNotPosted wraps every refusal: Check's reason why a command can't be posted now.
var ErrNotPosted = errors.New("not posted")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrNotPosted, fmt.Sprintf(format, args...))
}

// Check says why the command can't be posted on the PR by viewer now, or nil when it can:
// only on the viewer's own open PRs, a dry-run or safe-merge never on a release branch
// (the bot rejects them there) and only while no run is
// requested or running (the bot runs one at a time), a safe-merge only on a PR that
// isn't a draft and is approved, /cancel-coordinator only while a run is requested or
// running, even one with no response (its build may still run, and a cancel with nothing
// to cancel is harmless),
// /codeowners only while its check is missing or failing, /test-public, on a release
// branch, only while neither it nor the Aggregate runs, and the super approvers' commands
// never on a release branch (the bot rejects them there), the request while the code
// owners are the regular ones, the cancel while they're the super approvers. /review
// anywhere, as the other bot takes it. A request the bot never
// answered ("no response") doesn't count as running: it may be posted again.
func Check(c Command, pr model.PR, viewer string) error {
	if err := CheckOwnOpen(pr, viewer); err != nil {
		return err
	}
	running, active := activeRun(pr)
	switch c {
	case DryRun, DryRunRetry, SafeMerge:
		if pr.Release {
			return refuse("#%d merges into the release branch %s, where the bot runs no %s", pr.Number, pr.Base, c.Kind())
		}
		if active {
			return refuse("a %s is already %s on #%d", running.Kind, running.State, pr.Number)
		}
		switch {
		case pr.Conflicts:
			return refuse("#%d has conflicts with the base branch; rebase first", pr.Number)
		case c != SafeMerge:
		case pr.Draft:
			return refuse("#%d is a draft", pr.Number)
		case !Approved(pr):
			return refuse("#%d isn't approved: %s", pr.Number, missingApproval(pr))
		}
	case CancelCoordinator:
		if !pr.SafeMerge.State.InProgress() && !pr.DryRun.State.InProgress() {
			return refuse("no dry-run or safe-merge is requested or running on #%d", pr.Number)
		}
	case CodeOwners:
		if pr.CodeOwners.Check == model.CheckSuccess {
			return refuse("the code-owners check of #%d is already green", pr.Number)
		}
	case RequestSuperApprovers, CancelSuperApprovers:
		switch {
		case pr.Release:
			return refuse("#%d merges into the release branch %s, where the bot has no super approvers", pr.Number, pr.Base)
		case c == RequestSuperApprovers && pr.CodeOwners.SuperApprovers:
			return refuse("super approvers already decide the code owners of #%d", pr.Number)
		case c == CancelSuperApprovers && !pr.CodeOwners.SuperApprovers:
			return refuse("super approvers don't decide the code owners of #%d", pr.Number)
		}
	case TestPublic:
		if !pr.Release {
			break // the public Aggregate reports nowhere the tool reads: nothing to wait for
		}
		if run, ok := latestTestPublic(pr); ok && run.State.InProgress() && !run.NoResponse {
			return refuse("a test-public is already %s on #%d", run.State, pr.Number)
		}
		for _, check := range pr.Checks {
			if model.IsReleaseAggregate(check.Name) && (check.State == model.CheckPending || check.State == model.CheckExpected) {
				return refuse("%s is already running on #%d", check.Name, pr.Number)
			}
		}
	}
	return nil
}

// latestTestPublic is the newest test-public run; runs are sorted newest first.
func latestTestPublic(pr model.PR) (model.Run, bool) {
	for _, r := range pr.Runs {
		if r.Kind == model.TestPublic {
			return r, true
		}
	}
	return model.Run{}, false
}

// CheckOwnOpen refuses a PR that isn't the viewer's or isn't open.
func CheckOwnOpen(pr model.PR, viewer string) error {
	switch {
	case !strings.EqualFold(pr.Author, viewer):
		return refuse("#%d isn't yours (by %s)", pr.Number, pr.Author)
	case !pr.MergedAt.IsZero():
		return refuse("#%d is merged", pr.Number)
	case pr.Closed:
		return refuse("#%d is closed", pr.Number)
	}
	return nil
}

// Available are the commands Check allows on the PR now, in menu order.
func Available(pr model.PR, viewer string) []Command {
	var out []Command
	for _, c := range Commands {
		if Check(c, pr, viewer) == nil {
			out = append(out, c)
		}
	}
	return out
}

// Approved reports whether the PR has an approval and a green code-owners check.
func Approved(pr model.PR) bool {
	return pr.Approvals > 0 && pr.CodeOwners.State == model.CodeOwnersOK
}

func missingApproval(pr model.PR) string {
	if pr.Approvals == 0 {
		return "no approval yet"
	}
	return "code owners missing"
}

// activeRun is the dry-run or safe-merge requested or running, if any; a request
// without a response doesn't count.
func activeRun(pr model.PR) (model.Run, bool) {
	for _, r := range []model.Run{pr.SafeMerge, pr.DryRun} {
		if r.State.InProgress() && !r.NoResponse {
			return r, true
		}
	}
	return model.Run{}, false
}

// Requested is pr as it looks right after c was posted at at, until the next refresh
// sees the comment: a dry-run, safe-merge or (on a release branch) test-public requested
// by the comment at url, the move CI's. Other commands start no run: pr stays as it is.
func Requested(c Command, pr model.PR, url string, at time.Time) model.PR {
	kind := c.Kind()
	if kind == "" || kind == model.TestPublic && !pr.Release {
		return pr
	}
	run := model.Run{Kind: kind, State: model.RunRequested, Started: at, Updated: at, CommentURL: url}
	switch kind {
	case model.DryRun:
		pr.DryRun = run
	case model.SafeMerge:
		pr.SafeMerge = run
	}
	pr.Runs = append([]model.Run{run}, pr.Runs...)
	pr.Next = model.NextCI
	pr.Reasons = append([]model.Reason{{Text: string(kind) + " requested just now", URL: url}}, pr.Reasons...)
	return pr
}
