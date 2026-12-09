// Package swiftbar is the menu-bar plugin: the menu SwiftBar shows (Render), the plugin
// script it runs (Script), and the plugin's notifications. A click opens the interactive
// view in a terminal tab, a page in the browser, or runs the plugin script to copy or
// refresh; nothing in the menu posts anything.
package swiftbar

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/actions"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/classify"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/github"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/render"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/update"
)

// Icon is the menu-bar symbol (an SF Symbol), template-rendered unless something failed.
const Icon = "arrow.triangle.pull"

// failedIcon is the symbol's config while a run of mine failed: SwiftBar 2.1.1's SFConfig
// (renderingMode Hierarchical or Palette, colors required), base64. sfcolor colors only
// symbols in an item's text, never sfimage. #FF3B30 is systemRed, which reads on light
// and dark menu bars.
var failedIcon = base64.StdEncoding.EncodeToString([]byte(`{"renderingMode":"Palette","colors":["#FF3B30"]}`))

// titleWidth is where a PR's title is cut in the menu; its submenu has up to
// submenuTitleWidth of it. rowReasonWidth is where the row cuts the main reason; the
// submenu has every reason.
const (
	titleWidth     = 50
	rowReasonWidth = 45
)

// Menu is what the plugin shows.
type Menu struct {
	// PRs are the rows shown (listing.Filter applied); Hidden counts the rest.
	PRs    []model.PR
	Hidden map[model.Section]model.Hidden
	// Sections to show, in display order.
	Sections []model.Section
	Viewer   string
	Icons    render.Icons
	// FetchedAt is when the data was fetched (the oldest cache entry for cached data).
	FetchedAt, Now time.Time
	// Err is a failed fetch; PRs are then the last cached ones, or none (FetchedAt zero), and
	// then the menu shows only the error and the footer.
	Err error
	// Rate is the API budget after a live fetch, zero for cached data.
	Rate github.RateLimit
	// MaxAge is the plugin's --max-age: after a failed refresh, data older than twice that
	// has missed a refresh, and the title marks it.
	MaxAge time.Duration
	// Plugin is the plugin script (SWIFTBAR_PLUGIN_PATH), which serves the clicks that
	// copy and refresh. "" when the output isn't SwiftBar's, which leaves out the clicks.
	Plugin string
	// GH is gh's path for the clicks that open the interactive view ("gh" when empty).
	GH string
	// Config is the config file the plugin runs with ("" for the default), which those
	// clicks pass on: the terminal they open doesn't have the plugin script's environment.
	Config string
	// ScriptFormat is the running plugin script's (GH_KOTLIN_PRS_SCRIPT, 1 without it);
	// 0 when unknown. An older one than ScriptFormat gets an item to update it. A future
	// incompatible format would also gate which items the binary emits for old scripts;
	// there's nothing to gate yet.
	ScriptFormat int
	// Update is a newer release than the running binary, nil for none.
	Update *update.Info
}

// Render is the plugin's output: the menu-bar title, then the dropdown.
func Render(m Menu) string {
	var b builder
	b.title(m)
	b.line(0, "---", "")
	if b.notices(m) {
		b.line(0, "---", "")
	}
	// Nothing fetched and nothing cached: empty sections would read as an all-clear.
	if m.Err == nil || !m.FetchedAt.IsZero() {
		b.sections(m)
		b.line(0, "---", "")
	}
	b.footer(m)
	return b.String()
}

// sections are the sections of the list, Team requests and Recently merged as submenus.
func (b *builder) sections(m Menu) {
	// A separator before every heading but the first sets the groups apart, as Apple's
	// guidelines group a menu's items, and gives them room: the menu has no other spacing.
	// Team requests and Recently merged, two submenus to browse, stay together.
	var last model.Section
	headed := false
	head := func(section model.Section, title string) {
		if headed && (section != model.SectionMerged || last != model.SectionTeams) {
			b.line(0, "---", "")
		}
		b.line(0, text(title), heading)
		headed, last = true, section
	}
	for _, block := range render.Blocks(m.PRs, render.Options{Icons: m.Icons, Sections: m.Sections, Hidden: m.Hidden}) {
		nested := block.Section == model.SectionTeams || block.Section == model.SectionMerged
		// Mine and Review are headed by their groups instead (groupTitle), the first one
		// alone without rows.
		titles, grouped := groupTitles[block.Section]
		switch {
		case !grouped:
			head(block.Section, block.Title)
		case len(block.Rows) == 0:
			head(block.Section, titles[0]+" (0)")
		}
		depth := 0
		if nested {
			depth = 1
		}
		if block.Empty {
			b.line(depth, text("  nothing here"), "font=Menlo size=12 color=gray trim=false")
		}
		header, lines := rowLines(block.Rows, m.Icons)
		for i, row := range block.Rows {
			if grouped {
				if title := groupTitle(titles, block.Rows, i); title != "" {
					head(block.Section, title)
				}
			}
			// The column names, under the section's heading or its first group's.
			if i == 0 {
				params := "font=Menlo size=12 color=gray trim=false"
				if block.Section != model.SectionMerged { // no symbols to explain
					params += " tooltip=" + param(legend(m.Icons))
				}
				b.line(depth, text(header), params)
			}
			b.pr(m, depth, lines[i], row.PR)
		}
		// The rows only --all shows: a click opens the interactive view with them, so an
		// empty section over them doesn't read as an empty queue. Outside SwiftBar, with
		// nothing to click, a line says what they are and how to see them.
		if block.Hidden != "" {
			hidden := strings.TrimSuffix(block.Hidden, " (--all)")
			if m.Plugin == "" {
				b.line(depth, text("  "+hidden+" (in the interactive view, a)"), "size=11 color=gray trim=false")
			} else {
				b.line(depth, fmt.Sprintf("Show %d more in the interactive view", m.Hidden[block.Section].Total()),
					m.exec(append(openWords(m.GH, 0, ""), "--all"))+" tooltip="+param(text(hidden)))
			}
		}
	}
}

// heading is a section's or a group's heading, in the menu's own font: only the rows are
// monospace, for their columns. SwiftBar can't make it bold (no weight for text, and its
// font overrides md=true's bold). It has an action, a click that does nothing, so SwiftBar
// shows it in the menu's text colour: without one it greys it out like a disabled item. A
// section with a submenu (Team requests, Recently merged) needs one anyway (noAction).
const heading = noAction

// groupTitles head the groups of Mine and Review, where the move is mine and the rest,
// each its own section: whose PRs they are first, so mine and the reviews stand apart, with
// no "Mine (3)" over the groups that would only add up their counts. My PRs waiting on
// others wait on reviewers, CI or the release engineer.
var groupTitles = map[model.Section][2]string{
	model.SectionMine:   {"My PRs to act on", "My PRs waiting on others"},
	model.SectionReview: {"Needs my review", "Other reviews"}, // only --all shows the others
}

// groupTitle heads a group of a section's rows, which come my move first
// (render.SortRows), before its first row: "My PRs to act on (2)"; "" for the other rows.
func groupTitle(titles [2]string, rows []render.Row, i int) string {
	mine := func(r render.Row) bool { return r.PR.Next == model.NextMe }
	if i > 0 && mine(rows[i-1]) == mine(rows[i]) {
		return ""
	}
	title := titles[1]
	if mine(rows[i]) {
		title = titles[0]
	}
	n := 0
	for _, r := range rows {
		if mine(r) == mine(rows[i]) {
			n++
		}
	}
	return fmt.Sprintf("%s (%d)", title, n)
}

type builder struct{ strings.Builder }

// line writes one item: depth levels of submenu ("--" each), the text, its parameters.
func (b *builder) line(depth int, item, params string) {
	b.WriteString(strings.Repeat("--", depth) + item)
	if params != "" {
		b.WriteString(" | " + params)
	}
	b.WriteString("\n")
}

func (b *builder) title(m Menu) {
	mine, running := 0, false
	for _, pr := range m.PRs {
		if pr.Next == model.NextMe {
			mine++
		}
		if pr.Section != model.SectionMine {
			continue
		}
		for _, r := range gateRuns(pr) {
			running = running || (r.State.InProgress() && !r.NoResponse)
		}
	}
	var parts []string
	if mine > 0 {
		parts = append(parts, fmt.Sprint(mine))
	}
	if running {
		parts = append(parts, m.Icons.Ellipsis)
	}
	// "!": nothing could be fetched, or the data shown has missed a refresh (one failed
	// refresh alone doesn't mark it, so a blip doesn't flicker).
	if m.Err != nil && (m.FetchedAt.IsZero() || m.Now.Sub(m.FetchedAt) > 2*m.MaxAge) {
		parts = append(parts, "!")
	}
	params := "sfimage=" + Icon
	if len(failures(m.PRs)) > 0 {
		params += " sfconfig=" + failedIcon
	}
	b.line(0, strings.Join(parts, " "), params)
}

// gateRuns are a PR's runs that gate the merge: the latest dry-run and safe-merge, and on a
// release branch its quality gate (the others are none).
func gateRuns(pr model.PR) []model.Run {
	return []model.Run{pr.DryRun, pr.SafeMerge, pr.QualityGate}
}

// failures say what turns the icon red, for a notice: the gate runs of my PRs that failed
// or were rejected and aren't outdated, counted by kind and state ("1 dry-run failed", "2
// safe-merges rejected"), in the order they come.
func failures(prs []model.PR) []string {
	type key struct {
		kind  model.RunKind
		state model.RunState
	}
	var keys []key
	counts := map[key]int{}
	for _, pr := range prs {
		if pr.Section != model.SectionMine {
			continue
		}
		for _, r := range gateRuns(pr) {
			if r.Outdated || (r.State != model.RunFailed && r.State != model.RunRejected) {
				continue
			}
			k := key{r.Kind, r.State}
			if counts[k] == 0 {
				keys = append(keys, k)
			}
			counts[k]++
		}
	}
	parts := make([]string, len(keys))
	for i, k := range keys {
		noun := render.RunName(k.kind)
		if counts[k] > 1 {
			noun += "s"
		}
		parts[i] = fmt.Sprintf("%d %s %s", counts[k], noun, k.state)
	}
	return parts
}

// notices are what needs saying above the sections, false for nothing: why the data is
// missing or old, what turns the icon red, a low API budget. No count of my moves: the
// menu-bar title and the group headings have it, and a line of it read like the menu's
// title. The data's age is in the footer, by "Refresh now".
func (b *builder) notices(m Menu) bool {
	n := 0
	line := func(item, params string) { b.line(0, text(item), params); n++ }
	switch {
	case m.Err != nil && m.FetchedAt.IsZero():
		line("Couldn't fetch your PRs: "+firstLine(m.Err), errorParams(m.Err))
	case m.Err != nil:
		line("Refresh failed: "+firstLine(m.Err), errorParams(m.Err))
	}
	if failed := failures(m.PRs); len(failed) > 0 {
		line(strings.Join(failed, ", "), "color=red")
	}
	if r := m.Rate; r.Limit > 0 && r.Remaining*10 < r.Limit {
		line(fmt.Sprintf("API budget %d/%d, resets %s", r.Remaining, r.Limit, r.ResetAt.In(m.Now.Location()).Format("15:04")), "color=orange")
	}
	return n > 0
}

// pr writes a PR's row, its submenu, and the ⌥ alternate that opens it in the browser.
// A click on the row, like the submenu's "Details", opens the interactive view on the PR;
// the row's tooltip says so, since a click on a menu item with a submenu usually does
// nothing, and the alternate says what it does.
func (b *builder) pr(m Menu, depth int, row string, pr model.PR) {
	// The title opens the submenu, since the row cuts it.
	style := "font=Menlo size=12 trim=false emojize=false symbolize=false"
	action := noAction
	if m.Plugin != "" {
		action = m.open(pr.Number, "") + " tooltip=" + param(rowTooltip)
	}
	b.line(depth, text(row), style+" "+action)
	sub := depth + 1
	// The number and the title open the PR; the issues follow, on a line of their own.
	shown, title := render.Title(pr), "trim=false emojize=false symbolize=false"
	if pr.URL != "" {
		title += " href=" + param(pr.URL)
	}
	if ansi.StringWidth(shown) > submenuTitleWidth {
		title += " tooltip=" + param(text(shown))
	}
	b.line(sub, text(fmt.Sprintf("#%d %s", pr.Number, cutTitle(shown, m.Icons.Ellipsis))), title)
	b.issues(sub, pr, m.Icons)
	if o := pr.CherryPickOf; o != nil {
		item := fmt.Sprintf("Cherry-pick of #%d", o.Number)
		if o.Author != "" && !strings.EqualFold(o.Author, pr.Author) {
			item += " by " + o.Author
		}
		b.line(sub, text(item), "href="+param(o.URL))
	}
	if pr.Section == model.SectionReview {
		// Mine are always mine.
		by := "by " + pr.Author
		if !pr.LastPush.IsZero() {
			by += " " + m.Icons.Separator + " pushed " + model.Ago(m.Now, pr.LastPush)
		}
		b.line(sub, text(by), "color=gray trim=false")
	}
	// What the PR says first, then everything to do with it.
	if pr.Section != model.SectionMerged {
		b.reasons(sub, m, pr)
		b.line(sub, "---", "")
		b.runs(sub, pr, m.Icons, m.Now)
		b.reviewers(sub, pr, m.Icons)
	}
	b.line(sub, "---", "")
	if m.Plugin != "" {
		b.line(sub, "Details in the interactive view", m.open(pr.Number, ""))
	}
	b.line(sub, "Open on GitHub", "href="+param(pr.URL))
	if m.Plugin != "" {
		b.line(sub, "Copy link", "bash="+param(m.Plugin)+" param1=copy param2="+param(pr.URL)+" terminal=false")
		if pr.Branch != "" {
			b.line(sub, "Copy branch", "bash="+param(m.Plugin)+" param1=copy param2="+param(pr.Branch)+" terminal=false")
		}
		if cmds := actions.Available(pr, m.Viewer); len(cmds) > 0 {
			b.line(sub, "---", "")
			b.line(sub, "Bot commands (confirm in terminal)", "color=gray")
			for _, c := range cmds {
				b.line(sub, text(c.Text+m.Icons.Ellipsis), m.open(pr.Number, c.Name)+" tooltip="+param(text(c.Doc)))
			}
		}
	}
	b.line(depth, fmt.Sprintf("Open #%d on GitHub", pr.Number), style+" alternate=true href="+param(pr.URL))
}

// rowTooltip says what a click on a PR's row does, and its ⌥ alternate.
const rowTooltip = "click: the details in the interactive view; ⌥-click: the PR on GitHub"

// issues lists a PR's issues under its title, which the row lacks, opening them in the
// tracker (issuesURL).
func (b *builder) issues(depth int, pr model.PR, icons render.Icons) {
	if len(pr.Issues) == 0 {
		return
	}
	var ids []string
	for _, issue := range pr.Issues {
		ids = append(ids, issue.ID)
	}
	label := "Issue: "
	if len(ids) > 1 {
		label = "Issues: "
	}
	all, params := strings.Join(ids, ", "), "trim=false"
	if u := issuesURL(pr.Issues); u != "" {
		params += " href=" + param(u)
	}
	if cut := cutList(ids, reasonWidth-len(label), ", "+icons.Ellipsis+" (+%d)"); cut != all {
		all, params = cut, params+" tooltip="+param(all)
	}
	b.line(depth, text(label+all), params)
}

// issuesURL opens issues: the issue's page for one, and for several a YouTrack search for
// them ("issue ID: KT-1, KT-2") when their links are YouTrack's (…/issue/<ID>); "" for
// another tracker's.
func issuesURL(issues []model.Issue) string {
	if len(issues) == 1 {
		return issues[0].URL
	}
	base, ok := strings.CutSuffix(issues[0].URL, "/issue/"+issues[0].ID)
	if !ok {
		return ""
	}
	ids := make([]string, len(issues))
	for i, issue := range issues {
		ids[i] = issue.ID
	}
	return base + "/issues?q=" + strings.ReplaceAll(url.QueryEscape("issue ID: "+strings.Join(ids, ", ")), "+", "%20")
}

// open opens the interactive view on PR number, with command's question ("" for none),
// in the terminal of SwiftBar's settings. SwiftBar types "<its variables>; <bash>
// <params>" into a new tab of the user's shell: with "exec gh kotlin-prs --pr N" the
// tab closes when the interactive view quits.
func (m Menu) open(number int, command string) string {
	return m.exec(openWords(m.GH, number, command))
}

// exec runs words, a gh kotlin-prs command, in the terminal of SwiftBar's settings, as
// open does, with the plugin's config file.
func (m Menu) exec(words []string) string {
	return bashParams(append(words, configArgs(m.Config)...)) + " terminal=true"
}

// configArgs pass a config file on to a gh kotlin-prs command that a click types into a
// terminal ("" for the default, which needs none), as it is: SwiftBar 2.1.1 shell-quotes
// an argument that needs it.
func configArgs(config string) []string {
	if config == "" {
		return nil
	}
	return []string{"--config", config}
}

// bashParams are an item's bash and params for words.
func bashParams(words []string) string {
	s := ""
	for i, w := range words {
		if i == 0 {
			s = "bash=" + param(w)
		} else {
			s += fmt.Sprintf(" param%d=%s", i, param(w))
		}
	}
	return s
}

// runWords run a `run` command on PR number: "<gh> kotlin-prs run N <command>", without
// exec, so the tab stays open with the outcome.
func (m Menu) runWords(number int, command string) []string {
	words := openWords(m.GH, 0, "")[1:]
	return append(words, "run", fmt.Sprint(number), command)
}

// reviewItems say which review items a PR of the viewer gets: "Re-request review from"
// the people to re-request, and "Assign reviewers…" while a code-owner rule is unassigned
// and the check hasn't passed.
func reviewItems(pr model.PR, viewer string) (reRequest []string, assign bool) {
	if actions.CheckOwnOpen(pr, viewer) != nil {
		return nil, false
	}
	for _, s := range actions.Subsystems(pr) {
		assign = assign || s.Status == "unassigned"
	}
	// A passed check needs nobody assigned, whatever rows the bot's table hasn't caught up on:
	// the submenu says "Code owners: approved".
	assign = assign && pr.CodeOwners.State != model.CodeOwnersOK
	return actions.PreSelected(pr), assign
}

// openWords are the words of the line that opens the interactive view on PR number (0
// for none), with command's question: "exec <gh> kotlin-prs --pr N --post <command>".
func openWords(gh string, number int, command string) []string {
	if gh == "" {
		gh = "gh"
	}
	words := []string{"exec", gh, "kotlin-prs"}
	if number != 0 {
		words = append(words, "--pr", fmt.Sprint(number))
	}
	if command != "" {
		words = append(words, "--post", command)
	}
	return words
}

// nextWords say whose move it is.
var nextWords = map[model.NextAction]string{
	model.NextMe:        "Your move",
	model.NextCI:        "Waiting on CI",
	model.NextReviewers: "Waiting on reviewers",
	model.NextAuthor:    "Waiting on the author",
	model.NextRelease:   "Waiting on the release engineer",
	model.NextDone:      "Done",
}

// reasonWidth is where a reason is cut in the menu; the tooltip has it all.
const reasonWidth = 80

// reasons say whose move it is and why. On my open PRs in SwiftBar, a reason whose fix is
// a review request becomes the item that makes it ("Re-request review from a, b…",
// "Assign reviewers…"): as a reason it only opened the PR. An item no reason asks for (a
// default pick the rules don't name) follows the reasons.
func (b *builder) reasons(depth int, m Menu, pr model.PR) {
	b.line(depth, nextWords[pr.Next], "color=gray")
	var reRequest []string
	var assign bool
	if m.Plugin != "" {
		reRequest, assign = reviewItems(pr, m.Viewer)
	}
	for _, r := range pr.Reasons {
		switch {
		case len(reRequest) > 0 && strings.HasPrefix(r.Text, classify.ReRequestReason):
			b.reRequest(depth, m, pr.Number, reRequest)
			reRequest = nil
		case assign && strings.HasPrefix(r.Text, classify.AssignReason):
			b.assign(depth, m, pr.Number, r.Text+": ")
			assign = false
		default:
			params := "trim=false emojize=false symbolize=false"
			if r.URL != "" {
				params += " href=" + param(r.URL)
			}
			if ansi.StringWidth(r.Text) > reasonWidth {
				params += " tooltip=" + param(text(r.Text))
			}
			b.line(depth, text("  "+ansi.Truncate(r.Text, reasonWidth, m.Icons.Ellipsis)), params)
		}
	}
	if len(reRequest) > 0 {
		b.reRequest(depth, m, pr.Number, reRequest)
	}
	if assign {
		b.assign(depth, m, pr.Number, "")
	}
}

// reRequest is the item that re-requests review from logins: `run N request-review` in the
// terminal, which asks y/N there. Cut like a reason, the item's own ellipsis after the
// count; the request is still for everyone.
func (b *builder) reRequest(depth int, m Menu, number int, logins []string) {
	const item = "  Re-request review from "
	who, tooltip := strings.Join(logins, ", "), "asks y/N in the terminal, then requests it"
	if cut := cutList(logins, reasonWidth-ansi.StringWidth(item), " (+%d)"); cut != who {
		who, tooltip = cut, who+": "+tooltip
	}
	b.line(depth, text(item+who+m.Icons.Ellipsis), "trim=false "+m.exec(m.runWords(number, actions.RequestReview))+" tooltip="+param(text(tooltip)))
}

// assign is the item that opens the review picker, while a code-owner rule is unassigned;
// its tooltip starts with why ("assign reviewers for /x/: ").
func (b *builder) assign(depth int, m Menu, number int, why string) {
	b.line(depth, text("  Assign reviewers"+m.Icons.Ellipsis), "trim=false "+m.open(number, actions.RequestReview)+
		" tooltip="+param(text(why+"pick the code owners in the interactive view")))
}

// runs are the PR's runs as show lists them (render.Runs), each timed as show times it
// (render.RunAge), "started" set apart from the state.
func (b *builder) runs(depth int, pr model.PR, icons render.Icons, now time.Time) {
	runs := render.Runs(pr)
	if len(runs) == 0 {
		b.line(depth, "Runs: none", "color=gray")
		return
	}
	b.line(depth, "Runs", "color=gray")
	for _, r := range runs {
		s := fmt.Sprintf("  %s %s %s", render.RunName(r.Kind), ansi.Strip(render.RunSymbol(r, icons)), r.State)
		if r.Outdated {
			s += " (outdated)"
		}
		if age := render.RunAge(r, now); strings.HasPrefix(age, "started ") {
			s += ", " + age
		} else if age != "" {
			s += " " + age
		}
		params := "trim=false"
		if link := r.Link(); link != "" {
			params += " href=" + param(link)
		}
		b.line(depth, text(s), params)
	}
}

// reviewers are the people and teams reviewing, a person linked to their profile as in
// `show` (so SwiftBar doesn't grey them out like disabled items), then the code-owner rules
// still missing, grouped by who they're assigned to.
func (b *builder) reviewers(depth int, pr model.PR, icons render.Icons) {
	people := 0
	for _, r := range pr.Reviewers {
		if r.Login != "" {
			people++
		}
	}
	switch {
	case len(pr.Reviewers) == 0:
		b.line(depth, "Reviewers: none", "color=gray")
	case people == 0:
		b.line(depth, "Reviewers", "color=gray")
	default:
		// As the row's reviews cell: approvals of the people reviewing.
		b.line(depth, text(fmt.Sprintf("Reviewers (%d of %d approved)", pr.Approvals, people)), "color=gray")
	}
	for _, r := range pr.Reviewers {
		who := r.Login
		params := "trim=false"
		switch {
		case r.Team != "":
			// No link: a team's page isn't public.
			who = "team " + r.Team
		case r.Name != "":
			params += " href=" + param(github.ProfileURL(r.Login))
			name := cutWords(r.Name, nameWidth, icons.Ellipsis)
			who += " (" + name + ")"
			// A name is free text: SwiftBar mustn't read :codes: in it as emoji or symbols.
			params += " emojize=false symbolize=false"
			if name != r.Name {
				params += " tooltip=" + param(text(r.Login+" ("+r.Name+")"))
			}
		default:
			params += " href=" + param(github.ProfileURL(r.Login))
		}
		s := "  " + who + " " + render.ReviewerState(r.State)
		if r.CodeOwner {
			s += " (code owner)"
		}
		b.line(depth, text(s), params)
	}
	b.line(depth, text("Code owners: "+render.CodeOwnersVerdict(pr.CodeOwners)), "color=gray")
	missing := pr.CodeOwners.Missing()
	if pr.CodeOwners.State == model.CodeOwnersOK {
		missing = nil // the check passed: rows the table hasn't caught up on aren't missing
	}
	for _, g := range ownerGroups(missing) {
		paths := strings.Join(g.paths, ", ")
		params := "trim=false"
		if cut := cutList(g.paths, pathsWidth, ", "+icons.Ellipsis+" (+%d)"); cut != paths {
			params += " tooltip=" + param(text(paths))
			paths = cut
		}
		b.line(depth, text("  "+icons.OwnersMissing+" "+g.who+": "+paths), params)
	}
}

// ownerGroup is the missing code-owner rules assigned to the same people: who they are
// ("no reviewer assigned" for nobody), and the rules' paths.
type ownerGroup struct {
	who   string
	paths []string
}

// ownerGroups groups rules by their assignees, in the order they first come, so one
// owner's rules take one line.
func ownerGroups(rules []model.CodeOwnerRule) []ownerGroup {
	var groups []ownerGroup
	for _, rule := range rules {
		var logins []string
		for _, a := range rule.Assignees {
			logins = append(logins, a.Login)
		}
		who := cmp.Or(strings.Join(logins, ", "), "no reviewer assigned")
		i := slices.IndexFunc(groups, func(g ownerGroup) bool { return g.who == who })
		if i < 0 {
			groups, i = append(groups, ownerGroup{who: who}), len(groups)
		}
		for _, p := range rule.Paths {
			if !slices.Contains(groups[i].paths, p) {
				groups[i].paths = append(groups[i].paths, p)
			}
		}
	}
	return groups
}

// pathsWidth is where a code-owner rule's paths are cut in the menu, so its owners stay
// on screen; the tooltip has them all.
const pathsWidth = 80

// cutList joins items, the ones past width dropped for more, a format of their count
// (", ⋯ (+%d)"). It cuts only between items, and keeps the first one however long.
func cutList(items []string, width int, more string) string {
	all := strings.Join(items, ", ")
	if ansi.StringWidth(all) <= width {
		return all
	}
	for k := len(items) - 1; k > 0; k-- {
		s := strings.Join(items[:k], ", ") + fmt.Sprintf(more, len(items)-k)
		if ansi.StringWidth(s) <= width || k == 1 {
			return s
		}
	}
	return all // a single item: nothing to count
}

// submenuTitleWidth is where the title at the top of a PR's submenu is cut; the tooltip
// has it all.
const submenuTitleWidth = 100

// nameWidth is where a reviewer's name is cut in the menu; the tooltip has it whole.
const nameWidth = 24

// cutTitle cuts title to submenuTitleWidth with the ellipsis, after its last whole word
// when there is one.
func cutTitle(title, ellipsis string) string {
	return cutWords(title, submenuTitleWidth, ellipsis)
}

// cutWords cuts s to width with the ellipsis, after its last whole word when there is one.
func cutWords(s string, width int, ellipsis string) string {
	if ansi.StringWidth(s) <= width {
		return s
	}
	cut := ansi.Truncate(s, width-ansi.StringWidth(ellipsis), "")
	if i := strings.LastIndex(cut, " "); i > 0 && s[len(cut)] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ") + ellipsis
}

func (b *builder) footer(m Menu) {
	// The data's age, which may be the cache's; after a failed refresh the notice says so.
	if !m.FetchedAt.IsZero() {
		b.line(0, "Fetched "+model.Ago(m.Now, m.FetchedAt), "color=gray")
	}
	if m.Plugin == "" {
		b.line(0, "Refresh now", "refresh=true")
	} else {
		b.line(0, "Refresh now", "bash="+param(m.Plugin)+" param1=refresh terminal=false refresh=true")
		b.line(0, "Open the interactive view", m.open(0, ""))
	}
	if m.ScriptFormat > 0 && m.ScriptFormat < ScriptFormat {
		b.line(0, "Update the menu-bar script", m.updateAction())
	}
	if u := m.Update; u != nil {
		b.release(m, *u)
	}
}

// pinnedTip says how to leave a pinned install, which `gh extension upgrade` refuses.
const pinnedTip = "pinned with --pin: gh extension remove kotlin-prs, then gh extension install " + update.Repo

// release is the newer release: for a gh install an item that upgrades it in the
// terminal, whose tab stays open with gh's outcome (then SwiftBar runs the plugin again,
// with the new binary), and one with its notes; otherwise one with its notes, which says
// what's installed.
func (b *builder) release(m Menu, u update.Info) {
	notes := "href=" + param(u.URL)
	switch u.Install {
	case update.InstallGH:
		gh := m.GH
		if gh == "" {
			gh = "gh"
		}
		b.line(0, text("Upgrade gh kotlin-prs to "+u.Latest), bashParams([]string{gh, "extension", "upgrade", "kotlin-prs"})+
			" terminal=true refresh=true tooltip="+param("you have "+u.Current+"; runs "+update.Upgrade+" in the terminal"))
		b.line(0, text("What's new in "+u.Latest), notes)
	case update.InstallPinned:
		b.line(0, text(u.Latest+" is out (pinned to "+u.Current+")"), notes+" tooltip="+param(pinnedTip))
	default:
		b.line(0, text(u.Latest+" is out (you have "+u.Current+")"), notes)
	}
}

// updateAction runs `swiftbar update` on the running plugin's folder in the background,
// then SwiftBar runs the plugin again.
func (m Menu) updateAction() string {
	words := append(openWords(m.GH, 0, "")[1:], "swiftbar", "update")
	if m.Plugin != "" {
		words = append(words, "--dir", filepath.Dir(m.Plugin))
	}
	return bashParams(words) + " terminal=false refresh=true"
}

// rowColumns are the columns of a row in the menu, of those a section has: the title, in
// Review the author, the main reason, and for open PRs the dry-run, the safe-merge (on a
// release branch the quality gate) and the reviews. The number and the issue are left out
// for more of the title and the reason: the submenu starts with them. So is the marker of
// whose move it is: the sections and the reason say it, and its ❯ looked like the
// submenu's arrow at the other end of the row.
var rowColumns = []render.Column{render.ColumnTitle, render.ColumnAuthor, render.ColumnReason, render.ColumnDryRun,
	render.ColumnSafeMerge, render.ColumnReview}

// columnNames head the columns, the one line that says what the cells are.
var columnNames = map[render.Column]string{render.ColumnTitle: "title", render.ColumnAuthor: "author",
	render.ColumnReason: "reason", render.ColumnDryRun: "dry-run", render.ColumnSafeMerge: "safe-merge",
	render.ColumnReview: "reviews"}

// rowLines are the rows as aligned plain text, the cells and symbols of `list`, under a
// header naming the columns ("" without rows). The run cells drop their DR and SM labels,
// which the header replaces; a quality gate keeps its QG, being no dry-run.
func rowLines(rows []render.Row, icons render.Icons) (header string, lines []string) {
	if len(rows) == 0 {
		return "", nil
	}
	// A section's rows have the same columns.
	var columns []render.Column
	for _, column := range rowColumns {
		if slices.ContainsFunc(rows[0].Cells, func(c render.Cell) bool { return c.Column == column }) {
			columns = append(columns, column)
		}
	}
	cells := make([][]string, len(rows)+1)
	for _, column := range columns {
		cells[0] = append(cells[0], columnNames[column])
	}
	for i, r := range rows {
		for _, column := range columns {
			k := slices.IndexFunc(r.Cells, func(c render.Cell) bool { return c.Column == column })
			cell := ""
			if k >= 0 {
				cell = menuCell(r.PR, r.Cells[k], icons)
			}
			cells[i+1] = append(cells[i+1], cell)
		}
	}
	aligned := alignColumns(cells, columns)
	return aligned[0], aligned[1:]
}

// centered are the columns of symbols, centered under their names; a symbol at the left of
// "safe-merge" read as under its first letter. Text columns stay left-aligned.
var centered = []render.Column{render.ColumnDryRun, render.ColumnSafeMerge, render.ColumnReview}

// alignColumns pads cells into columns two spaces apart, the centered ones centered (the
// odd blank after), the others left-aligned; lines have no trailing blanks.
func alignColumns(cells [][]string, columns []render.Column) []string {
	widths := make([]int, len(columns))
	for _, row := range cells {
		for i, c := range row {
			widths[i] = max(widths[i], ansi.StringWidth(c))
		}
	}
	lines := make([]string, len(cells))
	for k, row := range cells {
		var line strings.Builder
		for i, c := range row {
			gap := widths[i] - ansi.StringWidth(c)
			left := 0
			if slices.Contains(centered, columns[i]) {
				left = gap / 2
			}
			if i > 0 {
				line.WriteString("  ")
			}
			line.WriteString(strings.Repeat(" ", left) + c + strings.Repeat(" ", gap-left))
		}
		lines[k] = strings.TrimRight(line.String(), " ")
	}
	return lines
}

// menuCell is a cell as plain text, cut for the menu.
func menuCell(pr model.PR, c render.Cell, icons render.Icons) string {
	switch c.Column {
	case render.ColumnTitle:
		c.Max = titleWidth
	case render.ColumnReason:
		c.Max = rowReasonWidth
	case render.ColumnDryRun:
		if !pr.Release {
			return ansi.Strip(render.RunSymbol(pr.DryRun, icons))
		}
	case render.ColumnSafeMerge:
		if !pr.Release {
			return ansi.Strip(render.RunSymbol(pr.SafeMerge, icons))
		}
	}
	return ansi.Strip(c.Render(false))
}

// legend is the column header's tooltip: what the rows' symbols mean.
func legend(i render.Icons) string {
	return fmt.Sprintf("Runs: %s none, %s requested, %s no response, %s accepted, %s running, %s passed, %s failed, "+
		"%s rejected, %s cancelled; %s before one: older than the last push; QG: a release branch's quality gate. "+
		"Reviews: 1/2 means 1 of 2 reviewers approved; code owners %s approved, %s approval missing, %s unknown",
		i.RunNone, i.RunRequested, i.RunNoResponse, i.RunAccepted, i.RunRunning, i.RunPassed, i.RunFailed,
		i.RunRejected, i.RunCancelled, i.Outdated, i.OwnersOK, i.OwnersMissing, i.OwnersUnknown)
}

// text neutralizes what SwiftBar would read in an item's text: "|" starts the
// parameters, a leading "-" makes a submenu or separator, a newline a new item.
func text(s string) string {
	s = strings.NewReplacer("|", "¦", "\n", " ", "\r", " ").Replace(s)
	if strings.HasPrefix(strings.TrimLeft(s, " "), "-") {
		s = "\u200b" + s
	}
	return s
}

// noAction is the action of an item with a submenu and nothing to do on a click (a
// section's, or a PR's outside SwiftBar). Every such item needs an action: SwiftBar 2.1.1
// patches a changed item in place and, for an item without one, clears the action AppKit
// gave it for its submenu, so the item turns grey and its submenu stays shut until a full
// rebuild (SwiftBar #512, fixed in 2.1.2). "." is the href SwiftBar skips on a click.
const noAction = "href=."

// param quotes a parameter value when it has blanks; SwiftBar takes quoted values.
func param(v string) string {
	v = strings.NewReplacer("\"", "%22", "\n", " ").Replace(v)
	if strings.ContainsAny(v, " \t'") {
		return "\"" + v + "\""
	}
	return v
}

// errorWidth is where an error is cut in the menu; the tooltip has it all.
const errorWidth = 80

func firstLine(err error) string {
	s, _, _ := strings.Cut(err.Error(), "\n")
	return ansi.Truncate(s, errorWidth, "...")
}

// errorParams are an error line's: red, with the whole first line as the tooltip when
// the line cuts it (a config path's "doesn't exist" comes last).
func errorParams(err error) string {
	s, _, _ := strings.Cut(err.Error(), "\n")
	if ansi.StringWidth(s) <= errorWidth {
		return "color=red"
	}
	return "color=red tooltip=" + param(text(s))
}
