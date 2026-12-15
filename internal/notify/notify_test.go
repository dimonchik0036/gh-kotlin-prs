package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/config"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/demo"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/listing"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
)

var allSections = []model.Section{model.SectionMine, model.SectionReview, model.SectionTeams, model.SectionMerged}

// snapshot is the fixtures classified at their clock, every section, hidden rows included.
func snapshot(t *testing.T) []model.PR {
	t.Helper()
	fixtures, err := demo.Load("../../testdata/raw")
	if err != nil {
		t.Fatal(err)
	}
	d, err := listing.Fetch(context.Background(), fixtures, config.Default(), fixtures.Now(), allSections)
	if err != nil {
		t.Fatal(err)
	}
	return d.Classify(config.Default(), fixtures.Now())
}

// edit returns a copy of prs with f applied to PR number (dropped when f returns false).
func edit(prs []model.PR, number int, f func(pr *model.PR) bool) []model.PR {
	var out []model.PR
	for _, pr := range prs {
		pr.Reviewers = slices.Clone(pr.Reviewers)
		if pr.Number == number && !f(&pr) {
			continue
		}
		out = append(out, pr)
	}
	return out
}

func find(prs []model.PR, number int) model.PR {
	for _, pr := range prs {
		if pr.Number == number {
			return pr
		}
	}
	return model.PR{}
}

func kinds(events []Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, fmt.Sprintf("%s #%d", e.Kind, e.Number))
	}
	slices.Sort(out)
	return out
}

func TestDiffUnchanged(t *testing.T) {
	prs := snapshot(t)
	if events := Diff(prs, prs); len(events) != 0 {
		t.Errorf("events between equal snapshots: %v", kinds(events))
	}
}

// The fixtures as they were a little earlier: each change is one event.
func TestDiffFixtures(t *testing.T) {
	next := snapshot(t)
	prev := next
	// #90006: the failed dry-run was still running, and it was the reviewers' move.
	prev = edit(prev, 90006, func(pr *model.PR) bool {
		pr.DryRun.State, pr.Next = model.RunRunning, model.NextReviewers
		return true
	})
	// #90007: the rejected dry-run was just requested.
	prev = edit(prev, 90007, func(pr *model.PR) bool {
		pr.DryRun = model.Run{Kind: model.DryRun, State: model.RunRequested, CommentURL: pr.URL + "#issuecomment-1"}
		return true
	})
	// #90004 was still open.
	prev = edit(prev, 90004, func(pr *model.PR) bool {
		pr.Section, pr.Next = model.SectionMine, model.NextReviewers
		return true
	})
	// #90001's review request is new.
	prev = edit(prev, 90001, func(*model.PR) bool { return false })
	// #90005 is a new PR of mine: no news.
	prev = edit(prev, 90005, func(*model.PR) bool { return false })

	events := Diff(prev, next)
	want := []string{"merged #90004", "reviewRequested #90001", "runFailed #90006", "runRejected #90007"}
	if got := kinds(events); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	failed, rejected := find(next, 90006), find(next, 90007)
	for _, e := range events {
		switch e.Kind {
		case RunFailed:
			if e.Title != "#90006 dry-run failed" || e.URL != failed.DryRun.BuildURL || e.Body != failed.Title {
				t.Errorf("runFailed %+v", e)
			}
		case RunRejected:
			if e.Title != "#90007 dry-run rejected" || e.Body != rejected.DryRun.Reason || e.URL != rejected.DryRun.Link() {
				t.Errorf("runRejected %+v", e)
			}
		}
	}
}

func TestDiffMine(t *testing.T) {
	at := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	base := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Section: model.SectionMine, Next: model.NextReviewers,
		DryRun:    model.Run{Kind: model.DryRun, State: model.RunPassed, Started: at, BuildURL: "https://ci.example.org/build/1"},
		SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone},
		Reviewers: []model.Reviewer{{Login: "alice_user", State: model.ReviewerPending}}}
	change := func(f func(pr *model.PR)) []model.PR {
		pr := base
		pr.Reviewers = slices.Clone(base.Reviewers)
		f(&pr)
		return []model.PR{pr}
	}
	tests := []struct {
		name string
		next []model.PR
		want []string
	}{
		{"a new run passed", change(func(pr *model.PR) {
			pr.DryRun.Started, pr.DryRun.BuildURL = at.Add(time.Hour), "https://ci.example.org/build/2"
		}), []string{"runPassed #7"}},
		{"an outdated run", change(func(pr *model.PR) {
			pr.DryRun.Started, pr.DryRun.State, pr.DryRun.Outdated = at.Add(time.Hour), model.RunFailed, true
		}), nil},
		{"the move became mine", change(func(pr *model.PR) {
			pr.Next, pr.Reasons = model.NextMe, []model.Reason{{Text: "new comment from bob_user", URL: "https://example.org/pull/7#c1"}}
		}), []string{"myMove #7"}},
		{"changes requested, the move mine", change(func(pr *model.PR) {
			pr.Next, pr.Reviewers[0].State, pr.Reviewers[0].At = model.NextMe, model.ReviewerChangesRequested, at
		}), []string{"changesRequested #7"}},
		{"a safe-merge failed", change(func(pr *model.PR) {
			pr.Next, pr.SafeMerge = model.NextMe, model.Run{Kind: model.SafeMerge, State: model.RunFailed, Started: at, CommentURL: "https://example.org/pull/7#c2"}
		}), []string{"runFailed #7"}},
		{"the move stayed mine", change(func(pr *model.PR) { pr.Next = model.NextReviewers }), nil},
	}
	for _, tt := range tests {
		if got := kinds(Diff([]model.PR{base}, tt.next)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	moved := Diff([]model.PR{base}, tests[2].next)[0]
	if moved.Title != "#7: your move" || moved.Body != "new comment from bob_user" || moved.URL != "https://example.org/pull/7#c1" {
		t.Errorf("myMove %+v", moved)
	}
}

// With prURL set, an event that opens the PR opens it there.
func TestDiffWebURL(t *testing.T) {
	const web = "https://review.example.org/pull/7"
	pr := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", WebURL: web, Next: model.NextMe}
	review, merged, mine := pr, pr, pr
	review.Section, merged.Section, mine.Section = model.SectionReview, model.SectionMerged, model.SectionMine
	waiting := mine
	waiting.Next = model.NextReviewers
	changes := mine
	changes.Reviewers = []model.Reviewer{{Login: "alice_user", State: model.ReviewerChangesRequested}}
	running, failed := waiting, mine
	running.DryRun = model.Run{Kind: model.DryRun, State: model.RunRunning, Started: time.Unix(100, 0)}
	failed.DryRun = model.Run{Kind: model.DryRun, State: model.RunFailed, Started: time.Unix(100, 0)} // no build, no comment
	for _, tt := range []struct {
		name       string
		prev, next model.PR
		kind       string
	}{
		{"review requested", model.PR{Number: 7}, review, ReviewRequested},
		{"merged", mine, merged, Merged},
		{"my move, its reason unlinked", waiting, mine, MyMove},
		{"changes requested", waiting, changes, ChangesRequested},
		{"a run failed, without a link of its own", running, failed, RunFailed},
	} {
		if e := Diff([]model.PR{tt.prev}, []model.PR{tt.next}); len(e) != 1 || e[0].Kind != tt.kind || e[0].URL != web {
			t.Errorf("%s: %+v", tt.name, e)
		}
	}
}

func TestDiffReviewsIn(t *testing.T) {
	waiting := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Section: model.SectionMine, Next: model.NextMe,
		Ready:   &model.Ready{Waiting: []string{"dave_user"}},
		Reasons: []model.Reason{{Text: "ready to /safe-merge, waiting: dave_user"}}}
	change := func(f func(pr *model.PR)) []model.PR {
		pr := waiting
		f(&pr)
		return []model.PR{pr}
	}
	ready := change(func(pr *model.PR) {
		pr.Ready, pr.Reasons = &model.Ready{}, []model.Reason{{Text: "ready to /safe-merge"}}
	})
	tests := []struct {
		name       string
		prev, next []model.PR
		want       []string
	}{
		{"the awaited review came in", []model.PR{waiting}, ready, []string{"myMove #7"}},
		{"it came in as a comment", []model.PR{waiting}, change(func(pr *model.PR) {
			pr.Ready, pr.Reasons = &model.Ready{}, []model.Reason{{Text: "new review from dave_user 1m ago"}, {Text: "ready to /safe-merge"}}
		}), []string{"myMove #7"}},
		{"a change request to re-request was approved", change(func(pr *model.PR) {
			pr.Ready = &model.Ready{ReRequest: []string{"erin_user"}}
		}), ready, []string{"myMove #7"}},
		{"the request was answered with changes", []model.PR{waiting}, change(func(pr *model.PR) {
			pr.Ready = &model.Ready{}
			pr.Reviewers = []model.Reviewer{{Login: "dave_user", State: model.ReviewerChangesRequested}}
		}), []string{"changesRequested #7"}},
		{"one of two answered", change(func(pr *model.PR) {
			pr.Ready = &model.Ready{Waiting: []string{"dave_user", "erin_user"}}
		}), []model.PR{waiting}, nil},
		{"comments don't wait on anyone", change(func(pr *model.PR) {
			pr.Ready = &model.Ready{Comments: []string{"bob_user"}}
		}), ready, nil},
		{"no longer ready", []model.PR{waiting}, change(func(pr *model.PR) {
			pr.Ready, pr.Reasons = nil, []model.Reason{{Text: "conflicts with master, rebase"}}
		}), nil},
		{"ready again with nobody awaited", ready, ready, nil},
	}
	for _, tt := range tests {
		if got := kinds(Diff(tt.prev, tt.next)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	if e := Diff([]model.PR{waiting}, ready)[0]; e.Title != "#7: reviews in" || e.Body != "ready to /safe-merge" || e.URL != "https://example.org/pull/7" {
		t.Errorf("reviews in %+v", e)
	}
	// Becoming my move says so once, whatever the ready PR waited on before.
	if e := Diff([]model.PR{{Number: 7, Section: model.SectionMine, Next: model.NextReviewers}}, ready); len(e) != 1 || e[0].Title != "#7: your move" {
		t.Errorf("became my move: %+v", e)
	}
}

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		env  []string
		want string
	}{
		{[]string{"TERM_PROGRAM=iTerm.app", "TERM=xterm-256color"}, "osc9"},
		{[]string{"TERM_PROGRAM=WezTerm"}, "osc9"},
		{[]string{"TERM=xterm-ghostty"}, "osc9"},
		{[]string{"TERM=xterm-kitty"}, "osc99"},
		{[]string{"TERM=foot"}, "osc777"},
		{[]string{"TERM=rxvt-unicode-256color"}, "osc777"},
		{[]string{"TERM_PROGRAM=Apple_Terminal", "TERM=xterm-256color"}, ""},
		{[]string{"TERM_PROGRAM=vscode"}, ""},
		{[]string{"TERM_PROGRAM=iTerm.app", "TMUX=/tmp/tmux-1/default,1,0"}, ""},
		{[]string{"TERM=screen-256color"}, ""},
		{nil, ""},
	} {
		if got := Detect(c.env); got != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.env, got, c.want)
		}
	}
}

func notifier(t *testing.T, yaml string, environ []string, run Runner) *Notifier {
	t.Helper()
	cfg, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg.Notify, environ, run)
}

var ev = Event{Kind: RunFailed, Number: 7, PRTitle: "Example; change", Title: "#7 dry-run failed", Body: "Example; change\x1b]8;;x\a", URL: "https://ci.example.org/build/1"}

func TestEscapes(t *testing.T) {
	for _, c := range []struct{ yaml, want string }{
		{"notify: {terminal: osc9}", "\x1b]9;#7 dry-run failed: Example; change ]8;;x \a"},
		{"notify: {terminal: osc777}", "\x1b]777;notify;#7 dry-run failed;Example, change ]8,,x \a"},
		{"notify: {terminal: osc99}", "\x1b]99;i=1:d=0;#7 dry-run failed\a\x1b]99;i=1:p=body;Example; change ]8;;x \a"},
		{"notify: {terminal: none, bell: true}", "\a"},
		{"notify: {terminal: osc9, bell: true}", "\x1b]9;#7 dry-run failed: Example; change ]8;;x \a\a"},
		{"notify: {terminal: none}", ""},
	} {
		if got := notifier(t, c.yaml, nil, nil).Escapes([]Event{ev}); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.yaml, got, c.want)
		}
	}
	if got := notifier(t, "notify: {terminal: auto}", []string{"TERM=xterm-kitty"}, nil).Escapes([]Event{ev, ev}); strings.Count(got, "i=2:") != 2 {
		t.Errorf("kitty notifications share an id: %q", got)
	}
}

func TestEnabled(t *testing.T) {
	n := notifier(t, "notify: {events: [merged, runFailed]}", nil, nil)
	got := n.Enabled([]Event{{Kind: Merged}, {Kind: MyMove}, {Kind: RunFailed}})
	if len(got) != 2 || got[0].Kind != Merged || got[1].Kind != RunFailed {
		t.Errorf("enabled %+v", got)
	}
}

// The command gets the placeholders filled in, the event on stdin, and a deadline.
func TestCommand(t *testing.T) {
	var argv []string
	var stdin []byte
	var deadline bool
	run := func(ctx context.Context, a []string, in []byte) error {
		argv, stdin = a, in
		_, deadline = ctx.Deadline()
		return nil
	}
	n := notifier(t, "notify: {command: [notify-send, --app-name=kp, '{title}', '{body} ({url})'], timeout: 3s}", nil, run)
	if !n.HasCommand() {
		t.Fatal("no command")
	}
	if err := n.Run(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if want := []string{"notify-send", "--app-name=kp", ev.Title, ev.Body + " (" + ev.URL + ")"}; !slices.Equal(argv, want) || !deadline {
		t.Errorf("argv %q, deadline %v", argv, deadline)
	}
	var got Event
	if err := json.Unmarshal(stdin, &got); err != nil || got != ev {
		t.Errorf("stdin %s: %v", stdin, err)
	}
	if err := notifier(t, "", nil, func(context.Context, []string, []byte) error { return errors.New("ran") }).Run(context.Background(), ev); err != nil {
		t.Errorf("no command configured, yet: %v", err)
	}
}

func TestExec(t *testing.T) {
	ctx := context.Background()
	if err := Exec(ctx, []string{"sh", "-c", `read -r line; [ "$line" = hello ]`}, []byte("hello\n")); err != nil {
		t.Errorf("stdin: %v", err)
	}
	if err := Exec(ctx, []string{"sh", "-c", "echo oops >&2; exit 3"}, nil); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Errorf("a failure: %v", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Exec(ctx, []string{"sleep", "5"}, nil); err == nil || time.Since(start) > 2*time.Second {
		t.Errorf("the timeout: %v after %v", err, time.Since(start))
	}
}

// The kinds are the config's event names.
func TestKindsMatchConfig(t *testing.T) {
	var names []string
	for _, e := range config.NotifyEvents {
		names = append(names, e.Name)
	}
	if want := []string{RunPassed, RunFailed, RunRejected, MyMove, ChangesRequested, ReviewRequested, Merged, Update}; !slices.Equal(names, want) {
		t.Errorf("config.NotifyEvents %q, want %q", names, want)
	}
}

// A rejection notifies whoever's move it leaves: one for missing code-owner approval isn't
// mine (Next follows the reviewers), and runRejected still fires.
func TestRejectionNotifiesWhateverTheMove(t *testing.T) {
	requested := model.PR{Number: 7, Title: "Example change", Section: model.SectionMine, Next: model.NextCI,
		SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunRequested, Started: time.Unix(100, 0)}}
	rejected := requested
	rejected.Next = model.NextReviewers
	rejected.SafeMerge = model.Run{Kind: model.SafeMerge, State: model.RunRejected, Started: time.Unix(100, 0),
		Reason: "Missing code owners approval - verify the check 'Code Owners Approval' is green.", CommentURL: "https://example.org/pull/7#c2"}
	events := Diff([]model.PR{requested}, []model.PR{rejected})
	if got := kinds(events); !slices.Equal(got, []string{"runRejected #7"}) {
		t.Errorf("events %v", got)
	}
}

// A safe-merge whose gate passed but whose merge failed notifies the failure with the
// error, not the pass.
func TestMergeErrorNotifiesFailure(t *testing.T) {
	running := model.PR{Number: 7, Title: "Example change", Section: model.SectionMine, Next: model.NextCI,
		SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunRunning, Started: time.Unix(100, 0), BuildURL: "https://ci.example.org/build/1"}}
	failed := running
	failed.Next = model.NextMe
	failed.SafeMerge.State = model.RunFailed
	failed.SafeMerge.Error = "rebase-merge failed: Pull Request has merge conflicts"
	failed.Reasons = []model.Reason{{Text: "safe-merge failed: rebase-merge failed: Pull Request has merge conflicts"}}
	events := Diff([]model.PR{running}, []model.PR{failed})
	if got := kinds(events); !slices.Equal(got, []string{"runFailed #7"}) {
		t.Fatalf("events %v", got)
	}
	if events[0].Body != "rebase-merge failed: Pull Request has merge conflicts" {
		t.Errorf("body %q", events[0].Body)
	}
}

// A safe-merge that passed on a PR still open is the bot merging it (classify rule 5): the
// pass notifies, no "your move — ready to /safe-merge", then the merge. Unmerged after the
// timeout (rule 1), it's my move.
func TestPassedSafeMergeWaitsForTheMerge(t *testing.T) {
	running := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Section: model.SectionMine, Next: model.NextCI,
		SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunRunning, Started: time.Unix(100, 0), BuildURL: "https://ci.example.org/build/1"},
		Reasons:   []model.Reason{{Text: "safe-merge running 1h ago"}}}
	merging := running
	merging.SafeMerge.State = model.RunPassed
	merging.Reasons = []model.Reason{{Text: "safe-merge passed 1m ago, merging", URL: "https://ci.example.org/build/1"}}
	merged := running
	merged.Section, merged.Next, merged.Reasons = model.SectionMerged, model.NextDone, []model.Reason{{Text: "merged 1m ago"}}
	unmerged := merging
	unmerged.Next, unmerged.Reasons = model.NextMe, []model.Reason{{Text: "safe-merge passed 11m ago, not merged", URL: "https://ci.example.org/build/1"}}
	for _, tt := range []struct {
		name       string
		prev, next model.PR
		want       []string
	}{
		{"the gate passed", running, merging, []string{"runPassed #7"}},
		{"the bot merged it", merging, merged, []string{"merged #7"}},
		{"the bot didn't merge it", merging, unmerged, []string{"myMove #7"}},
	} {
		if got := kinds(Diff([]model.PR{tt.prev}, []model.PR{tt.next})); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	if e := Diff([]model.PR{merging}, []model.PR{unmerged})[0]; e.Body != "safe-merge passed 11m ago, not merged" || e.URL != "https://ci.example.org/build/1" {
		t.Errorf("myMove %+v", e)
	}
}

// A run passing and the PR becoming my move for its reviewers (rule 2c, which waits for
// runs) notifies both, deliberately: the pass, then "your move — assign reviewers".
func TestPassThenAssignReviewers(t *testing.T) {
	running := model.PR{Number: 7, Title: "Example change", Section: model.SectionMine, Next: model.NextCI,
		DryRun:  model.Run{Kind: model.DryRun, State: model.RunRunning, Started: time.Unix(100, 0), BuildURL: "https://ci.example.org/build/1"},
		Reasons: []model.Reason{{Text: "dry-run running 10m ago"}, {Text: "assign reviewers for /analysis/"}}}
	passed := running
	passed.Next = model.NextMe
	passed.DryRun.State = model.RunPassed
	passed.Reasons = []model.Reason{{Text: "assign reviewers for /analysis/"}}
	events := Diff([]model.PR{running}, []model.PR{passed})
	got := kinds(events)
	slices.Sort(got)
	if !slices.Equal(got, []string{"myMove #7", "runPassed #7"}) {
		t.Fatalf("events %v", kinds(events))
	}
	if i := slices.IndexFunc(events, func(e Event) bool { return e.Kind == MyMove }); events[i].Body != "assign reviewers for /analysis/" {
		t.Errorf("myMove %+v", events[i])
	}
}

// GitHub answering with less than it knows once (as it does while degraded) notifies
// nothing when the full answer is back; what really changed still notifies.
func TestSettle(t *testing.T) {
	at := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	since := at.Add(-24 * time.Hour)
	mine := model.PR{Number: 7, Section: model.SectionMine, Next: model.NextReviewers}
	conflicting := mine
	conflicting.Conflicts, conflicting.Next, conflicting.Reasons = true, model.NextMe, []model.Reason{{Text: "conflicts with master, rebase"}}
	unknown := mine
	unknown.ConflictsUnknown = true
	review := model.PR{Number: 8, Section: model.SectionReview, Next: model.NextMe}
	reviewConflicting := review
	reviewConflicting.Conflicts, reviewConflicting.Next = true, model.NextAuthor
	reviewUnknown := review
	reviewUnknown.ConflictsUnknown = true
	teams := review
	teams.Section = model.SectionTeams
	merged := model.PR{Number: 9, Section: model.SectionMerged, Next: model.NextDone, MergedAt: at.Add(-6 * time.Hour)}
	stillOpen := merged
	stillOpen.Section, stillOpen.Next, stillOpen.MergedAt = model.SectionMine, model.NextCI, time.Time{}
	tests := []struct {
		name      string
		snapshots [][]model.PR
		want      []string
	}{
		{"conflicts, then unknown, then conflicts", [][]model.PR{{conflicting}, {unknown}, {conflicting}}, nil},
		{"unknown twice in a row", [][]model.PR{{conflicting}, {unknown}, {unknown}, {conflicting}}, nil},
		{"no conflicts, then unknown, then conflicts", [][]model.PR{{mine}, {unknown}, {conflicting}}, []string{"myMove #7"}},
		{"unknown from the start, then conflicts", [][]model.PR{{unknown}, {conflicting}}, []string{"myMove #7"}},
		{"a review's conflicts unknown", [][]model.PR{{reviewConflicting}, {reviewUnknown}, {reviewConflicting}}, nil},
		{"merged, missing, merged", [][]model.PR{{merged}, nil, {merged}}, nil},
		{"merged, missing twice, merged", [][]model.PR{{merged}, nil, nil, {merged}}, nil},
		{"merged, open in a stale search, merged", [][]model.PR{{merged}, {stillOpen}, {merged}}, nil},
		{"open, then merged", [][]model.PR{{stillOpen}, {merged}}, []string{"merged #9"}},
		{"a review missing once", [][]model.PR{{review}, nil, {review}}, nil},
		{"a review missing once, twice over", [][]model.PR{{review}, nil, {review}, nil, {review}}, nil},
		{"a review in Team requests once", [][]model.PR{{review}, {teams}, {review}}, nil},
		{"a review request removed, then made again", [][]model.PR{{review}, nil, nil, {review}}, []string{"reviewRequested #8"}},
	}
	for _, tt := range tests {
		var baseline Baseline
		var got []string
		for i, next := range tt.snapshots {
			rows, settled := Settle(baseline, next, since)
			if i > 0 {
				got = append(got, kinds(Diff(baseline.PRs, rows))...)
			}
			baseline = settled
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}

	// A merged PR leaves the baseline with Recently merged, and nothing is kept twice.
	_, b := Settle(Baseline{PRs: []model.PR{merged, review}}, nil, since)
	if !slices.Equal(numbers(b.PRs), []int{9, 8}) || !slices.Equal(b.Missed, []int{8}) {
		t.Errorf("kept %v, missed %v", numbers(b.PRs), b.Missed)
	}
	if _, b = Settle(b, nil, merged.MergedAt.Add(time.Second)); len(b.PRs) != 0 || len(b.Missed) != 0 {
		t.Errorf("kept %v, missed %v after Recently merged", numbers(b.PRs), b.Missed)
	}
	// Settling leaves the snapshot as it is.
	next := []model.PR{unknown}
	if rows, _ := Settle(Baseline{PRs: []model.PR{conflicting}}, next, since); next[0].Conflicts || !rows[0].Conflicts || rows[0].Next != model.NextMe {
		t.Errorf("next conflicts %t, rows conflicts %t, move %s", next[0].Conflicts, rows[0].Conflicts, rows[0].Next)
	}
}

func numbers(prs []model.PR) []int {
	var out []int
	for _, pr := range prs {
		out = append(out, pr.Number)
	}
	return out
}
