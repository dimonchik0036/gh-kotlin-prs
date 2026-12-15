package tui

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/model"
)

type (
	// cloneMsg is the clone to check pr out in, or why there's none.
	cloneMsg struct {
		pr  model.PR
		dir string
		err error
	}
	checkedOutMsg struct {
		number int
		dir    string
		err    error
	}
)

// findClone looks for the clone to check pr out in; onClone then asks.
func (m *Model) findClone(pr model.PR) tea.Cmd {
	switch {
	case m.opts.Demo:
		m.setNote("not checked out: demo mode's PRs don't exist")
		return nil
	case m.opts.FindClone == nil || m.opts.Checkout == nil:
		m.setNote("not checked out: nothing to check out with")
		return nil
	}
	find, ctx := m.opts.FindClone, m.ctx
	return func() tea.Msg {
		dir, err := find(ctx)
		return cloneMsg{pr: pr, dir: dir, err: err}
	}
}

// onClone asks to confirm the checkout, unless the user went on to something else.
func (m *Model) onClone(msg cloneMsg) {
	if msg.err != nil {
		m.setNote("not checked out: " + msg.err.Error())
		return
	}
	pr, ok := m.current()
	if !ok || pr.Number != msg.pr.Number || m.screen == screenHelp || m.filtering ||
		m.confirm != nil || m.menu != nil || m.picker != nil {
		return
	}
	m.confirm = &confirmation{pr: msg.pr, clone: msg.dir}
}

// checkoutPrompt is the checkout's question in width columns: a long folder is cut at its
// start, then a long branch at its end.
func checkoutPrompt(c *confirmation, width int, ellipsis string) string {
	prompt := func(branch, dir string) string {
		return fmt.Sprintf("Check out %s of #%d in %s? [y/N]", branch, c.pr.Number, dir)
	}
	branch, dir := cmp.Or(c.pr.Branch, "the branch"), c.clone
	room := width - ansi.StringWidth(prompt("", ""))
	if over := ansi.StringWidth(dir) - max(room-ansi.StringWidth(branch), 20); over > 0 {
		dir = ansi.TruncateLeft(dir, over+ansi.StringWidth(ellipsis), ellipsis)
	}
	return prompt(ansi.Truncate(branch, max(room-ansi.StringWidth(dir), 10), ellipsis), dir)
}

// checkOut gives the terminal to the checkout and takes it back after.
func (m *Model) checkOut(c *confirmation) tea.Cmd {
	checkout, ctx := m.opts.Checkout, m.ctx
	run := func(in io.Reader, out, errOut io.Writer) error {
		return checkout(ctx, c.clone, c.pr.Number, in, out, errOut)
	}
	return m.exec(&terminalCommand{ctx: ctx, run: run}, func(err error) tea.Msg {
		return checkedOutMsg{number: c.pr.Number, dir: c.clone, err: err}
	})
}

func (m *Model) onCheckedOut(msg checkedOutMsg) {
	if msg.err != nil {
		m.setNote(fmt.Sprintf("%s couldn't check out #%d: %s", m.opts.Render.Icons.RunFailed, msg.number, shortError(msg.err)))
		return
	}
	m.setNote(fmt.Sprintf("checked out #%d in %s", msg.number, msg.dir))
}

// terminalCommand runs on the terminal in place of the TUI (tea.ExecCommand). After a
// failure it waits for enter: the TUI's screen would hide why.
type terminalCommand struct {
	ctx         context.Context
	run         func(in io.Reader, out, errOut io.Writer) error
	in          io.Reader
	out, errOut io.Writer
}

func (c *terminalCommand) SetStdin(r io.Reader)  { c.in = r }
func (c *terminalCommand) SetStdout(w io.Writer) { c.out = w }
func (c *terminalCommand) SetStderr(w io.Writer) { c.errOut = w }

// Run runs the command.
func (c *terminalCommand) Run() error {
	err := c.run(c.in, c.out, c.errOut)
	if err != nil && c.ctx.Err() == nil {
		_, _ = fmt.Fprintf(c.errOut, "\n%v\nPress enter to go back to the interactive view. ", err)
		_, _ = bufio.NewReader(c.in).ReadString('\n')
	}
	return err
}
