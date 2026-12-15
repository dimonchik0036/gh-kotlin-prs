// Package checkout checks a PR's branch out in the local clone the tool runs in, with
// git and `gh pr checkout`. It writes nothing to GitHub.
package checkout

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// FindClone is the top folder of the clone (or worktree) of repo, owner/name, that the
// current folder is in. It fails outside one: gh would fetch repo into whatever
// repository it runs in.
func FindClone(ctx context.Context, repo string) (string, error) { return findClone(ctx, "", repo) }

// findClone is FindClone from the folder from, "" for the current one.
func findClone(ctx context.Context, from, repo string) (string, error) {
	top, err := git(ctx, from, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("not in a clone of %s: %w", repo, err)
	}
	dir := filepath.FromSlash(strings.TrimRight(top, "\r\n"))
	remotes, err := git(ctx, from, "remote", "-v")
	if err != nil {
		return "", fmt.Errorf("the remotes of %s: %w", dir, err)
	}
	if !hasRemote(remotes, repo) {
		return "", fmt.Errorf("%s has no remote for %s", dir, repo)
	}
	return dir, nil
}

// git is the output of a git command run in dir; its error is git's own message.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if msg, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n"); msg != "" {
			return "", errors.New(strings.TrimPrefix(strings.TrimRight(msg, "\r"), "fatal: "))
		}
	}
	return string(out), err
}

// hasRemote reports whether a fetch URL in the output of `git remote -v`
// ("<name>\t<url> (fetch)") is repo's.
func hasRemote(remotes, repo string) bool {
	for line := range strings.Lines(remotes) {
		_, remote, _ := strings.Cut(line, "\t")
		if url, _, ok := strings.Cut(remote, " (fetch)"); ok && isRepo(url, repo) {
			return true
		}
	}
	return false
}

// isRepo reports whether a remote's URL ends in repo. The host isn't compared: it may be
// an alias of the user's ssh config.
func isRepo(url, repo string) bool {
	url = strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	parts := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == ':' })
	return len(parts) >= 2 && strings.EqualFold(strings.Join(parts[len(parts)-2:], "/"), repo)
}

// PR is a PR of Repo (owner/name) to check out in the clone Dir, with the gh at GH.
type PR struct {
	GH, Dir, Repo string
	Number        int
}

// Run checks the PR's branch out with `gh pr checkout`, which knows forks, tracking and
// existing local branches. It never forces: what git refuses (local changes in the way,
// a branch that diverged or is checked out in another worktree) stays as it is. gh gets
// the terminal as it is, for git's progress and its questions (a passphrase, say).
func Run(ctx context.Context, pr PR, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.CommandContext(ctx, pr.GH, "pr", "checkout", strconv.Itoa(pr.Number), "--repo", pr.Repo)
	cmd.Dir = pr.Dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("gh pr checkout %d: %w", pr.Number, err)
	}
	return nil
}
