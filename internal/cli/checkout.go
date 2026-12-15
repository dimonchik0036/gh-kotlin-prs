package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/dimonchik0036/gh-kotlin-prs/internal/checkout"
	"github.com/dimonchik0036/gh-kotlin-prs/internal/config"
)

// errDemoCheckout refuses a checkout in demo mode: its PRs are fixtures.
var errDemoCheckout = errors.New("not checked out: demo mode's PRs don't exist")

func newCheckoutCommand(e env, global *globalOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "checkout <number>",
		Short: "Check a PR's branch out in the clone you're in",
		Long: "Checks the PR's branch out with `gh pr checkout`, in the clone or worktree of the repository (config " +
			"`repo`) that the current folder is in; anywhere else it refuses. Nothing is forced: when local changes " +
			"are in the way or the local branch diverged, git says so and leaves them alone.",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageError{errors.New("checkout takes exactly one PR number")}
			}
			if _, err := parseNumber(args[0]); err != nil {
				return usageError{err}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			n, _ := parseNumber(args[0])
			return runCheckout(cmd.Context(), e, *global, n)
		},
	}
}

func runCheckout(ctx context.Context, e env, global globalOptions, number int) error {
	cfg, _, err := prepare(e, global, "table")
	if err != nil {
		return err
	}
	if e.demo {
		return errDemoCheckout
	}
	dir, err := e.findClone(ctx, cfg.Repo)
	if err != nil {
		return err
	}
	pr, err := e.prIn(dir, cfg, number)
	if err != nil {
		return err
	}
	if err := e.checkout(ctx, pr, e.stdin, e.stdout, e.stderr); err != nil {
		return err
	}
	writef(e.stdout, "checked out #%d in %s\n", number, dir)
	return nil
}

// prIn is PR number to check out in the clone dir.
func (e env) prIn(dir string, cfg config.Config, number int) (checkout.PR, error) {
	gh, err := e.lookGH()
	return checkout.PR{GH: gh, Dir: dir, Repo: cfg.Repo, Number: number}, err
}
