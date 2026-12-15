// Package tui is the interactive view of the bare command on a terminal: the rows of
// `list` with a selection, the `show` detail on enter, a filter, and a background
// refresh with a status bar. It renders through internal/render, like the CLI, and
// starts from the cache when that is young enough.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/actions"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/classify"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/config"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/github"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/listing"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/notify"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/render"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/update"
)

// Options are everything the TUI needs from outside; tests substitute them.
type Options struct {
	Config config.Config
	// Render holds the icons, hyperlinks, organization and the sections to show.
	Render render.Options
	// All and WaitingOnMe start the TUI like --all and --waiting-on-me.
	All, WaitingOnMe bool
	// Initial is a snapshot from the cache to show until the first refresh, or nil.
	Initial *listing.Data
	// Fetch gets the sections from GitHub.
	Fetch func(ctx context.Context) (*listing.Data, error)
	// FetchPR gets one PR in full, for the detail of a merged one.
	FetchPR func(ctx context.Context, number int) (*github.PRResponse, error)
	Now     func() time.Time
	// Open opens a URL in the browser.
	Open func(url string) error
	// Post posts a command's text as a comment on the PR and returns the comment's URL;
	// nil never posts.
	Post func(ctx context.Context, number int, text string) (url string, err error)
	// RequestReview requests a review of the PR from the logins, in one request; nil
	// never does.
	RequestReview func(ctx context.Context, number int, logins []string) error
	// FindClone is the local clone to check a PR out in, the one the process runs in.
	FindClone func(ctx context.Context) (dir string, err error)
	// Checkout checks the PR's branch out in the clone dir, on the terminal it's given: the
	// TUI steps aside for it. With either nil nothing is checked out.
	Checkout func(ctx context.Context, dir string, number int, in io.Reader, out, errOut io.Writer) error
	// Demo pretends posts and review requests: nothing is sent (Post and RequestReview
	// aren't called), and the PR shows them as a real send would until the next refresh.
	// It refuses checkouts.
	Demo bool
	// Copy puts text on the system clipboard. When it fails, or is nil, the text goes
	// through the terminal (OSC 52) instead.
	Copy func(text string) error
	// Notifier delivers what changed between two live refreshes; nil for none.
	Notifier *notify.Notifier
	// Start opens this PR's details once it's in the data, 0 for the list. StartCommand
	// then asks to post that command on it, or StartReview opens the review picker on
	// it, once a live refresh shows the PR's state.
	Start        int
	StartCommand *actions.Command
	StartReview  bool
	// CheckUpdate is the newer release than the running binary, if there is one, and
	// whether it's still to announce (once per release, internal/update); nil never
	// checks. It may ask GitHub, so it runs in the background: at the start and after
	// each live refresh, from a cached answer most of the time.
	CheckUpdate func(ctx context.Context) (info update.Info, ok, announce bool)
}

// Run shows the TUI until the user quits or ctx is done.
func Run(ctx context.Context, opts Options, in io.Reader, out io.Writer) error {
	p := tea.NewProgram(New(ctx, opts), tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out))
	_, err := p.Run()
	return err
}

type screen int

const (
	screenList screen = iota
	screenDetail
	screenHelp
)

// reclassifyEvery is how often rows are classified again, so ages keep moving.
const reclassifyEvery = 30 * time.Second

// noteFor is how long a note ("copied …") stays in the status bar.
const noteFor = 4 * time.Second

// refreshCooldown: the refresh key does nothing this soon after a successful refresh.
const refreshCooldown = 5 * time.Second

// Model is the TUI's state. Its methods have pointer receivers; Update returns it.
type Model struct {
	opts Options
	ctx  context.Context
	// bindings maps each bound key to its action (config.Actions).
	bindings map[string]string
	// schedule is tea.Tick; tests stop the clock ticks and the spinner with it.
	schedule func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
	// exec is tea.Exec, which gives the terminal to a command; tests run it on their own.
	exec func(tea.ExecCommand, tea.ExecCallback) tea.Cmd
	// diff is notify.Diff; tests substitute events.
	diff func(prev, next []model.PR) []notify.Event

	width, height int
	now           time.Time

	data         *listing.Data
	fromCache    bool
	prs          []model.PR // data classified at classifiedAt
	classifiedAt time.Time
	// live is the last live refresh classified at its time and settled (notify.Settle),
	// the baseline of the next one's notifications; nil until the first (the cache
	// snapshot never counts). liveAt is when that refresh started.
	live   *notify.Baseline
	liveAt time.Time

	// started: Start's details were opened (or given up on); startCommand waits to be
	// asked, startReview for the picker to open.
	started      bool
	startCommand *actions.Command
	startReview  bool

	// posts are the commands posted since the refresh that started last, per PR.
	posts map[int][]post
	// menu lists the commands for a PR (the actions key); confirm waits for y; picker
	// picks the code owners to request a review from (the requestReview key).
	menu    *menu
	confirm *confirmation
	picker  *picker

	refreshing   bool
	fetchStarted time.Time // when the running or last refresh started
	refreshedAt  time.Time // when the last refresh succeeded
	nextRefresh  time.Time
	err          error // of the last refresh; nil after a success
	rate         github.RateLimit
	rateLimited  bool

	all, waitingOnMe bool
	filter           textinput.Model
	filtering        bool

	blocks   []render.Block // what the list shows: filtered, sorted, fitted to the width
	selected int            // the selected PR's number, 0 for none
	offset   int            // the first list line on screen

	screen   screen
	detail   int // the number of the PR in the detail view
	viewport viewport.Model
	// full holds the merged PRs fetched in full for their detail; loading, the ones on the way.
	full    map[int]*github.PRResponse
	loading map[int]bool

	spinner spinner.Model
	note    string
	noteEnd time.Time

	// release is the newer release, nil for none; checking while CheckUpdate runs.
	release  *update.Info
	checking bool
}

// New is the model of the TUI; Init starts the first refresh.
func New(ctx context.Context, opts Options) *Model {
	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = "filter"
	styles := filter.Styles()
	styles.Cursor.Blink = false
	filter.SetStyles(styles)
	sp := spinner.New(spinner.WithSpinner(spinner.MiniDot))
	if opts.Render.Icons.Name == render.ASCII.Name {
		sp.Spinner = spinner.Line
	}
	bindings := map[string]string{}
	for action, keys := range opts.Config.Keys {
		for _, k := range keys {
			bindings[k] = action
		}
	}
	m := &Model{
		opts:         opts,
		bindings:     bindings,
		posts:        map[int][]post{},
		startCommand: opts.StartCommand,
		startReview:  opts.StartReview,
		ctx:          ctx,
		schedule:     tea.Tick,
		exec:         tea.Exec,
		diff:         notify.Diff,
		now:          opts.Now(),
		all:          opts.All,
		waitingOnMe:  opts.WaitingOnMe,
		filter:       filter,
		viewport:     viewport.New(),
		full:         map[int]*github.PRResponse{},
		loading:      map[int]bool{},
		spinner:      sp,
	}
	if opts.Initial != nil {
		m.data, m.fromCache = opts.Initial, true
		m.reclassify()
	}
	return m
}

type (
	tickMsg    struct{}
	fetchedMsg struct {
		data *listing.Data
		err  error
	}
	detailMsg struct {
		number int
		resp   *github.PRResponse
		err    error
	}
	noteMsg    string
	releaseMsg struct {
		info         update.Info
		ok, announce bool
	}
	copyMsg struct {
		text string
		err  error
	}
)

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.tick(), m.refresh(), m.openStart(false), m.checkUpdate())
}

// checkUpdate looks for a newer release in the background, unless a check is running.
func (m *Model) checkUpdate() tea.Cmd {
	check, ctx := m.opts.CheckUpdate, m.ctx
	if check == nil || m.checking {
		return nil
	}
	m.checking = true
	return func() tea.Msg {
		info, ok, announce := check(ctx)
		return releaseMsg{info: info, ok: ok, announce: announce}
	}
}

// onRelease shows the newer release on its line above the status bar, and announces it
// through the notifier when it's new (with no note: its line already says it).
func (m *Model) onRelease(msg releaseMsg) tea.Cmd {
	m.checking, m.release = false, nil
	if msg.ok {
		m.release = &msg.info
	}
	// The line takes a row from the body or gives it back.
	m.updateDetail()
	m.updateHelp()
	if !msg.ok {
		return nil
	}
	ev, ok := msg.info.Event()
	if !msg.announce || !ok || m.opts.Notifier == nil {
		return nil
	}
	return m.send(m.opts.Notifier.Enabled([]notify.Event{ev}))
}

// openStart opens Start's details once the PR is in the data (giving up after a live
// refresh without it), and asks StartCommand's question after a live refresh, if the
// details are still what's shown.
func (m *Model) openStart(live bool) tea.Cmd {
	var cmd tea.Cmd
	if n := m.opts.Start; n != 0 && !m.started && m.data != nil {
		if slices.ContainsFunc(m.prs, func(pr model.PR) bool { return pr.Number == n }) {
			m.started = true
			cmd = m.openDetail(n)
		} else if live {
			m.started, m.startCommand, m.startReview = true, nil, false
			m.setNote(fmt.Sprintf("#%d isn't in the list", n))
		}
	}
	if c := m.startCommand; c != nil && live && m.started {
		m.startCommand = nil
		if m.screen == screenDetail && m.detail == m.opts.Start {
			m.ask(*c)
		}
	}
	if m.startReview && live && m.started {
		m.startReview = false
		if m.screen == screenDetail && m.detail == m.opts.Start {
			m.openPicker()
		}
	}
	return cmd
}

func (m *Model) tick() tea.Cmd {
	return m.schedule(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// refresh starts a fetch unless one is running.
func (m *Model) refresh() tea.Cmd {
	if m.refreshing {
		return nil
	}
	spin := m.spin()
	m.refreshing, m.fetchStarted = true, m.opts.Now()
	fetch, ctx := m.opts.Fetch, m.ctx
	return tea.Batch(spin, func() tea.Msg {
		data, err := fetch(ctx)
		return fetchedMsg{data: data, err: err}
	})
}

// spin starts the spinner; its ticks stop once nothing is loading.
func (m *Model) spin() tea.Cmd {
	if m.busy() {
		return nil // already spinning
	}
	return m.schedule(m.spinner.Spinner.FPS, func(time.Time) tea.Msg { return m.spinner.Tick() })
}

func (m *Model) busy() bool { return m.refreshing || len(m.loading) > 0 }

// Update handles a message, then scrolls the list to keep the selection on screen.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.update(msg)
	m.scroll()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.rebuild()
		m.updateHelp()
		return nil
	case tickMsg:
		return m.onTick()
	case spinner.TickMsg:
		if !m.busy() {
			return nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return cmd
	case fetchedMsg:
		return m.onFetched(msg)
	case detailMsg:
		delete(m.loading, msg.number)
		if msg.err != nil {
			m.setNote("couldn't load #" + strconv.Itoa(msg.number) + ": " + shortError(msg.err))
		} else {
			m.full[msg.number] = msg.resp
		}
		m.updateDetail()
		return nil
	case noteMsg:
		m.setNote(string(msg))
		return nil
	case releaseMsg:
		return m.onRelease(msg)
	case postedMsg:
		m.onPosted(msg)
		return nil
	case reviewRequestedMsg:
		m.onReviewRequested(msg)
		return nil
	case cloneMsg:
		m.onClone(msg)
		return nil
	case checkedOutMsg:
		m.onCheckedOut(msg)
		return nil
	case copyMsg:
		m.setNote("copied " + msg.text)
		if msg.err != nil {
			return tea.SetClipboard(msg.text)
		}
		return nil
	case tea.KeyPressMsg:
		return m.onKey(msg)
	}
	if m.filtering {
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) onTick() tea.Cmd {
	m.now = m.opts.Now()
	if m.note != "" && !m.now.Before(m.noteEnd) {
		m.note = ""
	}
	if m.data != nil && m.now.Sub(m.classifiedAt) >= reclassifyEvery {
		m.reclassify()
	}
	cmds := []tea.Cmd{m.tick()}
	if !m.refreshing && !m.nextRefresh.IsZero() && !m.now.Before(m.nextRefresh) {
		cmds = append(cmds, m.refresh())
	}
	return tea.Batch(cmds...)
}

func (m *Model) onFetched(msg fetchedMsg) tea.Cmd {
	m.now = m.opts.Now()
	m.refreshing = false
	m.nextRefresh = m.now.Add(time.Duration(m.opts.Config.Refresh))
	if msg.err != nil {
		m.err = msg.err
		m.rateLimited = isRateLimit(msg.err)
		return nil
	}
	m.err, m.rateLimited = nil, false
	msg.data.FetchedAt, m.refreshedAt = m.now, m.now
	m.data, m.fromCache, m.rate = msg.data, false, msg.data.RateLimit
	own := m.postedSince(m.liveAt)
	m.forgetPosts(m.fetchStarted)
	m.reclassify()
	var prev notify.Baseline
	first := m.live == nil
	if !first {
		prev = *m.live
	}
	rows, live := notify.Settle(prev, m.prs, m.classifiedAt.Add(-listing.MergedWindow))
	m.live, m.liveAt = &live, m.fetchStarted
	start := tea.Batch(m.openStart(true), m.checkUpdate())
	if first || m.opts.Notifier == nil {
		return start
	}
	// A PR becoming my move right after I posted on it is my own doing, not news.
	events := slices.DeleteFunc(m.diff(prev.PRs, rows), func(e notify.Event) bool { return e.Kind == notify.MyMove && own[e.Number] })
	return tea.Batch(start, m.deliver(m.opts.Notifier.Enabled(events)))
}

// deliver names the first event in the status bar and sends them all (send).
func (m *Model) deliver(events []notify.Event) tea.Cmd {
	if len(events) == 0 {
		return nil
	}
	note := events[0].Title
	if len(events) > 1 {
		note += fmt.Sprintf(" (+%d more)", len(events)-1)
	}
	m.setNote(note)
	return m.send(events)
}

// send writes the terminal notifications and runs the command per event in the
// background.
func (m *Model) send(events []notify.Event) tea.Cmd {
	n := m.opts.Notifier
	var cmds []tea.Cmd
	if s := n.Escapes(events); s != "" {
		cmds = append(cmds, tea.Raw(s))
	}
	if n.HasCommand() {
		for _, e := range events {
			ctx := m.ctx
			cmds = append(cmds, func() tea.Msg {
				if err := n.Run(ctx, e); err != nil {
					return noteMsg("notify command failed: " + shortError(err))
				}
				return nil
			})
		}
	}
	return tea.Batch(cmds...)
}

// reclassify classifies the data with the current clock and rebuilds the screen. The
// runs posted since the data was fetched show as requested.
func (m *Model) reclassify() {
	requests := map[int]listing.ReviewRequests{}
	for n, posts := range m.posts {
		for _, p := range posts {
			if p.reviewers != nil {
				rq := requests[n]
				rq.Logins, rq.At = append(rq.Logins, p.reviewers...), p.at
				requests[n] = rq
			}
		}
	}
	m.prs = m.data.WithReviewRequests(requests).Classify(m.opts.Config, m.now)
	for i, pr := range m.prs {
		for _, p := range m.posts[pr.Number] {
			if p.reviewers == nil {
				m.prs[i] = actions.Requested(p.cmd, m.prs[i], p.url, p.at)
			}
		}
	}
	m.classifiedAt = m.now
	m.rebuild()
}

// rebuild applies --all, --waiting-on-me and the filter, then fits the rows to the width,
// keeping the selected PR selected while it's still shown.
func (m *Model) rebuild() {
	if m.data == nil {
		return
	}
	prs, hidden := listing.Filter(m.prs, m.all, m.waitingOnMe)
	if q := strings.ToLower(strings.TrimSpace(m.filter.Value())); q != "" {
		var kept []model.PR
		for _, pr := range prs {
			if matches(render.NewRow(pr, m.opts.Render.Icons), q) {
				kept = append(kept, pr)
			}
		}
		prs = kept
	}
	opts := m.opts.Render
	opts.Hidden = hidden
	m.blocks = render.Blocks(prs, opts)
	for i := range m.blocks {
		fit(m.blocks[i].Rows, m.width)
	}
	rows := m.rows()
	if len(rows) == 0 {
		m.selected = 0
	} else if indexOf(rows, m.selected) < 0 {
		m.selected = rows[0].PR.Number
	}
	m.updateDetail()
}

// matches reports whether any cell of the row contains q (lower case).
func matches(row render.Row, q string) bool {
	for _, c := range row.Cells {
		if strings.Contains(strings.ToLower(c.Text()), q) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(row.PR.Title), q)
}

// rows is every shown row, in screen order.
func (m *Model) rows() []render.Row {
	var rows []render.Row
	for _, b := range m.blocks {
		rows = append(rows, b.Rows...)
	}
	return rows
}

func indexOf(rows []render.Row, number int) int {
	for i, r := range rows {
		if r.PR.Number == number {
			return i
		}
	}
	return -1
}

// current is the selected PR in the list, or the one in the detail view.
func (m *Model) current() (model.PR, bool) {
	number := m.selected
	if m.screen == screenDetail {
		return m.detailPR()
	}
	for _, r := range m.rows() {
		if r.PR.Number == number {
			return r.PR, true
		}
	}
	return model.PR{}, false
}

// detailPR is the PR of the detail view: its row, or the full fetch of a merged one.
func (m *Model) detailPR() (model.PR, bool) {
	if resp, ok := m.full[m.detail]; ok {
		c := &classify.Classifier{Config: m.opts.Config, Viewer: resp.Viewer.Login, Now: m.now}
		return c.Show(resp.Repository.PullRequest), true
	}
	for _, pr := range m.prs {
		if pr.Number == m.detail {
			return pr, true
		}
	}
	return model.PR{}, false
}

func (m *Model) setNote(s string) {
	m.note, m.noteEnd = s, m.opts.Now().Add(noteFor)
}

func (m *Model) onKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		return tea.Quit
	}
	if m.filtering {
		return m.onFilterKey(msg)
	}
	switch {
	case m.confirm != nil:
		return m.onConfirmKey(key)
	case m.menu != nil:
		return m.onMenuKey(key)
	case m.picker != nil:
		return m.onPickerKey(key)
	}
	action := m.bindings[key]
	if c, ok := commandOf(action); ok && m.screen != screenHelp {
		m.ask(c)
		return nil
	}
	switch action {
	case "requestReview":
		if m.screen != screenHelp {
			m.openPicker()
		}
		return nil
	case "actions":
		if m.screen != screenHelp {
			m.openMenu()
		}
		return nil
	case "quit":
		return tea.Quit
	case "help":
		if m.screen == screenHelp {
			m.screen = screenList
		} else {
			m.openHelp()
		}
		return nil
	case "refresh":
		return m.refreshKey()
	}
	switch m.screen {
	case screenHelp:
		if action == "back" {
			m.screen = screenList
		} else {
			m.scrollView(action)
		}
		return nil
	case screenDetail:
		return m.onDetailKey(action)
	case screenList:
		return m.onListKey(action)
	}
	return nil
}

// refreshKey refreshes unless a refresh is running or one just succeeded: a retry after
// a failure goes through at once.
func (m *Model) refreshKey() tea.Cmd {
	now := m.opts.Now()
	switch {
	case m.refreshing:
		m.setNote("already refreshing")
		return nil
	case m.err == nil && !m.refreshedAt.IsZero() && now.Sub(m.refreshedAt) < refreshCooldown:
		m.setNote("refreshed " + agoSeconds(now, m.refreshedAt))
		return nil
	}
	return m.refresh()
}

// agoSeconds is "2s ago", for the cooldown's hint.
func agoSeconds(now, t time.Time) string {
	return strconv.Itoa(int(now.Sub(t)/time.Second)) + "s ago"
}

// onFilterKey edits the filter: enter (or moving the selection) keeps it, esc clears it.
func (m *Model) onFilterKey(msg tea.KeyPressMsg) tea.Cmd {
	switch key := msg.String(); {
	case key == "esc":
		m.filtering = false
		m.filter.Blur()
		m.filter.SetValue("")
	case key == "enter" || key == "up" || key == "down" || key == "tab":
		m.filtering = false
		m.filter.Blur()
	default:
		var cmd tea.Cmd
		m.filter, cmd = m.filter.Update(msg)
		m.rebuild()
		return cmd
	}
	m.rebuild()
	return nil
}

func (m *Model) onListKey(action string) tea.Cmd {
	rows := m.rows()
	i := indexOf(rows, m.selected)
	switch action {
	case "up":
		m.selectRow(rows, i-1)
	case "down":
		m.selectRow(rows, i+1)
	case "pageUp":
		m.selectRow(rows, i-m.bodyHeight())
	case "pageDown":
		m.selectRow(rows, i+m.bodyHeight())
	case "first":
		m.selectRow(rows, 0)
	case "last":
		m.selectRow(rows, len(rows)-1)
	case "nextSection":
		m.focusSection(1)
	case "previousSection":
		m.focusSection(-1)
	case "all":
		m.all = !m.all
		m.rebuild()
	case "filter":
		m.filtering = true
		m.rebuild()
		return m.filter.Focus()
	case "back":
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.rebuild()
		}
	case "details":
		if m.selected != 0 {
			return m.openDetail(m.selected)
		}
	default:
		return m.onPRKey(action)
	}
	return nil
}

func (m *Model) selectRow(rows []render.Row, i int) {
	if len(rows) == 0 {
		return
	}
	m.selected = rows[max(0, min(i, len(rows)-1))].PR.Number
}

// focusSection selects the first row of the next (dir 1) or previous (-1) section with rows.
func (m *Model) focusSection(dir int) {
	current := 0
	for i, b := range m.blocks {
		if indexOf(b.Rows, m.selected) >= 0 {
			current = i
		}
	}
	for step := 1; step <= len(m.blocks); step++ {
		b := m.blocks[((current+dir*step)%len(m.blocks)+len(m.blocks))%len(m.blocks)]
		if len(b.Rows) > 0 {
			m.selected = b.Rows[0].PR.Number
			return
		}
	}
}

func (m *Model) openDetail(number int) tea.Cmd {
	m.screen, m.detail = screenDetail, number
	m.viewport.SetYOffset(0)
	m.updateDetail()
	pr, ok := m.detailPR()
	if !ok || pr.Section != model.SectionMerged || m.opts.FetchPR == nil || m.loading[number] {
		return nil
	}
	// A merged row comes from the search; its detail needs the PR in full.
	spin := m.spin()
	m.loading[number] = true
	fetch, ctx := m.opts.FetchPR, m.ctx
	return tea.Batch(spin, func() tea.Msg {
		resp, err := fetch(ctx, number)
		return detailMsg{number: number, resp: resp, err: err}
	})
}

// onDetailKey scrolls the details with the list's movement keys.
func (m *Model) onDetailKey(action string) tea.Cmd {
	switch {
	case action == "back":
		m.screen = screenList
	case m.scrollView(action):
	default:
		return m.onPRKey(action)
	}
	return nil
}

// scrollView moves the viewport of the details or the help by a movement action, and
// reports whether action was one.
func (m *Model) scrollView(action string) bool {
	switch action {
	case "up":
		m.viewport.ScrollUp(1)
	case "down":
		m.viewport.ScrollDown(1)
	case "pageUp":
		m.viewport.PageUp()
	case "pageDown":
		m.viewport.PageDown()
	case "first":
		m.viewport.GotoTop()
	case "last":
		m.viewport.GotoBottom()
	default:
		return false
	}
	return true
}

// openHelp shows the help, scrolled to its top.
func (m *Model) openHelp() {
	m.screen = screenHelp
	m.updateHelp()
	m.viewport.GotoTop()
}

// onPRKey handles the actions on the current PR: open it, open its build, copy its URL or
// its branch name, check the branch out.
func (m *Model) onPRKey(action string) tea.Cmd {
	pr, ok := m.current()
	if !ok {
		return nil
	}
	switch action {
	case "open":
		return m.open(pr.URL)
	case "build":
		if url := buildLink(pr); url != "" {
			return m.open(url)
		}
		m.setNote("#" + strconv.Itoa(pr.Number) + " has no build")
	case "copy":
		return m.copy(pr.URL)
	case "copyBranch":
		if pr.Branch == "" {
			m.setNote("#" + strconv.Itoa(pr.Number) + " has no branch")
			return nil
		}
		return m.copy(pr.Branch)
	case "checkout":
		return m.findClone(pr)
	}
	return nil
}

// copy puts text on the clipboard, or through the terminal (OSC 52) when that fails.
func (m *Model) copy(text string) tea.Cmd {
	copyText := m.opts.Copy
	if copyText == nil {
		return func() tea.Msg { return copyMsg{text: text, err: errors.ErrUnsupported} }
	}
	return func() tea.Msg { return copyMsg{text: text, err: copyText(text)} }
}

func (m *Model) open(url string) tea.Cmd {
	open := m.opts.Open
	return func() tea.Msg {
		if err := open(url); err != nil {
			return noteMsg("couldn't open " + url + ": " + shortError(err))
		}
		return noteMsg("opened " + url)
	}
}

// buildLink is the page of the PR's newest run: its build, or its comment before a build
// exists; on a release branch with no such run, its quality gate's build.
func buildLink(pr model.PR) string {
	for _, run := range pr.Runs {
		if link := run.Link(); link != "" {
			return link
		}
	}
	if pr.Release {
		return pr.QualityGate.BuildURL
	}
	return ""
}

// isRateLimit reports whether GitHub refused a request for the rate limit.
func isRateLimit(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "rate limit") || strings.Contains(s, "ratelimit")
}

// shortError is the first line of an error without the request in front of it
// (`Post "https://…": `), cut to 60 columns.
func shortError(err error) string {
	s, _, _ := strings.Cut(err.Error(), "\n")
	if strings.HasPrefix(s, "Post \"") || strings.HasPrefix(s, "Get \"") {
		if _, rest, ok := strings.Cut(s, "\": "); ok {
			s = rest
		}
	}
	return ansi.Truncate(s, 60, "...")
}
