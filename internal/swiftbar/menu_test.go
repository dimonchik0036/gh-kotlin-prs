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
	"strings"
	"testing"
	"time"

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
	if got := Render(m); !strings.Contains(got, "\nMine (0) | font=Menlo-Bold size=12\n  nothing here") {
		t.Errorf("a failed refresh over cached data:\n%s", got)
	}
}

// A failed refresh shows the last data and why, above the sections, the footer how old the
// data is; a low budget shows too. Nothing to say, the menu starts with the sections: no
// count of my moves, which the menu-bar title has.
func TestNotices(t *testing.T) {
	m := fixtureMenu(t)
	if out := Render(m); !strings.HasPrefix(out, "2 | sfimage=arrow.triangle.pull sfconfig="+failedIcon+"\n---\nMine (3) | ") ||
		!strings.Contains(out, "\n---\nFetched 1m ago | color=gray\nRefresh now | ") || strings.Contains(out, "Your move:") {
		t.Errorf("nothing to say:\n%s", out)
	}
	m.Err, m.FetchedAt = errors.New("HTTP 502\nmore"), m.Now.Add(-14*time.Minute)
	m.Rate = github.RateLimit{Limit: 5000, Remaining: 312, ResetAt: time.Date(2026, 10, 1, 18, 0, 0, 0, time.UTC)}
	out := Render(m)
	for _, want := range []string{
		"\n---\nRefresh failed: HTTP 502 | color=red\n" +
			"API budget 312/5000, resets " + m.Rate.ResetAt.In(m.Now.Location()).Format("15:04") + " | color=orange\n---\nMine (3) | ",
		"\n---\nFetched 14m ago | color=gray\nRefresh now | ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	// A low budget alone, after a live fetch, sits between separators too.
	m.Err, m.FetchedAt = nil, m.Now.Add(-time.Minute)
	if out := Render(m); !strings.Contains(out, "\n---\nAPI budget 312/5000, resets "+m.Rate.ResetAt.In(m.Now.Location()).Format("15:04")+
		" | color=orange\n---\nMine (3) | ") {
		t.Errorf("a low budget alone:\n%s", out)
	}
	m.Rate.Remaining = 4000
	if strings.Contains(Render(m), "API budget") {
		t.Error("a budget warning with 80% left")
	}
}

// A title that is nothing but its issue IDs stays in the row.
func TestIssueOnlyTitle(t *testing.T) {
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", PRs: []model.PR{{
		Number: 7, Title: "KT-1, KT-2", Issues: []model.Issue{{ID: "KT-1"}, {ID: "KT-2"}}, Author: "me",
		Section: model.SectionMine, Next: model.NextMe}}})
	if !strings.Contains(out, "#7  KT-1 +1  KT-1, KT-2") {
		t.Errorf("the row lost the title:\n%s", out)
	}
}

// A release branch's quality gate is the first of its runs, as the row's QG cell has it;
// without it or any run, "Runs: none".
func TestQualityGateRun(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	gate := model.Run{Kind: model.QualityGate, State: model.RunFailed, BuildURL: "https://teamcity.example.org/build/2", Started: now.Add(-2 * time.Hour)}
	pr := model.PR{Number: 7, Title: "[2.5.0] Fix", Author: "me", Section: model.SectionMine, Next: model.NextMe, Release: true, QualityGate: gate,
		Runs: []model.Run{{Kind: model.TestPublic, State: model.RunPassed, BuildURL: "https://teamcity.example.org/build/1", Started: now.Add(-5 * time.Hour)}}}
	menu := func(pr model.PR) string {
		return Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", Now: now, FetchedAt: now, PRs: []model.PR{pr}})
	}
	want := "\n--Runs | color=gray\n--  quality gate ✗ failed 2h ago | trim=false href=https://teamcity.example.org/build/2\n" +
		"--  test-public ✓ passed, started 5h ago | trim=false href=https://teamcity.example.org/build/1\n"
	if out := menu(pr); !strings.Contains(out, want) {
		t.Errorf("lacks %q:\n%s", want, out)
	}
	pr.Runs = nil
	if out := menu(pr); !strings.Contains(out, "\n--Runs | color=gray\n--  quality gate ✗ failed 2h ago | ") {
		t.Errorf("the quality gate alone:\n%s", out)
	}
	pr.QualityGate = model.Run{Kind: model.QualityGate, State: model.RunNone}
	if out := menu(pr); !strings.Contains(out, "\n--Runs: none | color=gray\n") {
		t.Errorf("no gate, no runs:\n%s", out)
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
		"\n--Re-request review from bob_user⋯ | bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review" + withConfig + " terminal=true ",
		"\nOpen the interactive view | bash=exec param1=gh param2=kotlin-prs param3=--config " + `param4="/Users/alice_user/my config.yml" terminal=true` + "\n",
		"\n  +2 reviews not waiting on you, 1 draft (in the interactive view, a) | size=11 color=gray trim=false bash=exec param1=gh " +
			`param2=kotlin-prs param3=--all param4=--config param5="/Users/alice_user/my config.yml" terminal=true` + "\n",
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

// The note about the rows only --all shows keeps its small gray text; in SwiftBar a click
// opens the interactive view with them shown, outside it there is nothing to click.
func TestHiddenNote(t *testing.T) {
	m := fixtureMenu(t)
	m.GH = "/opt/homebrew/bin/gh"
	const note = "\n  +2 reviews not waiting on you, 1 draft (in the interactive view, a) | size=11 color=gray trim=false"
	if want := note + " bash=exec param1=/opt/homebrew/bin/gh param2=kotlin-prs param3=--all terminal=true\n"; !strings.Contains(Render(m), want) {
		t.Errorf("the menu lacks %q:\n%s", want, Render(m))
	}
	m.Plugin = ""
	if out := Render(m); !strings.Contains(out, note+"\n") {
		t.Errorf("outside SwiftBar:\n%s", out)
	}
	// In a submenu, Team requests with only a hidden draft, the note sits under its heading.
	m = fixtureMenu(t)
	m.Hidden = map[model.Section]model.Hidden{model.SectionTeams: {Drafts: 1}}
	want := "\nTeam requests (0) | font=Menlo-Bold size=12 href=.\n--  +1 draft (in the interactive view, a) | size=11 color=gray trim=false " +
		"bash=exec param1=gh param2=kotlin-prs param3=--all terminal=true\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("Team requests lacks %q:\n%s", want, out)
	}
}

// A run the gate reported, with a build, says it's timed by its start, unlike its reason,
// timed by its end; a command not answered yet, or rejected, by when it was posted, a
// coordinator's abort, without a build, by when it came, and a quality gate by when its
// status changed.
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
	}, {
		Number: 8, Title: "[2.5.0] My change", Author: "me", Section: model.SectionMine, Next: model.NextMe, Release: true,
		QualityGate: model.Run{Kind: model.QualityGate, State: model.RunFailed, BuildURL: build, Started: now.Add(-3 * time.Hour), Updated: now.Add(-3 * time.Hour)},
	}}})
	for _, want := range []string{"\n--  dry-run failed 7h ago | ", "\n--  dry-run ✗ failed, started 9h ago | ",
		"\n--  safe-merge ⟳ running, started 2h ago | ", "\n--  dry-run ⨯ cancelled, started 4h ago | ",
		"\n--  dry-run ✗ failed 3h ago | ", "\n--  dry-run ? requested 5m ago | ", "\n--  quality gate ✗ failed 3h ago | "} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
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
	for _, want := range []string{"-- a ¦ b c :smile:", "--\u200b  --- | trim=false", "emojize=false symbolize=false"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, `bash="`+plugin+`" param1=copy`) || !strings.Contains(out, "bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 terminal=true") {
		t.Errorf("the clicks:\n%s", out)
	}
}

// A row has list's reviews cell; the title is cut shorter for it, so the row is as wide as
// without it, and the whole title opens the row's submenu. The row has no tooltip.
func TestRowReviews(t *testing.T) {
	title := strings.Repeat("Long title ", 6)
	pr := model.PR{Number: 7, Title: title, URL: "https://example.org/pull/7", Author: "me", Section: model.SectionMine, Next: model.NextReviewers,
		Approvals: 1, Reviewers: []model.Reviewer{{Login: "alice_user"}, {Login: "bob_user"}},
		CodeOwners: model.CodeOwnersStatus{State: model.CodeOwnersMissing},
		DryRun:     model.Run{Kind: model.DryRun, State: model.RunNone}, SafeMerge: model.Run{Kind: model.SafeMerge, State: model.RunNone}}
	out := Render(Menu{Icons: render.Unicode, Sections: allSections, Viewer: "me", PRs: []model.PR{pr}})
	var row string
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, "#7") {
			row = line
			break
		}
	}
	item, params, _ := strings.Cut(row, " | ")
	if !strings.HasSuffix(item, "DR -  SM -  1/2 ✗") || !strings.Contains(item, "  Long title Long title Long title⋯  DR") {
		t.Errorf("row %q", item)
	}
	// Without the cell: the marker, the number, the empty issue, a 40-column title, DR and SM.
	if w := len([]rune(item)); w != len([]rune("∙  #7    "))+40+len([]rune("  DR -  SM -")) {
		t.Errorf("the row is %d wide, as wide as before the reviews cell: %q", w, item)
	}
	if strings.Contains(params, "tooltip=") {
		t.Errorf("a tooltip on the row: %q", params)
	}
	if want := "\n--" + title + " | color=gray trim=false emojize=false symbolize=false\n"; !strings.Contains(out, row+want) {
		t.Errorf("the submenu doesn't start with the whole title:\n%s", out)
	}
}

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
		"  #7    Their change  a_rather_lo⋯  DR -  SM -",
		"\n--Their change | color=gray trim=false emojize=false symbolize=false\n--by a_rather_long_login ∙ pushed 2h ago | color=gray trim=false\n",
		"\n--My change | color=gray trim=false emojize=false symbolize=false\n--Your move",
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

// Every item with a submenu has an action, so SwiftBar 2.1.1 keeps it enabled when it
// patches the item: a PR's row opens its details like the submenu's "Details", a section's
// does nothing. A row's alternate says it opens the PR in
// the browser, and does.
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
		lastAt := map[int]string{} // the last main item at each level
		for i, line := range lines {
			level, separator, item, params := parse(line)
			if separator {
				continue
			}
			if i+1 < len(lines) {
				if next, _, _, _ := parse(lines[i+1]); next > level {
					switch {
					case strings.HasPrefix(params, "font=Menlo-Bold"):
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
						// Its submenu's "Details in the interactive view", the first of the actions:
						// in the row's own submenu, after its separator, before "Open in browser".
						detailsParams := ""
						for k := i + 1; k+1 < len(lines); k++ {
							sublevel, _, item, itemParams := parse(lines[k])
							if sublevel <= level {
								break
							}
							if sublevel != level+1 || item != "Details in the interactive view" {
								continue
							}
							prevLevel, prevSeparator, _, _ := parse(lines[k-1])
							nextLevel, _, next, _ := parse(lines[k+1])
							if prevSeparator && prevLevel == sublevel && nextLevel == sublevel && next == "Open in browser" {
								detailsParams = itemParams
							}
							break
						}
						if detailsParams == "" || !strings.HasSuffix(params, " "+detailsParams) ||
							!has(params, "param3=--pr") || !has(params, "terminal=true") {
							t.Errorf("a PR row that doesn't open its details: %q, its details %q", line, detailsParams)
						}
					}
				}
			}
			if has(params, "alternate=true") {
				number := regexp.MustCompile(`#\d+`).FindString(lastAt[level])
				if number == "" || item != "Open "+number+" in browser" || !strings.Contains(params, "href=https://") {
					t.Errorf("alternate %q, main %q", line, lastAt[level])
				}
			} else {
				lastAt[level] = item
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
		// No exec: the tab stays open with the outcome.
		"\n--Re-request review from bob_user⋯ | bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review terminal=true " +
			`tooltip="asks y/N in the terminal, then requests it"` + "\n",
		"\n--Assign reviewers⋯ | bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 param5=--post param6=request-review terminal=true " +
			`tooltip="pick the code owners in the interactive view"` + "\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the menu lacks %q:\n%s", want, out)
		}
	}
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
	// The same people in another order, or spelled in another case, are one group.
	m.PRs[0].CodeOwners.Rules = []model.CodeOwnerRule{
		{Paths: []string{"/analysis/"}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "bob_user"}, {Login: "carol_user"}}},
		{Paths: []string{"/js/"}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "Carol_user"}, {Login: "bob_user"}}},
	}
	if out := Render(m); !strings.Contains(out, "\n--Code owners: 2 rules need approval | color=gray\n--  ✗ bob_user, carol_user: /analysis/, /js/ | trim=false\n--") {
		t.Errorf("the same people in another order:\n%s", out)
	}
	// The check failed with no table to read, or its state is unknown.
	m.PRs[0].CodeOwners = model.CodeOwnersStatus{State: model.CodeOwnersMissing}
	// While /request-super-approvers is in effect, the heading says so.
	m.PRs[0].CodeOwners = model.CodeOwnersStatus{State: model.CodeOwnersMissing, SuperApprovers: true,
		Rules: []model.CodeOwnerRule{{Paths: []string{"/analysis/"}, Mark: model.MarkNoReview, Assignees: []model.Assignee{{Login: "dave_user"}}}}}
	if out := Render(m); !strings.Contains(out, "\n--Code owners (super approvers): 1 rule needs approval | color=gray\n--  ✗ dave_user: /analysis/ | ") ||
		!strings.Contains(out, "\n--/cancel-super-approvers⋯ | bash=exec param1=gh param2=kotlin-prs param3=--pr param4=7 param5=--post "+
			"param6=cancel-super-approvers terminal=true ") || strings.Contains(out, "/request-super-approvers⋯") {
		t.Errorf("super approvers:\n%s", out)
	}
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
	want := "\n--" + strings.Repeat("Example change ", 6) + "Example⋯ | color=gray trim=false emojize=false " +
		`symbolize=false tooltip="` + long + `"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs[0].Title = "Example change"
	if out := Render(m); !strings.Contains(out, "\n--Example change | color=gray trim=false emojize=false symbolize=false\n") {
		t.Errorf("a short title changed:\n%s", out)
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
	action := " | bash=gh param1=kotlin-prs param2=run param3=7 param4=request-review terminal=true "
	m.PRs = []model.PR{reRequest(logins...)}
	want := "\n--Re-request review from bob_user, carol_user, dave_user, erin_user (+5)⋯" + action +
		`tooltip="` + strings.Join(logins, ", ") + `: asks y/N in the terminal, then requests it"` + "\n"
	if out := Render(m); !strings.Contains(out, want) {
		t.Errorf("the menu lacks %q:\n%s", want, out)
	}
	m.PRs = []model.PR{reRequest("bob_user", "carol_user")}
	want = "\n--Re-request review from bob_user, carol_user⋯" + action + `tooltip="asks y/N in the terminal, then requests it"` + "\n"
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

// With prURL set, the PR's items and a cherry-pick's original open there; "Copy link"
// still copies the GitHub URL.
func TestWebURLItems(t *testing.T) {
	m := fixtureMenu(t)
	m.PRs = []model.PR{{Number: 8, Title: "Example change", URL: "https://github.com/JetBrains/kotlin/pull/8",
		WebURL: "https://review.example.org/pull/8", Author: m.Viewer, Section: model.SectionMine, Next: model.NextMe,
		CherryPickOf: &model.Original{Number: 7, URL: "https://github.com/JetBrains/kotlin/pull/7", WebURL: "https://review.example.org/pull/7"}}}
	out := Render(m)
	for _, want := range []string{
		"\n--Cherry-pick of #7 | href=https://review.example.org/pull/7\n",
		"\n--Open in browser | href=https://review.example.org/pull/8\n",
		"\n--Copy link | bash=\"" + plugin + "\" param1=copy param2=https://github.com/JetBrains/kotlin/pull/8 terminal=false\n",
		"\nOpen #8 in browser | font=Menlo size=12 trim=false emojize=false symbolize=false alternate=true href=https://review.example.org/pull/8\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the menu lacks %q:\n%s", want, out)
		}
	}
}
