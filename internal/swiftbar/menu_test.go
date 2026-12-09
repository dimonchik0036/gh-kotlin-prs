package swiftbar

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/config"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/demo"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/github"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/listing"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/render"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/update"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files")

var allSections = []model.Section{model.SectionMine, model.SectionReview, model.SectionTeams, model.SectionMerged}

const plugin = "/Users/alice_user/Library/Application Support/SwiftBar/Plugins/kotlin-prs.2m.sh"

// fixtureMenu is the fixtures' menu, fetched a minute before their clock.
func fixtureMenu(t *testing.T) Menu {
	t.Helper()
	return menuOn(t, "../../testdata/raw")
}

// menuOn is the menu of the fixtures in dirs (demo.Load), fetched a minute before their clock.
func menuOn(t *testing.T, dirs string) Menu {
	t.Helper()
	fixtures, err := demo.Load(dirs)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	d, err := listing.Fetch(context.Background(), fixtures, cfg, fixtures.Now(), allSections)
	if err != nil {
		t.Fatal(err)
	}
	prs, hidden := listing.Filter(d.Classify(cfg, fixtures.Now()), false, false)
	return Menu{PRs: prs, Hidden: hidden, Sections: allSections, Viewer: d.Viewer, Icons: render.Unicode,
		FetchedAt: fixtures.Now().Add(-time.Minute), Now: fixtures.Now(), Plugin: plugin}
}

func golden(t *testing.T, name string, got string) {
	t.Helper()
	path := filepath.Join("../../testdata/golden", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run `go test ./internal/swiftbar -update`)", err)
	}
	if !bytes.Equal([]byte(got), want) {
		t.Errorf("output differs from %s (run `go test ./internal/swiftbar -update` and review the diff):\n%s", path, got)
	}
}

func TestGoldenMenu(t *testing.T) {
	golden(t, "swiftbar.txt", Render(fixtureMenu(t)))
	m := fixtureMenu(t)
	m.Plugin = ""
	golden(t, "swiftbar-no-plugin.txt", Render(m))
}

func TestTitle(t *testing.T) {
	m := fixtureMenu(t)
	first := func(m Menu) string { line, _, _ := strings.Cut(Render(m), "\n"); return line }
	// The fixtures: two PRs of mine wait on me, one of them with a failed dry-run.
	if got := first(m); got != "2 | sfimage=arrow.triangle.pull sfconfig=eyJyZW5kZXJpbmdNb2RlIjoiUGFsZXR0ZSIsImNvbG9ycyI6WyIjRkYzQjMwIl19" {
		t.Errorf("title %q", got)
	}
	// SwiftBar decodes sfconfig as its SFConfig: renderingMode and colors required.
	var sf struct {
		RenderingMode string   `json:"renderingMode"`
		Colors        []string `json:"colors"`
	}
	data, err := base64.StdEncoding.DecodeString(failedIcon)
	if err != nil || json.Unmarshal(data, &sf) != nil || sf.RenderingMode != "Palette" || len(sf.Colors) != 1 || sf.Colors[0] != "#FF3B30" {
		t.Errorf("sfconfig %q: %v", data, err)
	}
	calm := Menu{Icons: render.Unicode, Now: m.Now, FetchedAt: m.Now, PRs: []model.PR{
		{Number: 1, Section: model.SectionMine, Next: model.NextCI, DryRun: model.Run{Kind: model.DryRun, State: model.RunRunning}},
		{Number: 2, Section: model.SectionMine, Next: model.NextReviewers, DryRun: model.Run{Kind: model.DryRun, State: model.RunFailed, Outdated: true}},
		{Number: 3, Section: model.SectionReview, Next: model.NextAuthor, DryRun: model.Run{Kind: model.DryRun, State: model.RunFailed}},
	}}
	if got := first(calm); got != "⋯ | sfimage=arrow.triangle.pull" {
		t.Errorf("a run going, nothing failed, nothing of mine to do: %q", got)
	}
	calm.PRs = nil
	if got := first(calm); got != " | sfimage=arrow.triangle.pull" {
		t.Errorf("nothing: %q", got)
	}
	// After a failed refresh, "!" goes last once the data shown has missed a refresh
	// (older than twice the max age), and keeps the red.
	red := " | sfimage=arrow.triangle.pull sfconfig=" + failedIcon
	m.Err, m.MaxAge = errors.New("HTTP 502"), 90*time.Second
	for _, tt := range []struct {
		age  time.Duration
		want string
	}{{time.Minute, "2" + red}, {3 * time.Minute, "2" + red}, {4 * time.Minute, "2 !" + red}} {
		if m.FetchedAt = m.Now.Add(-tt.age); first(m) != tt.want {
			t.Errorf("data %s old: %q, want %q", tt.age, first(m), tt.want)
		}
	}
	m.MaxAge, m.FetchedAt = 0, m.Now.Add(-time.Second)
	if got := first(m); got != "2 !"+red {
		t.Errorf("no max age, a failed refresh: %q", got)
	}
	calm.PRs = []model.PR{{Number: 1, Section: model.SectionMine, Next: model.NextCI, DryRun: model.Run{Kind: model.DryRun, State: model.RunRunning}}}
	calm.Err, calm.FetchedAt = errors.New("HTTP 502"), m.Now.Add(-time.Hour)
	if got := first(calm); got != "⋯ ! | sfimage=arrow.triangle.pull" {
		t.Errorf("stale, a run going: %q", got)
	}
	calm.PRs = nil
	if got := first(calm); got != "! | sfimage=arrow.triangle.pull" {
		t.Errorf("stale, nothing else: %q", got)
	}
	calm.Err, calm.FetchedAt = errors.New("authentication token not found for host github.com"), time.Time{}
	out := Render(calm)
	if got := first(calm); got != "! | sfimage=arrow.triangle.pull" || !strings.Contains(out, "\nCouldn't fetch your PRs: authentication token not found for host github.com | color=red\n") {
		t.Errorf("a failed first fetch:\n%s", out)
	}
}

// With nothing fetched and nothing cached, the menu is the error and the footer: no empty
// sections that would read as nothing to do.
func TestFailedFirstFetch(t *testing.T) {
	m := Menu{Icons: render.Unicode, Sections: allSections, Plugin: plugin, Now: time.Unix(5000, 0),
		Err: errors.New("authentication token not found for host github.com")}
	want := " | sfimage=arrow.triangle.pull\n---\nCouldn't fetch your PRs: authentication token not found for host github.com | color=red\n---\n" +
		"Refresh now | bash=\"" + plugin + "\" param1=refresh terminal=false refresh=true\n" +
		"Open the interactive view | bash=exec param1=gh param2=kotlin-prs terminal=true\n"
	if got := Render(m); got != "!"+want {
		t.Errorf("the menu is\n%s\nwant\n!%s", got, want)
	}
	// A failed refresh over cached data still shows the sections.
	m.FetchedAt = m.Now.Add(-time.Minute)
	if got := Render(m); !strings.Contains(got, "\nMy PRs to act on (0) | href=.\n  nothing here") {
		t.Errorf("a failed refresh over cached data:\n%s", got)
	}
}

// A failed refresh shows the last data and why, above the sections, the footer how old the
// data is; a low budget shows too.
func TestNotices(t *testing.T) {
	m := fixtureMenu(t)
	m.Err, m.FetchedAt = errors.New("HTTP 502\nmore"), m.Now.Add(-14*time.Minute)
	m.Rate = github.RateLimit{Limit: 5000, Remaining: 312, ResetAt: time.Date(2026, 10, 1, 18, 0, 0, 0, time.UTC)}
	out := Render(m)
	for _, want := range []string{
		"\n---\nRefresh failed: HTTP 502 | color=red\n1 dry-run failed, 1 dry-run rejected | color=red\n" +
			"API budget 312/5000, resets " + m.Rate.ResetAt.In(m.Now.Location()).Format("15:04") + " | color=orange\n---\nMy PRs to act on (2) | ",
		"\n---\nFetched 14m ago | color=gray\nRefresh now | ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	m.Rate.Remaining = 4000
	if strings.Contains(Render(m), "API budget") {
		t.Error("a budget warning with 80% left")
	}
}

// A notice says what turns the icon red: the failed and rejected gate runs of mine, by
// kind, a release branch's quality gate too. Outdated runs and others' PRs don't count.
// Without one, nor anything else to say, the menu starts with the sections: no count of my
// moves, which the menu-bar title has.
func TestFailureNotice(t *testing.T) {
	header := func(m Menu) string { return strings.Split(Render(m), "\n")[2] }
	if got := header(fixtureMenu(t)); got != "1 dry-run failed, 1 dry-run rejected | color=red" {
		t.Errorf("the fixtures: %q", got)
	}
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	run := func(kind model.RunKind, state model.RunState) model.Run { return model.Run{Kind: kind, State: state} }
	m := Menu{Icons: render.Unicode, Sections: allSections, Now: now, FetchedAt: now, PRs: []model.PR{
		{Number: 1, Section: model.SectionMine, Next: model.NextMe, DryRun: run(model.DryRun, model.RunFailed)},
		{Number: 2, Section: model.SectionMine, Next: model.NextMe, DryRun: run(model.DryRun, model.RunFailed),
			SafeMerge: run(model.SafeMerge, model.RunRejected)},
		{Number: 3, Section: model.SectionMine, Next: model.NextMe, Release: true, QualityGate: run(model.QualityGate, model.RunFailed)},
		{Number: 4, Section: model.SectionMine, Next: model.NextCI, DryRun: model.Run{Kind: model.DryRun, State: model.RunFailed, Outdated: true}},
		{Number: 5, Section: model.SectionReview, Next: model.NextAuthor, DryRun: run(model.DryRun, model.RunFailed)},
	}}
	if got := header(m); got != "2 dry-runs failed, 1 safe-merge rejected, 1 quality gate failed | color=red" {
		t.Errorf("header %q", got)
	}
	// A failed quality gate alone turns the icon red, and one running shows ⋯.
	m.PRs = []model.PR{{Number: 3, Section: model.SectionMine, Next: model.NextMe, Release: true, QualityGate: run(model.QualityGate, model.RunFailed)},
		{Number: 6, Section: model.SectionMine, Next: model.NextCI, Release: true, QualityGate: run(model.QualityGate, model.RunRunning)}}
	if got, _, _ := strings.Cut(Render(m), "\n"); got != "1 ⋯ | sfimage=arrow.triangle.pull sfconfig="+failedIcon {
		t.Errorf("title %q", got)
	}
	m.PRs = m.PRs[1:]
	if got := header(m); got != "My PRs waiting on others (1) | href=." || strings.Contains(Render(m), "Your move:") {
		t.Errorf("nothing failed: %q", got)
	}
}

// A run the gate reported, with a build, says it's timed by its start, unlike its reason,
// timed by its end; a command not answered yet, or rejected, by when it was posted, and a
// coordinator's abort, without a build, by when it came.
func TestRunTimes(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	build := "https://teamcity.example.org/build/1"
	failed := model.Run{Kind: model.DryRun, State: model.RunFailed, BuildURL: build, Started: now.Add(-9 * time.Hour), Updated: now.Add(-7 * time.Hour)}
	running := model.Run{Kind: model.SafeMerge, State: model.RunRunning, BuildURL: build, Started: now.Add(-2 * time.Hour), Updated: now.Add(-time.Hour)}
	cancelled := model.Run{Kind: model.DryRun, State: model.RunCancelled, BuildURL: build, Started: now.Add(-4 * time.Hour), Updated: now.Add(-3 * time.Hour)}
	aborted := model.Run{Kind: model.DryRun, State: model.RunFailed, Error: "no build", Started: now.Add(-3 * time.Hour), Updated: now.Add(-3 * time.Hour)}
	requested := model.Run{Kind: model.DryRun, State: model.RunRequested, Started: now.Add(-5 * time.Minute), Updated: now.Add(-5 * time.Minute)}
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Now: now, FetchedAt: now, PRs: []model.PR{{
		Number: 7, Title: "My change", Author: "me", Section: model.SectionMine, Next: model.NextMe,
		Reasons: []model.Reason{{Text: "dry-run failed 7h ago"}}, Runs: []model.Run{requested, running, aborted, cancelled, failed},
		DryRun: requested, SafeMerge: running,
	}}})
	for _, want := range []string{"\n--  dry-run failed 7h ago | ", "\n--  dry-run ✗ failed, started 9h ago | ",
		"\n--  safe-merge ⟳ running, started 2h ago | ", "\n--  dry-run ⨯ cancelled, started 4h ago | ",
		"\n--  dry-run ✗ failed 3h ago | ", "\n--  dry-run ? requested 5m ago | "} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

// A release branch's quality gate is the first of its runs, as the row's QG cell and the
// failure notice have it; without it or any run, "Runs: none".
func TestQualityGateRun(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	gate := model.Run{Kind: model.QualityGate, State: model.RunFailed, BuildURL: "https://teamcity.example.org/build/2", Started: now.Add(-2 * time.Hour)}
	pr := model.PR{Number: 7, Title: "[2.5.0] Fix", Author: "me", Section: model.SectionMine, Next: model.NextMe, Release: true, QualityGate: gate,
		Runs: []model.Run{{Kind: model.TestPublic, State: model.RunPassed, BuildURL: "https://teamcity.example.org/build/1", Started: now.Add(-5 * time.Hour)}}}
	menu := func(pr model.PR) string {
		return Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Now: now, FetchedAt: now, PRs: []model.PR{pr}})
	}
	want := "\n--Runs | color=gray\n--  quality gate ✗ failed, started 2h ago | trim=false href=https://teamcity.example.org/build/2\n" +
		"--  test-public ✓ passed, started 5h ago | trim=false href=https://teamcity.example.org/build/1\n"
	if out := menu(pr); !strings.Contains(out, want) {
		t.Errorf("lacks %q:\n%s", want, out)
	}
	pr.Runs = nil
	if out := menu(pr); !strings.Contains(out, "\n--Runs | color=gray\n--  quality gate ✗ failed, started 2h ago | ") {
		t.Errorf("the quality gate alone:\n%s", out)
	}
	pr.QualityGate = model.Run{Kind: model.QualityGate, State: model.RunNone}
	if out := menu(pr); !strings.Contains(out, "\n--Runs: none | color=gray\n") {
		t.Errorf("no gate, no runs:\n%s", out)
	}
}

// Mine and Review are each two sections, the PRs where the move is mine and the rest, a
// group only when it has rows, and the column header under the first. Empty, the first
// group stands for the section. Every heading has the no-op action, so it isn't greyed.
func TestMineGroups(t *testing.T) {
	out := Render(fixtureMenu(t))
	// The headings and the PRs, by their submenus' titles, in order.
	var got []string
	for line := range strings.SplitSeq(out, "\n") {
		item, params, _ := strings.Cut(line, " | ")
		// A heading is in the menu's font, with the no-op action: without one SwiftBar
		// greys it out like a disabled item.
		if params == "href=." {
			got = append(got, strings.TrimLeft(item, "-"))
		} else if number := regexp.MustCompile(`^-+(#\d+) `).FindStringSubmatch(item); number != nil {
			got = append(got, number[1])
		}
	}
	want := []string{"My PRs to act on (2)", "#90006", "#90007", "My PRs waiting on others (1)", "#90005", "Needs my review (0)", "Merged in the last 24h (1)", "#90004"}
	// A separator before every heading but the first.
	for _, heading := range want[3:] {
		if strings.HasPrefix(heading, "My PRs") || strings.HasPrefix(heading, "Needs") || strings.HasPrefix(heading, "Merged") {
			if !strings.Contains(out, "\n---\n"+heading+" | ") {
				t.Errorf("no separator before %q:\n%s", heading, out)
			}
		}
	}
	if !slices.Equal(got, want) || !strings.Contains(out, "\n---\nMy PRs to act on (2) | href=.\ntitle ") ||
		!strings.Contains(out, "\nMerged in the last 24h (1) | href=.\n--title           reason | font=Menlo size=12 color=gray trim=false\n") {
		t.Errorf("headings and PRs %q, want %q:\n%s", got, want, out)
	}
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	none := func(kind model.RunKind) model.Run { return model.Run{Kind: kind, State: model.RunNone} }
	out = Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Now: now, FetchedAt: now, PRs: []model.PR{
		{Number: 7, Title: "Their change", Author: "alice_user", Section: model.SectionReview, Next: model.NextMe, DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
		{Number: 8, Title: "My change", Author: "me", Section: model.SectionMine, Next: model.NextReviewers, DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
		{Number: 9, Title: "Another change", Author: "me", Section: model.SectionMine, Next: model.NextCI, DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
		// As --all shows it.
		{Number: 10, Title: "Approved change", Author: "bob_user", Section: model.SectionReview, Next: model.NextDone, DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
	}})
	for _, want := range []string{"\n---\nMy PRs waiting on others (2) | href=.\ntitle ", "\nNeeds my review (1) | href=.\ntitle ",
		"\nOther reviews (1) | href=.\nApproved change "} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "My PRs to act on") || strings.Contains(out, "\nMine (") || strings.Contains(out, "\nReview (") {
		t.Errorf("a group without rows, or a section's own heading:\n%s", out)
	}
	// Team requests and Recently merged, both submenus, share a separator.
	m := fixtureMenu(t)
	m.PRs = append(m.PRs, model.PR{Number: 11, Title: "A team's change", URL: "https://example.org/pull/11", Author: "frank_user",
		Section: model.SectionTeams, Next: model.NextReviewers, DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)})
	out = Render(m)
	if !strings.Contains(out, "\n---\nTeam requests (1) | ") || strings.Contains(out, "\n---\nMerged in the last 24h") || !strings.Contains(out, "\nMerged in the last 24h (1) | ") {
		t.Errorf("Team requests and Recently merged apart:\n%s", out)
	}
	out = Render(Menu{Icons: render.Unicode, Sections: allSections, Now: now, FetchedAt: now})
	if !strings.Contains(out, "\nMy PRs to act on (0) | href=.\n  nothing here") || !strings.Contains(out, "\nNeeds my review (0) | href=.\n  nothing here") {
		t.Errorf("empty:\n%s", out)
	}
}

// The rows only --all shows are an item that opens the interactive view with them, what
// they are in its tooltip; outside SwiftBar, with nothing to click, a line says what they
// are and how to see them.
func TestHiddenLine(t *testing.T) {
	m := fixtureMenu(t)
	m.GH = "/opt/homebrew/bin/gh"
	want := "\nNeeds my review (0) | href=.\nShow 3 more in the interactive view | " +
		`bash=exec param1=/opt/homebrew/bin/gh param2=kotlin-prs param3=--all terminal=true tooltip="+2 reviews not waiting on you, 1 draft"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.Plugin = ""
	if out := Render(m); !strings.Contains(out, "\n  +2 reviews not waiting on you, 1 draft (in the interactive view, a) | size=11 color=gray trim=false\n") {
		t.Errorf("outside SwiftBar:\n%s", out)
	}
}

// Every click that opens a terminal passes on the plugin's config file, as it is (SwiftBar
// quotes it for the shell); the update runs on the script's own.
func TestConfigInClicks(t *testing.T) {
	m := fixtureMenu(t)
	m.Config, m.ScriptFormat = "/Users/alice_user/my config.yml", 1
	pr := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Author: m.Viewer, Section: model.SectionMine,
		Next: model.NextMe, LastPush: time.Unix(2000, 0),
		CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing, Rules: []model.CodeOwnerRule{
			{Paths: []string{"/analysis/"}, Mark: model.MarkReRequest, Assignees: []model.Assignee{{Login: "bob_user"}},
				Owners: []model.Owner{{Login: "bob_user"}}}}},
		Reviewers: []model.Reviewer{{Login: "bob_user", State: model.ReviewerCommented, ReRequest: true}},
		DryRun:    model.Run{Kind: model.DryRun, State: model.RunNone}, SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone}}
	m.PRs = append(m.PRs, pr)
	out := Render(m)
	withConfig := ` param5=--config param6="/Users/alice_user/my config.yml"`
	for _, want := range []string{
		"\n--Details in the interactive view | bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7" + withConfig + " terminal=true\n",
		"--/dry-run⋯ | bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 param5=--post param6=dry-run param7=--config " +
			`param8="/Users/alice_user/my config.yml" terminal=true `,
		"--  Re-request review from bob_user⋯ | trim=false bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review" + withConfig + " terminal=true ",
		"\nShow 3 more in the interactive view | bash=exec param1=gh param2=kotlin-prs param3=--all param4=--config " +
			`param5="/Users/alice_user/my config.yml" terminal=true tooltip=`,
		"\nOpen the interactive view | bash=exec param1=gh param2=kotlin-prs param3=--config " + `param4="/Users/alice_user/my config.yml" terminal=true` + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "\nUpdate the menu-bar script | bash=gh param1=kotlin-prs param2=swiftbar param3=update param4=--dir ") || strings.Count(out, "--config") < 10 {
		t.Errorf("the update item, or too few clicks with the config:\n%s", out)
	}
	m.Config = ""
	if out := Render(m); strings.Contains(out, "--config") {
		t.Errorf("the default config passed on:\n%s", out)
	}
}

// Anything SwiftBar would parse in a title is neutralized.
func TestEscaping(t *testing.T) {
	m := Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Plugin: plugin, PRs: []model.PR{{
		Number: 7, Title: "-- a | b\nc :smile:", URL: "https://example.org/pull/7", Author: "me", Section: model.SectionMine, Next: model.NextMe,
		Reasons: []model.Reason{{Text: "---"}},
		DryRun:  model.Run{Kind: model.DryRun, State: model.RunNone}, SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone},
	}}}
	out := Render(m)
	for line := range strings.SplitSeq(out, "\n") {
		item, _, _ := strings.Cut(line, " | ")
		item = strings.TrimLeft(item, "-")
		if strings.Contains(item, "|") || strings.Contains(item, "\nc") {
			t.Errorf("an unescaped item: %q", line)
		}
	}
	// The row starts with the title now, and the submenu's first line has it after the number.
	for _, want := range []string{"\n\u200b-- a ¦ b c :smile:  ", "\n--#7 -- a ¦ b c :smile: | ", "--\u200b  --- | trim=false", "emojize=false symbolize=false"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, `bash="`+plugin+`" param1=copy`) || !strings.Contains(out, "bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 terminal=true") {
		t.Errorf("the clicks:\n%s", out)
	}
}

// cells splits an aligned line into its cells, two or more blanks apart.
func cells(line string) []string {
	return regexp.MustCompile(`\s{2,}`).Split(strings.TrimSpace(line), -1)
}

// column is where s starts in line, in characters.
func column(line, s string) int {
	before, _, ok := strings.Cut(line, s)
	if !ok {
		return -1
	}
	return utf8.RuneCountInString(before)
}

// A row has the title, the main reason, the run symbols and list's reviews cell, under a
// gray header naming the columns, the symbols centered under their names, whose tooltip says
// what the symbols mean: no DR and SM on every row, and no marker, number or issue, which
// the submenu's first lines have. A quality gate keeps its QG. The row has no tooltip.
func TestRowColumns(t *testing.T) {
	title := strings.Repeat("Long title ", 6)
	pr := model.PR{Number: 7, Title: "KT-1 " + title, URL: "https://example.org/pull/7", Author: "me", Section: model.SectionMine,
		Next: model.NextReviewers, Issues: []model.Issue{{ID: "KT-1"}}, Reasons: []model.Reason{{Text: "waiting: alice_user, bob_user, carol_user, dave_user"}},
		Approvals: 1, Reviewers: []model.Reviewer{{Login: "alice_user"}, {Login: "bob_user"}},
		CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing},
		DryRun:     model.Run{Kind: model.DryRun, State: model.RunFailed}, SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone}}
	release := model.PR{Number: 8, Title: "[2.5.0] Fix", URL: "https://example.org/pull/8", Author: "me", Section: model.SectionMine,
		Next: model.NextMe, Release: true, Reasons: []model.Reason{{Text: "quality gate failed: Aggregate"}},
		QualityGate: model.Run{Kind: model.QualityGate, State: model.RunFailed}}
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", PRs: []model.PR{pr, release}})
	lines := strings.Split(out, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "My PRs to act on (1)") })
	header, headerParams, _ := strings.Cut(lines[i+1], " | ")
	if got, want := cells(header), []string{"title", "reason", "dry-run", "safe-merge", "reviews"}; !slices.Equal(got, want) {
		t.Errorf("header %q, want the cells %q", header, want)
	}
	if want := "font=Menlo size=12 color=gray trim=false tooltip=\"" + legend(render.Unicode) + "\""; headerParams != want ||
		!strings.Contains(want, "✗ failed") || !strings.Contains(want, "1/2 means 1 of 2 reviewers approved") {
		t.Errorf("header params %q", headerParams)
	}
	var row, qg string
	for _, l := range lines {
		if strings.HasPrefix(l, "Long title") && row == "" {
			row = l
		}
		if strings.HasPrefix(l, "[2.5.0] Fix") && qg == "" {
			qg = l
		}
	}
	item, params, _ := strings.Cut(row, " | ")
	if got, want := cells(item), []string{"Long title Long title Long title Long title Long ⋯", "waiting: alice_user, bob_user, carol_user, d⋯", "✗", "-", "1/2 ✗"}; !slices.Equal(got, want) {
		t.Errorf("row %q, want the cells %q", item, want)
	}
	qgItem, _, _ := strings.Cut(qg, " | ")
	if got, want := cells(qgItem), []string{"[2.5.0] Fix", "quality gate failed: Aggregate", "QG ✗", "0/0 ?"}; !slices.Equal(got, want) {
		t.Errorf("release row %q, want the cells %q", qgItem, want)
	}
	// Text columns left-aligned under their names, symbols centered.
	for _, c := range []struct {
		name, cell string
		offset     int
	}{{"title", "Long", 0}, {"reason", "waiting", 0}, {"dry-run", "✗", 3}, {"safe-merge", "-", 4}, {"reviews", "1/2", 1}} {
		if column(header, c.name)+c.offset != column(item, c.cell) {
			t.Errorf("%s at %d, its cell %q at %d, want %+d:\n%s\n%s", c.name, column(header, c.name), c.cell, column(item, c.cell), c.offset, header, item)
		}
	}
	if strings.Contains(params, "tooltip=") {
		t.Errorf("a tooltip on the row: %q", params)
	}
	if want := "\n--#7 " + strings.TrimSpace(title) + " | trim=false emojize=false symbolize=false href=https://example.org/pull/7\n--Issue: KT-1 | trim=false\n"; !strings.Contains(out, row+want) {
		t.Errorf("the submenu doesn't start with the number, the whole title and the issue:\n%s", out)
	}
}

// Every item with a submenu has an action, so SwiftBar 2.1.1 keeps it enabled when it
// patches the item: a PR's row opens its details like the submenu's "Details", and says so
// in its tooltip, a section's does nothing. A row's alternate says it opens the PR on
// GitHub, and does.
// A Review row has the author after the title, and its submenu who wrote it and when they
// last pushed; Mine has neither.
func TestReviewAuthor(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	none := func(kind model.RunKind) model.Run { return model.Run{Kind: kind, State: model.RunNone} }
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Now: now, PRs: []model.PR{
		{Number: 7, Title: "Their change", Author: "a_rather_long_login", Section: model.SectionReview, Next: model.NextMe,
			LastPush: now.Add(-2 * time.Hour), DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
		{Number: 8, Title: "My change", Author: "me", Section: model.SectionMine, Next: model.NextMe,
			LastPush: now.Add(-time.Hour), DryRun: none(model.DryRun), SafeMerge: none(model.SafeMerge)},
	}})
	for _, want := range []string{
		"\nTheir change  a_rather_lo⋯             -         -        0/0 ? | ",
		"\n--#7 Their change | trim=false emojize=false symbolize=false\n--by a_rather_long_login ∙ pushed 2h ago | color=gray trim=false\n",
		"\n--#8 My change | trim=false emojize=false symbolize=false\n--Your move",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "by me") {
		t.Errorf("a Mine submenu says who wrote it:\n%s", out)
	}
}

// A cherry-pick's submenu opens its original PR.
func TestCherryPickItem(t *testing.T) {
	none := func(kind model.RunKind) model.Run { return model.Run{Kind: kind, State: model.RunNone} }
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", PRs: []model.PR{
		{Number: 8, Title: "[2.5.0] My change", Author: "me", Section: model.SectionMine, Next: model.NextRelease,
			CherryPickOf: &model.Original{Number: 7, URL: "https://github.com/JetBrains/kotlin/pull/7", Author: "alice_user"},
			DryRun:       none(model.DryRun), SafeMerge: none(model.SafeMerge)},
	}})
	for _, want := range []string{
		"\n--Cherry-pick of #7 by alice_user | href=https://github.com/JetBrains/kotlin/pull/7\n",
		"\n--Waiting on the release engineer",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
}

func TestParentsHaveAnAction(t *testing.T) {
	m := fixtureMenu(t)
	pr := model.PR{Number: 7, Title: "Resolve class/file annotations", URL: "https://example.org/pull/7", Author: m.Viewer, Section: model.SectionTeams,
		Next: model.NextReviewers, DryRun: model.Run{Kind: model.DryRun, State: model.RunNone}, SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone}}
	m.PRs = append(m.PRs, pr)
	for _, plugin := range []string{m.Plugin, ""} {
		m.Plugin = plugin
		lines := strings.Split(strings.TrimSuffix(Render(m), "\n"), "\n")
		// parse is SwiftBar's MenuItemNode.parseLine: "--" per level, "---" a separator.
		parse := func(line string) (level int, separator bool, item, params string) {
			for strings.HasPrefix(line, "--") && line != "---" {
				line, level = line[2:], level+1
			}
			item, params, _ = strings.Cut(line, " | ")
			return level, line == "---", item, params
		}
		has := func(params, param string) bool { return strings.Contains(" "+params+" ", " "+param+" ") }
		rows, sections := 0, 0
		lastAt := map[int]string{} // the number of the last PR row at each level, off its submenu's title
		for i, line := range lines {
			level, separator, item, params := parse(line)
			if separator {
				continue
			}
			if i+1 < len(lines) {
				if next, _, nextItem, _ := parse(lines[i+1]); next > level {
					lastAt[level] = regexp.MustCompile(`^#\d+ `).FindString(nextItem)
					switch {
					case params == heading:
						sections++
						if !has(params, noAction) {
							t.Errorf("a section without its no-op: %q", line)
						}
					case plugin == "":
						rows++
						if !has(params, noAction) {
							t.Errorf("a PR row outside SwiftBar without its no-op: %q", line)
						}
					default:
						rows++
						// The row does what its submenu's "Details in the interactive view" does.
						var detailsParams string
						for _, l := range lines[i+1:] {
							sub, _, item, params := parse(l)
							if sub <= level {
								break
							}
							if sub == level+1 && item == "Details in the interactive view" {
								detailsParams = params
							}
						}
						if detailsParams == "" || !strings.Contains(params, " "+detailsParams+" tooltip=") ||
							!strings.HasSuffix(params, ` tooltip="`+rowTooltip+`"`) || !has(params, "param3=--pr") || !has(params, "terminal=true") {
							t.Errorf("a PR row that doesn't open its details: %q, its details %q", line, detailsParams)
						}
					}
				}
			}
			if has(params, "alternate=true") {
				number := strings.TrimSpace(lastAt[level])
				if number == "" || item != "Open "+number+" on GitHub" || !strings.Contains(params, "href=https://") {
					t.Errorf("alternate %q after PR %q", line, number)
				}
			}
		}
		if rows < 5 || sections != 2 {
			t.Errorf("plugin %q: only %d rows and %d sections checked", plugin, rows, sections)
		}
	}
}

// A PR of mine with someone to re-request gets an item that runs `run N request-review`
// in the terminal; one with an unassigned code-owner rule an item that opens the picker.
func TestReviewItems(t *testing.T) {
	m := fixtureMenu(t)
	pr := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Author: m.Viewer, Section: model.SectionMine,
		Next: model.NextMe, LastPush: time.Unix(2000, 0),
		CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing, Rules: []model.CodeOwnerRule{
			{Paths: []string{"/analysis/"}, Mark: model.MarkReRequest, Assignees: []model.Assignee{{Login: "bob_user"}},
				Owners: []model.Owner{{Login: "bob_user"}, {Login: "carol_user"}}},
			{Paths: []string{"/compiler/fir/"}, Mark: model.MarkNoReview, Owners: []model.Owner{{Login: "dave_user"}}},
		}},
		Reviewers: []model.Reviewer{{Login: "bob_user", State: model.ReviewerCommented, ReRequest: true}},
	}
	m.PRs = []model.PR{pr}
	out := Render(m)
	for _, want := range []string{
		// Under whose move it is, no reason asking for them. No exec: the tab stays open with
		// the outcome.
		"\n--Your move | color=gray\n" +
			"--  Re-request review from bob_user⋯ | trim=false bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review terminal=true " +
			`tooltip="asks y/N in the terminal, then requests it"` + "\n" +
			"--  Assign reviewers⋯ | trim=false bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 param5=--post param6=request-review terminal=true " +
			`tooltip="pick the code owners in the interactive view"` + "\n-----\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the menu lacks %q:\n%s", want, out)
		}
	}
	// A reason asking for one becomes its item, where the reason was: as a reason it only
	// opened the PR.
	pr.Reasons = []model.Reason{{Text: "re-request review from bob_user", URL: pr.URL}, {Text: "waiting: carol_user"},
		{Text: "assign reviewers for /compiler/fir/", URL: pr.URL}}
	m.PRs = []model.PR{pr}
	want := "\n--Your move | color=gray\n" +
		"--  Re-request review from bob_user⋯ | trim=false bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review terminal=true " +
		`tooltip="asks y/N in the terminal, then requests it"` + "\n" +
		"--  waiting: carol_user | trim=false emojize=false symbolize=false\n" +
		"--  Assign reviewers⋯ | trim=false bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 param5=--post param6=request-review terminal=true " +
		`tooltip="assign reviewers for /compiler/fir/: pick the code owners in the interactive view"` + "\n-----\n"
	if out := Render(m); !strings.Contains(out, want) || strings.Contains(out, "\n--  re-request review from") {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	// Outside SwiftBar the reasons stay.
	m.Plugin = ""
	if out := Render(m); !strings.Contains(out, "\n--  re-request review from bob_user | trim=false emojize=false symbolize=false href=https://example.org/pull/7\n") {
		t.Errorf("outside SwiftBar:\n%s", out)
	}
	m.Plugin, pr.Reasons = plugin, nil
	// The check passed: nobody to assign, whatever the table still shows.
	pr.CodeOwners.State = model.CodeOwnersOK
	m.PRs = []model.PR{pr}
	if out := Render(m); strings.Contains(out, "Assign reviewers") || !strings.Contains(out, "\n--Code owners: approved | ") {
		t.Errorf("assign reviewers under an approved verdict:\n%s", out)
	}
	pr.CodeOwners.State = model.CodeOwnersMissing
	// Nobody to re-request, nothing unassigned, or not mine: no items.
	pr.CodeOwners.Rules = pr.CodeOwners.Rules[:1]
	pr.Reviewers[0].Requested = true
	m.PRs = []model.PR{pr}
	if out := Render(m); strings.Contains(out, "Re-request review") || strings.Contains(out, "Assign reviewers") {
		t.Errorf("items without anything to do:\n%s", out)
	}
	pr = m.PRs[0]
	pr.Author, pr.Reviewers[0].Requested = "erin_user", false
	m.PRs = []model.PR{pr}
	if out := Render(m); strings.Contains(out, "Re-request review") {
		t.Errorf("someone else's PR:\n%s", out)
	}
	m.Plugin = ""
	pr.Author = m.Viewer
	m.PRs = []model.PR{pr}
	if out := Render(m); strings.Contains(out, "Re-request review") {
		t.Errorf("outside SwiftBar:\n%s", out)
	}
}

// The missing code-owner rules take a line per owner, their paths after who they're
// assigned to: cut between paths, with the count of the rest, the tooltip having every
// path. A group that fits stays as it is, and so does a single path however long.
func TestCodeOwnerGroups(t *testing.T) {
	m := fixtureMenu(t)
	long := []string{"/compiler/cli/", "/compiler/config/", "/compiler/fir/checkers/", "/compiler/fir/resolve/",
		"/compiler/ir/backend.jvm/", "/compiler/ir/backend.js/", "/compiler/frontend/", "/compiler/psi/", "/compiler/util/"}
	single := "/compiler/testData/diagnostics/tests/multiplatform/hmpp/multiplatformCompositeAnalysis/expectActual/"
	m.PRs = []model.PR{{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Author: m.Viewer,
		Section: model.SectionMine, Next: model.NextMe,
		CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing, Rules: []model.CodeOwnerRule{
			{Paths: long, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "bob_user"}, {Login: "carol_user"}}},
			{Paths: []string{"/analysis/", "/compiler/fir/"}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "dave_user"}}},
			{Paths: []string{"/js/"}, Mark: model.MarkNoReview},
			{Paths: []string{single}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "erin_user"}}},
			{Paths: []string{"/compiler/psi/"}, Mark: model.MarkReRequest, Assignees: []model.Assignee{{Login: "dave_user"}}},
			{Paths: []string{"/wasm/"}, Mark: model.MarkApproved, Assignees: []model.Assignee{{Login: "frank_user"}}},
		}}}}
	out := Render(m)
	want := "\n--Code owners: 5 rules need approval | color=gray\n" +
		"--  ✗ bob_user, carol_user: /compiler/cli/, /compiler/config/, /compiler/fir/checkers/, ⋯ (+6) | trim=false " +
		`tooltip="` + strings.Join(long, ", ") + `"` + "\n" +
		"--  ✗ dave_user: /analysis/, /compiler/fir/, /compiler/psi/ | trim=false\n" +
		"--  ✗ no reviewer assigned: /js/ | trim=false\n" +
		"--  ✗ erin_user: " + single + " | trim=false\n"
	if !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].CodeOwners.Rules = m.PRs[0].CodeOwners.Rules[1:2]
	if out := Render(m); !strings.Contains(out, "\n--Code owners: 1 rule needs approval | color=gray\n--  ✗ dave_user: /analysis/, /compiler/fir/ | trim=false\n") {
		t.Errorf("one rule:\n%s", out)
	}
	// The check failed with no table to read, or its state is unknown.
	m.PRs[0].CodeOwners = model.CodeOwnersStatus{State: model.CodeOwnersMissing}
	if out := Render(m); !strings.Contains(out, "\n--Code owners: approval missing | color=gray\n") {
		t.Errorf("missing without a table:\n%s", out)
	}
	m.PRs[0].CodeOwners = model.CodeOwnersStatus{State: model.CodeOwnersUnknown}
	if out := Render(m); !strings.Contains(out, "\n--Code owners: unknown | color=gray\n") {
		t.Errorf("unknown:\n%s", out)
	}
	m.PRs[0].CodeOwners = model.CodeOwnersStatus{State: model.CodeOwnersMissing, Rules: []model.CodeOwnerRule{
		{Paths: []string{"/analysis/"}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "dave_user"}}}}}
	// The check passed, whatever rows the table hasn't caught up on.
	m.PRs[0].CodeOwners.State = model.CodeOwnersOK
	if out := Render(m); !strings.Contains(out, "\n--Code owners: approved | color=gray\n") || strings.Contains(out, "dave_user: ") {
		t.Errorf("approved:\n%s", out)
	}
}

// A reviewer links to their profile, as in `show`, so SwiftBar doesn't grey them out; a team
// doesn't, its page not being public. The state is in words. A name follows the login, cut after a word at
// nameWidth with the whole one in the tooltip; SwiftBar reads no codes in it. The heading
// counts approvals of the people reviewing, as the row's reviews cell does.
func TestReviewers(t *testing.T) {
	m := fixtureMenu(t)
	m.PRs = []model.PR{{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Author: m.Viewer,
		Section: model.SectionMine, Next: model.NextReviewers, Approvals: 1, Reviewers: []model.Reviewer{
			{Login: "alice_user", Name: "Alice User", State: model.ReviewerApproved, CodeOwner: true},
			{Login: "bob_user", Name: "Bobby Example-Longname :smile: Third", State: model.ReviewerPending},
			{Login: "carol_user", State: model.ReviewerChangesRequested},
			{Team: "kotlin-compiler", State: model.ReviewerPending},
		}}}
	out := Render(m)
	want := "\n--Reviewers (1 of 3 approved) | color=gray\n" +
		"--  alice_user (Alice User) approved (code owner) | trim=false href=https://github.com/alice_user emojize=false symbolize=false\n" +
		"--  bob_user (Bobby Example-Longname⋯) pending | trim=false href=https://github.com/bob_user emojize=false symbolize=false " +
		`tooltip="bob_user (Bobby Example-Longname :smile: Third)"` + "\n" +
		"--  carol_user changes requested | trim=false href=https://github.com/carol_user\n" +
		"--  team kotlin-compiler pending | trim=false\n"
	if !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].Reviewers = m.PRs[0].Reviewers[3:]
	if out := Render(m); !strings.Contains(out, "\n--Reviewers | color=gray\n--  team kotlin-compiler pending | ") {
		t.Errorf("a team only:\n%s", out)
	}
	m.PRs[0].Reviewers = nil
	if out := Render(m); !strings.Contains(out, "\n--Reviewers: none | color=gray\n") {
		t.Errorf("nobody:\n%s", out)
	}
}

// A long title at the top of a PR's submenu is cut after a word, the whole title in the
// tooltip; a short one stays as it is, without one.
func TestSubmenuTitle(t *testing.T) {
	m := fixtureMenu(t)
	long := strings.TrimSpace(strings.Repeat("Example change ", 8))
	pr := model.PR{Number: 7, Title: long, URL: "https://example.org/pull/7", Author: m.Viewer, Section: model.SectionMine,
		Next: model.NextMe}
	m.PRs = []model.PR{pr}
	want := "\n--#7 " + strings.Repeat("Example change ", 6) + "Example⋯ | trim=false emojize=false " +
		`symbolize=false href=https://example.org/pull/7 tooltip="` + long + `"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].Title = "Example change"
	if out := Render(m); !strings.Contains(out, "\n--#7 Example change | trim=false emojize=false symbolize=false href=https://example.org/pull/7\n") {
		t.Errorf("a short title changed:\n%s", out)
	}
}

// A PR's submenu starts with its number and title, without the issue IDs it starts with,
// opening the PR; then its issues, opening YouTrack on them: the issue for one, a search
// for several, nothing for another tracker's.
func TestSubmenuIssues(t *testing.T) {
	m := fixtureMenu(t)
	issue := func(id string) model.Issue {
		return model.Issue{ID: id, URL: "https://youtrack.jetbrains.com/issue/" + id}
	}
	m.PRs = []model.PR{{Number: 7, Title: "KT-1: Fix", URL: "https://example.org/pull/7", Author: m.Viewer, Section: model.SectionMine,
		Next: model.NextMe, Issues: []model.Issue{issue("KT-1"), issue("KT-2")}}}
	want := "\n--#7 Fix | trim=false emojize=false symbolize=false href=https://example.org/pull/7\n" +
		"--Issues: KT-1, KT-2 | trim=false href=https://youtrack.jetbrains.com/issues?q=issue%20ID%3A%20KT-1%2C%20KT-2\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("two issues: the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].Title, m.PRs[0].Issues = "Fix", []model.Issue{issue("KT-3")}
	if out := Render(m); !strings.Contains(out, "\n--#7 Fix | trim=false emojize=false symbolize=false href=https://example.org/pull/7\n"+
		"--Issue: KT-3 | trim=false href=https://youtrack.jetbrains.com/issue/KT-3\n") {
		t.Errorf("an issue from the branch:\n%s", out)
	}
	m.PRs[0].Issues = []model.Issue{{ID: "KT-4", URL: "https://tracker.example.org/browse/KT-4"}, {ID: "KT-5", URL: "https://tracker.example.org/browse/KT-5"}}
	if out := Render(m); !strings.Contains(out, "\n--Issues: KT-4, KT-5 | trim=false\n") {
		t.Errorf("another tracker:\n%s", out)
	}
	m.PRs[0].Issues = nil
	if out := Render(m); strings.Contains(out, "Issue") {
		t.Errorf("no issues:\n%s", out)
	}
}

// A long "Re-request review from …" is cut between logins, with the count of the rest,
// the tooltip naming them all; it still requests everyone. A short one stays as it is.
func TestReRequestItemLogins(t *testing.T) {
	m := fixtureMenu(t)
	logins := []string{"bob_user", "carol_user", "dave_user", "erin_user", "frank_user", "grace_user", "heidi_user",
		"ivan_user", "judy_user"}
	reRequest := func(logins ...string) model.PR {
		pr := model.PR{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Author: m.Viewer,
			Section: model.SectionMine, Next: model.NextMe, LastPush: time.Unix(2000, 0),
			CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing}}
		for _, l := range logins {
			pr.CodeOwners.Rules = append(pr.CodeOwners.Rules, model.CodeOwnerRule{Paths: []string{"/" + l + "/"},
				Mark: model.MarkReRequest, Assignees: []model.Assignee{{Login: l}}, Owners: []model.Owner{{Login: l}}})
			pr.Reviewers = append(pr.Reviewers, model.Reviewer{Login: l, State: model.ReviewerCommented, ReRequest: true})
		}
		return pr
	}
	action := " | trim=false bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review terminal=true "
	m.PRs = []model.PR{reRequest(logins...)}
	want := "\n--  Re-request review from bob_user, carol_user, dave_user, erin_user (+5)⋯" + action +
		`tooltip="` + strings.Join(logins, ", ") + `: asks y/N in the terminal, then requests it"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs = []model.PR{reRequest("bob_user", "carol_user")}
	want = "\n--  Re-request review from bob_user, carol_user⋯" + action + `tooltip="asks y/N in the terminal, then requests it"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
}

func TestUpdateItem(t *testing.T) {
	m := fixtureMenu(t)
	m.GH, m.ScriptFormat = "/opt/homebrew/bin/gh", 1
	want := "\nUpdate the menu-bar script | bash=/opt/homebrew/bin/gh param1=kotlin-prs param2=swiftbar param3=update " +
		`param4=--dir param5="/Users/alice_user/Library/Application Support/SwiftBar/Plugins" terminal=false refresh=true` + "\n"
	if out := Render(m); !strings.HasSuffix(out, want) {
		t.Errorf("format 1: the menu doesn't end with the item:\n%s", out)
	}
	m.Plugin = ""
	if out := Render(m); !strings.HasSuffix(out, "\nUpdate the menu-bar script | bash=/opt/homebrew/bin/gh param1=kotlin-prs param2=swiftbar param3=update terminal=false refresh=true\n") {
		t.Errorf("no plugin path, so no --dir:\n%s", out)
	}
	for _, format := range []int{0, ScriptFormat, ScriptFormat + 1} {
		m.ScriptFormat = format
		if out := Render(m); strings.Contains(out, "Update the menu-bar script") {
			t.Errorf("format %d: an update item", format)
		}
	}
}

// A newer release ends the menu: a gh install upgrades from it in the terminal, then
// SwiftBar runs the plugin again; a pinned one or another install only links the release.
func TestReleaseItems(t *testing.T) {
	m := fixtureMenu(t)
	m.GH = "/opt/homebrew/bin/gh"
	notes := "https://github.com/dimonchik0036/gh-kotlin-prs/releases/tag/v0.11.0"
	m.Update = &update.Info{Current: "v0.10.0", Latest: "v0.11.0", URL: notes, Install: update.InstallGH}
	want := "\nUpgrade gh kotlin-prs to v0.11.0 | bash=/opt/homebrew/bin/gh param1=extension param2=upgrade param3=kotlin-prs terminal=true refresh=true " +
		`tooltip="you have v0.10.0; runs gh extension upgrade kotlin-prs in the terminal"` + "\nWhat's new in v0.11.0 | href=" + notes + "\n"
	if out := Render(m); !strings.HasSuffix(out, want) {
		t.Errorf("gh install: the menu doesn't end with %q:\n%s", want, out)
	}
	m.Update.Install = update.InstallPinned
	want = "\nv0.11.0 is out (pinned to v0.10.0) | href=" + notes +
		` tooltip="pinned with --pin: gh extension remove kotlin-prs, then gh extension install dimonchik0036/gh-kotlin-prs"` + "\n"
	if out := Render(m); !strings.HasSuffix(out, want) || strings.Contains(out, "Upgrade") {
		t.Errorf("pinned: the menu doesn't end with %q:\n%s", want, out)
	}
	m.Update.Install = update.InstallOther
	if out := Render(m); !strings.HasSuffix(out, "\nv0.11.0 is out (you have v0.10.0) | href="+notes+"\n") {
		t.Errorf("another install:\n%s", out)
	}
	m.Update = nil
	if out := Render(m); strings.Contains(out, "v0.11.0") {
		t.Errorf("no release, but:\n%s", out)
	}
}

// "Copy branch" follows "Copy link", through the script's copy verb; a PR without a
// branch name has none.
func TestCopyBranchItem(t *testing.T) {
	m := fixtureMenu(t)
	m.PRs = []model.PR{{Number: 7, Title: "Example change", URL: "https://example.org/pull/7", Branch: "bob_user/KT-1.fix", Author: m.Viewer,
		Section: model.SectionMine, Next: model.NextMe}}
	want := "\n--Copy link | bash=\"" + plugin + "\" param1=copy param2=https://example.org/pull/7 terminal=false\n" +
		"--Copy branch | bash=\"" + plugin + "\" param1=copy param2=bob_user/KT-1.fix terminal=false\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].Branch = ""
	if out := Render(m); strings.Contains(out, "Copy branch") {
		t.Errorf("a branch item without a branch:\n%s", out)
	}
}
