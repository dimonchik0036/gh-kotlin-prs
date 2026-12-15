# gh-kotlin-prs

A `gh` extension that shows the open [JetBrains/kotlin](https://github.com/JetBrains/kotlin) PRs you're involved in:
their dry-run / safe-merge status, where the review stands, and who has the next move. See [SPEC.md](SPEC.md).

![The interactive view: moving the selection, a PR's details, the filter, --all and the help](docs/images/demo.gif)

`gh kotlin-prs list` and `show` print the same rows and details as plain text. The recording uses the anonymized test
fixtures (`scripts/screenshots.sh`).

## Install

```sh
gh extension install dimonchik0036/gh-kotlin-prs
gh extension upgrade kotlin-prs   # later updates
gh alias set kp kotlin-prs        # optional short alias
```

After that, `gh kp` works in place of `gh kotlin-prs` in every command below, e.g. `gh kp`, `gh kp list`.

It needs `gh` logged in (`gh auth login`): the extension uses gh's authentication and never stores the token. For a specific
version, add `--pin vX.Y.Z` to the install.

## Usage

```sh
gh kotlin-prs                 # the interactive view on a terminal (? for its keys), `list` otherwise
gh kotlin-prs list            # Mine (with the bots' PRs you answer for), Review, Team requests, Merged in the last 24h
gh kotlin-prs list --mine     # only your PRs (and the recently merged ones)
gh kotlin-prs list --review --waiting-on-me
gh kotlin-prs list --all      # also reviews not waiting on you and drafts
gh kotlin-prs list --no-teams --no-merged
gh kotlin-prs list --format json   # the model with "version": 1
gh kotlin-prs show <number>   # reviewers, code owners, runs, threads and all reasons
gh kotlin-prs checkout <number>   # its branch, in the clone you're in
```

`checkout` runs `gh pr checkout` in the clone or worktree of the repository that the current folder is in, and refuses
anywhere else. It forces nothing: when your local changes are in the way, or the local branch diverged or is checked out in
another worktree, git says so and leaves everything as it is. It writes nothing to GitHub.

### Commands

`run` posts one of the bot's commands on a PR of yours, as a regular comment, after showing it and asking:

```sh
gh kotlin-prs run 90006 dry-run        # /dry-run; also dry-run-retry, safe-merge, cancel-coordinator, fixup, codeowners,
                                       # test-public, review, request-super-approvers, cancel-super-approvers
gh kotlin-prs run 90006 safe-merge --yes
```

It refuses what the bot would refuse or what makes no sense now: someone else's PR, a closed one, a second
dry-run or safe-merge while one is requested or running, a safe-merge on a draft or before approval,
`cancel-coordinator` with nothing running, `codeowners` while its check is green, a dry-run or safe-merge on a
release branch, `test-public` while a release branch's Aggregate runs, the super approvers' commands on a release
branch, a request while they already decide the code owners or a cancel while they don't. Without a terminal it needs `--yes`. The interactive view posts the same commands (below).

`run <number> request-review` requests a review from code owners, only people of the bot's code-owners table, never a
team, in one request:

```sh
gh kotlin-prs run 90006 request-review                      # the ones to re-request
gh kotlin-prs run 90006 request-review bob_user carol_user  # anyone of the table
```

Without logins it asks the ones to re-request; when there are none, as on a first assignment, it lists the code owners
per rule to pick from. Posting commands and requesting reviews are the only things the tool ever writes to GitHub.

### Interactive view

On a terminal, `gh kotlin-prs` (with the same section flags as `list`) shows the same rows with a selection, refreshes
them in the background every 3 minutes (config `refresh`), and keeps the ages moving in between. It starts from the
cache when the last fetch is at most 30 minutes old (config `startupMaxAge`), else it waits for GitHub.

```
j/k, up/down  select            enter  details (esc: back)     o  open the PR       r  refresh now
tab           next section      /      filter                  b  open its build    ?  help and symbols
a             toggle --all      g/G    first / last            y  copy its URL      q  quit
B             check its branch out in the clone you're in         Y  copy its branch
x             commands for it: D dry-run, R dry-run --retry, M safe-merge, C cancel-coordinator, F fixup, O codeowners,
              T test-public, V review, S request-super-approvers, U cancel-super-approvers
A             request a review from code owners
```

`A` opens a tree of the PR's code-owner rules with the people who may be asked: the rules that need you (nobody asked
yet, or someone to re-request) open, the others collapsed with who approved or was asked. `space` picks a person, in
every rule they own; `←`/`→` collapse and expand a rule; `enter` asks `Request a review of #90006 from … ? [y/N]`, and
`y` requests it from everyone picked, in one request, even if some rules stay uncovered (any other key goes back to the
picks); `esc` (the `back` keys) cancels. A re-request starts with the people to re-request picked. The status bar
hints `A re-request` or `A assign reviewers` on a PR that needs it, and `x` lists "request review…" on your open PRs.

![Requesting a review: the status bar hints the key; the tree of a PR's code-owner rules with the unassigned ones open
and a re-request picked; a person picked in the two rules they own, a rule collapsed and expanded, someone of the third
rule; the y/N question, then the PR waiting on them](docs/images/request-review.gif)

`B` asks `Check out … of #90006 in <the clone's folder>? [y/N]`. On `y` the view steps aside for git, whose progress and
questions (a passphrase, say) you see, and comes back when it's done, after a failure once you press enter. Start the view
in a clone of the repository to use it.

`gh kotlin-prs --pr 90006` opens it on that PR's details, and `--pr 90006 --post dry-run` also asks to post that
command there, once the PR's state is fresh (`--post request-review` opens the review tree). A command asks `Post /dry-run to #90006 (…)? [y/N]` first; only `y` posts. The row then shows the run as requested
until the next refresh shows what the bot made of it.

`keys` in the config rebinds them by action (`keys: {copy: c, refresh: [r, F5]}`; `?` and `config` list the actions);
a key bound twice is an error. `r` does nothing while a refresh runs or for 5 seconds after one, except to retry a
failed one. The status bar says when the data was fetched and when the next refresh is due, keeps the last data on screen when a
refresh fails, and warns when less than a tenth of the hourly API budget is left. In a pipe, or with
`--format json`, the bare command prints `list` as before.

### Notifications

The interactive view, while it runs, and the [menu-bar plugin](#menu-bar-swiftbar) notify you of what changed between
two refreshes: a dry-run or safe-merge of yours passed, failed or was rejected, a PR became your move, a PR ready to
merge got the last review it still waited for, changes were requested, your review was requested, a PR of yours was
merged. Nothing is sent for what was already there when they
started. They also tell you once when a new release of gh-kotlin-prs is out (`update`).

Each delivers through its own channel, and both also run your command:

- the interactive view: the terminal, where it's known to support that (iTerm2, WezTerm, Ghostty, kitty, foot,
  rxvt-unicode; `notify.terminal`, `none` for nothing), and optionally the bell (`notify.bell: true`);
- the plugin: SwiftBar's notification (`notify.swiftbar`, on by default);
- both: any command you like (`notify.command`, empty by default, with `notify.timeout`), whatever the channels are
  set to. Its arguments get `{title}`, `{body}` and `{url}`, its stdin the event as JSON.

`notify.events` picks the events for all of them.

```yaml
notify:
  command: [terminal-notifier, -title, "{title}", -message, "{body}", -open, "{url}"]   # macOS
  # command: [notify-send, "{title}", "{body}"]                                         # Linux
```

`--debug` prints the GraphQL cost of each request to stderr, or the cache entry that answered it (not in the
interactive view).

Every fetch is kept in `~/.cache/gh-kotlin-prs/` (`$XDG_CACHE_HOME`), and `--max-age` lets `list` and `show` use it
instead of asking GitHub while it's young enough. The ages ("failed 2h ago") are still computed from the current time.
By default, or with `--max-age 0`, they always fetch:

```sh
gh kotlin-prs list --max-age 5m   # at most one fetch every 5 minutes, e.g. from a shell prompt or a status bar
```

The cache is safe to delete at any time; files not written for 3 days are dropped on their own.

On a terminal, PR numbers, issue IDs, the DR / SM cells and the reasons are clickable (OSC 8 hyperlinks): a reason
opens its build, the bot's reply, the review or the thread; `show` also links builds (as a short `build <id>`), logins and threads.
`--hyperlinks auto|always|never` (config `hyperlinks`) overrides that; JSON never has links.

A row reads:

```
❯  #90005  KT-990003 +1  Example change  DR ✓  SM -  0/2 ✗  2 threads  changes requested by alice_user
```

The first column is whose move it is, then the issue, the title (in Review followed by the PR's author), the latest
dry-run (`DR`) and safe-merge (`SM`) (on a release branch, its Aggregate instead: `QG`), approvals out of the people reviewing with the code-owners verdict, unresolved
threads and the main reason. `show` lists every reason.

Issues come from `^KT-123 Fixed` / `^KT-123 Obsolete` / `^KT-123` trailers in the PR's commit messages, then the branch
name and the title. The row shows the primary one (fixed first) and how many more: `KT-990003 +1`; `show` lists them all.

A bot's PR is yours when you're assigned to it, and a cherry-pick that `/cherry-pick` opened also when nobody is and
you wrote the original PR: the bot (`KotlinBuild`) is its author on GitHub, but its description names you. Such a PR
is in Mine with you as the author, and `show` says `cherry-pick of #N` and who's assigned. A person's PR assigned to
you stays theirs.

A PR into a release branch (`2.5.0`, `2.5.0-RC`, …) has no dry-run or safe-merge: its quality gates are the TeamCity
builds a push to `rrr/2.5.0/…` or `rrrn/2.5.0/…` starts, shown on its head commit, and the release engineer merges it.
Only the release Aggregate blocks it: a failed one is your move until you push, comment on it (a failure unrelated to
the change happens), or post `test-public` to rerun it; the User Projects builds are only hints, as the release
engineers merge with them red. Once the Aggregate passed and the other code owners approved, the move is the release
engineer's: their approval (the `*` rule of `kotlin-release`, config `releaseTeam`) is the last one, right before
they merge. A release engineer sees such a PR in Review as "ready to approve and merge" only then, whenever they
were requested.

Review lists only PRs where your review is requested and you haven't answered it yet; the rest is counted in a
`+4 reviews not waiting on you, 1 draft (--all)` line and shown with `--all`.

Symbols are single-width text characters, so the columns line up in any terminal (`--help` prints the same legend):

```
  next move:   ❯ yours, ⟳ CI, ∙ others, ✓ done
  DR / SM:     - none, ? requested, ! no response, ⋯ accepted, ⟳ running, ✓ passed, ✗ failed, ⊘ rejected, ⨯ cancelled, ~ prefix: older than the last push
  QG:          the same for a release branch's Aggregate, in place of DR / SM
  approvals:   A/R approved/reviewing, ✓ code owners ok, ✗ code owners missing, ? unknown
```

With `--icons ascii` (or `icons: ascii` in the config):

```
  next move:   ! yours, > CI, . others, + done
  DR / SM:     - none, ? requested, ! no response, ^ accepted, > running, + passed, x failed, / rejected, c cancelled, ~ prefix: older than the last push
  QG:          the same for a release branch's Aggregate, in place of DR / SM
  approvals:   A/R approved/reviewing, + code owners ok, x code owners missing, ? unknown
```

`show` spells out the code-owner bot's marks: `❌` → "no review" (or "no reviewer assigned"), `🔄` → "commented, review
not re-requested", `🔴` → "changes requested", `✅` → "approved", and `🔒` / `⏳` → "(final)" / "(unavailable)" after the
login. Reviewer states are words too ("changes requested"), and the code-owners heading says where the approval stands:
"Code owners: 2 rules need approval", or "approved" ("Code owners (super approvers): …" after
`/request-super-approvers`). Under Runs a release branch's quality gate comes first, and a run with a build says when it
started, so a failed one doesn't read as a second failure beside its reason (the quality gate keeps the time its status
last changed).

Exit codes: 0 ok, 1 error, 2 bad usage.


### Menu bar (SwiftBar)

With [SwiftBar](https://github.com/swiftbar/SwiftBar), the menu bar shows how many PRs wait on you, and a menu with
the same sections as `list`:

```sh
gh kotlin-prs swiftbar install                 # into SwiftBar's plugin folder: a run every 30s, a fetch every 3m
gh kotlin-prs swiftbar install --interval 1m --max-age 5m --force
gh kotlin-prs swiftbar update                  # after an upgrade: this version's script, the plugin's settings
```

`swiftbar update` rewrites the installed plugin with the current script and keeps its settings (interval, max-age,
gh's path, the config file) unless flags say otherwise; a plugin of v0.5.2 or older gets the new timing, its old
interval becoming the max-age. When the installed script is older than the one this version writes, the menu ends
with "Update the menu-bar script", which runs it.

When a new release is out, the menu ends with "Upgrade gh kotlin-prs to vX.Y.Z", which runs
`gh extension upgrade kotlin-prs` in a terminal tab (it stays open with the outcome), and "What's new in vX.Y.Z"; the
interactive view says it on a faint line above its status bar, and the first of the two to see the release notifies you
once (the `update` event). A version installed with `--pin` only shows the release, since `gh extension upgrade` doesn't
upgrade it. After an upgrade from another terminal, an interactive view still open says to restart it. The check asks
GitHub about twice a day; `updateCheck: false` turns it off.

It needs SwiftBar to have a plugin folder (SwiftBar asks for one on its first start); `--dir` names another. For a
manual install, write the script yourself and make it executable:

```sh
gh kotlin-prs swiftbar script > ~/your-plugin-folder/kotlin-prs.30s.sh && chmod +x ~/your-plugin-folder/kotlin-prs.30s.sh
```

The icon turns red while a dry-run or safe-merge of yours failed or was rejected, and shows `⋯` while one runs and `!`
when refreshes keep failing and the menu shows old data. Each PR's submenu has whose move it is and why, its runs,
reviewers and missing code owners, then "Details in the interactive view", links ("Copy link", "Copy branch"), and the
commands you could post now. A click on the PR's row, "Details in the interactive view" and the commands open the
interactive view on that PR in a terminal, a command with its `[y/N]` question; nothing is posted from the menu.
"Re-request review from …" runs `run <number> request-review` there, which asks too, and "Assign reviewers…" opens the
review tree on a PR with a rule nobody was asked for, until the code-owners check passes. Hold ⌥ for "Open #N on GitHub"
instead. A click on the gray note about the reviews not waiting on you opens the interactive view with them shown.

They open in the terminal chosen in SwiftBar's Settings → Advanced → Terminal (Terminal, iTerm or Ghostty), in a new
tab that closes when you quit the interactive view, with the plugin's config file when it has one of its own.

SwiftBar runs the plugin every `--interval` (30s, the file name says it), and a run answers from the cache while it's
younger than `--max-age` (3m, at least the interval): the runs are cheap, and since the cache is shared, a run picks up
within 30s what the interactive view fetched or a command you posted changed. When it gets newer data, its own fetch or
one the interactive view made, it notifies of what changed since the data it last notified of. A click on its
notification opens the interactive view on that PR, like the menu. One that was posted before you reinstalled the plugin
with another `--interval` can't, since SwiftBar no longer finds the plugin that posted it.

Three things may notify, and they don't coordinate, so the same change can show up more than once:

- the plugin, through SwiftBar (`notify.swiftbar: false` turns that off);
- the interactive view, through the terminal (`notify.terminal: none` turns that off);
- `notify.command`, empty by default, run by both the plugin and the interactive view, whatever the two above are.

`notify.events` applies to all three. With `notify.swiftbar: false` the plugin still keeps track of what it has seen,
so turning it back on doesn't replay old changes.

Known SwiftBar quirk: on macOS 26, SwiftBar 2.1.1 shows its "SwiftBar is already running" alert after every click on
a notification (and on every `swiftbar://` link), next to what the click opens. SwiftBar 2.1.2 fixes it
([#535](https://github.com/swiftbar/SwiftBar/issues/535)); until then, dismiss the alert.

## Config

`~/.config/gh-kotlin-prs/config.yml` (or `$XDG_CONFIG_HOME/gh-kotlin-prs/config.yml`); `--config PATH` or
`$GH_KOTLIN_PRS_CONFIG` point elsewhere, to a file that must exist (`config init` creates it). Every key is optional:

```sh
gh kotlin-prs config          # the effective config, each value marked default, file or flag
gh kotlin-prs config path     # the file in use
gh kotlin-prs config init     # write the file with every key and its default, commented out (--force to overwrite)
```


```yaml
repo: JetBrains/kotlin
bots: [KotlinBuild, kotlin-safemerge, kodee-bot]
gateBot: KotlinBuild
ownersBot: kotlin-safemerge
cherryPickBot: KotlinBuild   # opens the /cherry-pick PRs; empty: not looked for
releaseBranches: '(?i)^\d+\.\d+\.\d+(?:-(?:RC|Beta)\d*)?$'   # base branches with the release workflow
releaseRunPrefixes: [rrr/{base}/, rrrn/{base}/]   # pushes to these run a release branch's quality gates
releaseTeam: kotlin-release   # the release engineers, who merge them
teams: []                 # only show team requests to these teams; empty means all
refresh: 3m
startupMaxAge: 30m        # the TUI starts from cached data at most this old
requestedTimeout: 10m     # a command with no reaction or reply after this long: "no response"
acceptedTimeout: 1h       # a dry-run or safe-merge with 🚀 but no gate comment after this long: "no response"
icons: unicode            # or ascii
issueProjects: [KT, KTIJ, KTI]   # issue IDs recognized in commit trailers, branch names and titles
issueURL: https://youtrack.jetbrains.com/issue/{id}
hyperlinks: auto          # always, never
keys: {}                  # TUI keys by action, e.g. {copy: c, refresh: [r, F5]}; `?` lists the defaults
notify:                   # notifications; unset keys keep these defaults
  events: [runPassed, runFailed, runRejected, myMove, changesRequested, reviewRequested, merged, update]   # TUI and plugin
  terminal: auto          # TUI only: osc9, osc777, osc99, none
  bell: false             # TUI only
  swiftbar: true          # menu-bar plugin only: its notification through SwiftBar
  command: []             # TUI and plugin, e.g. [notify-send, "{title}", "{body}"]
  timeout: 10s            # TUI and plugin: for the command
updateCheck: true         # tell of a newer release of gh-kotlin-prs (menu-bar plugin and interactive view)
```

## Development

Build and install the working copy in place of a release (`gh extension remove kotlin-prs` first if one is installed):

```sh
go build && gh extension install .
```

Run `scripts/check.sh` before every commit; CI runs the same script. It checks formatting, `go vet`, staticcheck,
modernize (`go tool modernize -test -fix ./...` applies what it finds) and govulncheck (pinned as tool dependencies
in `go.mod`), then runs the tests the way CI does: without your gh login,
your config or the network. To run it on every commit, enable the bundled hook: `git config core.hooksPath .githooks`.

```sh
scripts/check.sh
go test ./internal/classify ./internal/render -update   # rewrite goldens (in this order), review the diff
scripts/fetch-fixtures.sh <pr-number>                    # refresh testdata/raw, adding these PRs
```

`GH_KOTLIN_PRS_DEMO=testdata/raw gh kotlin-prs list` (or `show <fixture number>`) serves the fixtures instead of
GitHub, with the fixtures' clock and viewer: no login, no network. It takes a list of directories like `$PATH`:
`testdata/raw:testdata/demo` adds #90010, a PR of yours with code-owner rules nobody was asked for, derived from #90006
by `go test ./internal/demo -run TestDemoFixture -update` (no real PR has that state for long). In demo mode the
interactive view sends nothing: a command or a review request shows as sent ("demo: not sent: …") until the next
refresh. The README's recordings come from it: `scripts/screenshots.sh` plays `docs/demo.tape` and
`docs/request-review.tape` with [VHS](https://github.com/charmbracelet/vhs).

`testdata/raw` holds GraphQL responses, `testdata/golden` the model JSON
and table text they produce. `scripts/fetch-fixtures.sh` refetches every fixture and passes the batch through
`scripts/anonymize`: logins become pseudonyms (alice_user, bob_user, …) except yours and the bots', human text becomes
filler, and bot comments stay verbatim apart from the logins in them and the names next to those (`Bob User`; yours
and the bots' go). Raw responses never leave a temp dir.
PR and KT numbers, commit SHAs, merge-request ids and thread paths are fake too. The real → fake map is
`testdata/.fixture-map.json`: local, gitignored, never commit it. Without it the script can't refetch the
existing fixtures, only add new ones.
After refreshing fixtures, regenerate the goldens and review them.

## Releasing

See [RELEASING.md](RELEASING.md); user-visible changes go to [CHANGELOG.md](CHANGELOG.md).

## License

Licensed under the [Apache License 2.0](LICENSE).
