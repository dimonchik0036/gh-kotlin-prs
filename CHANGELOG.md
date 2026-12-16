# Changelog

All notable user-visible changes. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and versions follow [RELEASING.md](RELEASING.md). The JSON output has its own `"version"`, bumped only on
breaking JSON changes and noted here.

## Unreleased

## v0.14.2 — 2026-12-16

- A safe-merge going on takes the move from the unresolved threads that were there when you started it: the PR is
  CI's while it runs, and the threads show after it. A thread comment after the command is still your move, and so
  are the threads again if the run fails or is rejected.

## v0.14.1 — 2026-12-15

- A config file that doesn't load names itself after the reason, on one line: `config: line 2: mapping key "prURL"
  already defined at line 1 (in <path>)`. yaml's errors took a line each under "unmarshal errors:", and nothing said
  which file they were in.

## v0.14.0 — 2026-12-15

PR pages in another web UI for GitHub PRs. The JSON output keeps `"version": 1`; `webUrl` is new.

- `prURL` in the config sets where links open a PR's page, for another web UI for GitHub PRs:
  `https://<host>/#/{repo}/pull/{number}`. The `#N` links, `o` and the menu-bar items open it there, and `notify.command`
  gets it as `{url}`; copied links stay GitHub's. The JSON gives that page as `webUrl`.
- The menu-bar plugin's "Open on GitHub" reads "Open in browser", and its ⌥ alternate "Open #N in browser".
- The README's config example parses as YAML: its `releaseRunPrefixes` values are quoted, since an unquoted `{` inside
  `[…]` is YAML syntax.

## v0.13.0 — 2026-12-09

`/review` and super approvers from the tool, and a menu-bar menu that says more with less. The JSON output keeps
`"version": 1`; `codeOwners.superApprovers` is new. Many of the menu-bar changes come from #8.

Upgrading: the menu offers "Update the menu-bar script" for the new plugin script. A config that binds `V`, `S` or `U`
to another action now fails with "key bound to both": rebind one of the two in its `keys`.

- `/review` (the auto code review), `/request-super-approvers` and `/cancel-super-approvers` can be posted from the
  interactive view (`x`, or `V`, `S`, `U`), the menu-bar plugin's submenu and `run`. The super approvers' commands
  aren't offered on a release branch, and only one of the two at a time, by whether super approvers decide the code
  owners now.
- While a PR's code owners come from `SUPER_CODEOWNERS` (after `/request-super-approvers`), its code-owners heading says
  so: "Code owners (super approvers): 1 rule needs approval" in `show`, the interactive view's details and the
  menu-bar plugin's submenu. The JSON has `"superApprovers": true` under `codeOwners`.
- The menu-bar plugin's menu starts with its sections, after a notice when there's something to say: the "Your move:
  2 ∙ updated 1m ago" header, which read like the menu's title, is gone. The number is the menu bar's, and how old the
  data is shows above "Refresh now", "Fetched 1m ago". The plugin script hides SwiftBar's own "Updated … ago" line,
  which said when the script last ran and disagreed with it.
- A PR's submenu in the menu-bar plugin says what the PR says first (whose move, reasons, runs, reviewers) and then
  what to do with it: "Details in the interactive view" moves down next to "Open on GitHub".
- The reviewers in a PR's submenu of the menu-bar plugin link to their profiles, so they no longer look disabled, and
  say their state in words ("changes requested"). The heading counts "1 of 2 approved", as the row does. The missing
  code-owner rules take a line per owner, "✗ bob_user: /analysis/, *Generated.java", under "Code owners: 2 rules
  need approval"; once the code-owners check passes, "Code owners: approved" lists none, and "Assign reviewers…"
  goes, even while the bot's table lags behind. `show` and the interactive view's details say the states and the
  verdict the same way (they said "changes_requested" and "Code owners: missing").
- A release branch's PR lists its quality gate first under Runs, in the menu-bar plugin's submenu, `show` and the
  interactive view's details, and `b` in the interactive view opens its build when no command has run: the submenu said "Runs: none" beside
  a failed or running Aggregate, and `b` said there was no build.
- The runs in a PR's submenu of the menu-bar plugin, and under Runs in `show` and the interactive view's details, say
  they're timed by their start when they have a build, "dry-run ✗ failed, started 9h ago", so they don't read as a
  second failure beside the reason's "dry-run failed 7h ago". A release branch's quality gate keeps the time its status
  last changed.
- In the menu-bar plugin, a click on the gray "+2 reviews not waiting on you (in the interactive view, a)" opens the
  interactive view with them shown; it did nothing.
- With ⌥, a PR's row in the menu-bar plugin reads "Open #N on GitHub", which it does; the alternate had the row's own
  text, so nothing hinted at it.
- The menu-bar plugin's footer says what each item updates: "Update the menu-bar script" and "Upgrade gh
  kotlin-prs to vX.Y.Z" (were "Update the plugin script" and "Upgrade to vX.Y.Z").
- The Recently merged section is titled "Merged in the last 24h (2)" in `list`, the interactive view and the
  menu-bar plugin, without the second pair of brackets of "Recently merged (24h) (2)".
- A menu-bar plugin installed with `--config` (or `$GH_KOTLIN_PRS_CONFIG`) now opens the interactive view, and runs
  "Re-request review", on that config from its menu and its notifications. The terminal those clicks open doesn't get
  the plugin's environment, so they used the default config, which may watch another repository.
- When the menu-bar plugin can't fetch anything and has nothing cached, its menu shows the error and the footer only,
  not empty Mine and Review sections that read like nothing to do.
- A PR whose title is nothing but its issue IDs keeps them as its title in `list`, the interactive view and the
  menu-bar plugin, which showed no title.
- Built with Go 1.27.5, which fixes a crash in `net/http`'s HTTP/1 server (GO-2026-6859; the tool runs no server,
  but govulncheck flags the version) and brings security fixes to `encoding/json` and `net/http`, which the tool
  uses to talk to GitHub.
- The TUI is built with bubbletea v2.3.0, which no longer crashes on an escape sequence with more than 32
  parameters in the text it shows, stops redrawing a screen that doesn't change, redraws only the rows that changed
  and restores the terminal after more kinds of failure, and bubbles v2.2.2, whose fixes cover the filter input and
  the scrolling view.

## v0.12.3 — 2026-11-05

No "your move" right before a safe-merge lands. The JSON output is unchanged (`"version": 1`).

- A PR whose safe-merge passed but isn't merged yet is CI's move, "safe-merge passed 1m ago, merging", no longer
  "ready to /safe-merge": a refresh in the seconds before the bot merges it doesn't notify "your move" any more. If
  the PR is still open 10 minutes after the pass, it becomes your move: "safe-merge passed 15m ago, not merged".
- Built with golang.org/x/net v0.62.0, which fixes slow HTML parsing of crafted text (GO-2026-6860; the tool parses
  the bot's code-owners comment with it), and bubbletea v2.1.1, which ignores implausible terminal size reports
  (GHSA-qc58-pfg9-7pph).

## v0.12.2 — 2026-10-22

No repeated notifications after GitHub's hiccups. The JSON output is unchanged (`"version": 1`).

- While GitHub is degraded, the TUI and the menu-bar plugin no longer notify the same thing again once GitHub's
  answer is whole: a PR merged hours ago coming back after a search that missed it, a review request a search
  missed once, or conflicts showing again after GitHub hadn't checked them for a refresh.

## v0.12.1 — 2026-10-21

A build with the Go release that fixes certificate verification. The JSON output is unchanged (`"version": 1`).

- Built with Go 1.27.3, which fixes a vulnerability in how certificates are verified (`crypto/x509`, GO-2026-6809).

## v0.12.0 — 2026-10-21

What a PR ready to merge still waits on, and word when it's in. The JSON output only gains `ready`, so it stays
`"version": 1`.

- "ready to /safe-merge" says what's still open there without blocking the merge: "waiting: <them>" for people asked
  to review who haven't yet, "re-request review from <them>" for a change request from before your last push, and
  "N comments from <them>" for what reviewers wrote with or before their approval since your last activity, an
  approval's own text included (linked to the latest). Once nobody's review is awaited any more, you're notified
  again: "#N: reviews in" (`myMove`).

## v0.11.1 — 2026-10-13

A fix for cancelling a coordinator build that went quiet. The JSON output is unchanged (`"version": 1`).

- `cancel-coordinator` can be posted on a dry-run or safe-merge with no response too: its build may still be
  running, as a rejected "A Coordinator build is already in progress" shows.

## v0.11.0 — 2026-10-12

Word of a new release, in the menu bar and the interactive view. The JSON output is unchanged (`"version": 1`).

- The menu-bar plugin and the interactive view tell you when a new release is out: the menu ends with "Upgrade to
  vX.Y.Z" (it runs `gh extension upgrade kotlin-prs` in the terminal) and "What's new in vX.Y.Z", the interactive
  view names it on a faint line above its status bar, and the first of the two to see it notifies you once, through
  the new `update` event. An install pinned with `--pin` only shows the release, and an interactive view left open
  over an upgrade says to restart it. The check asks GitHub about twice a day; new config key `updateCheck: false`
  turns it off. A config that lists its own `notify.events` gets no `update` notification until it adds `update`.
- Built with bubbletea v2.1.0, whose fixes keep the interactive view from hanging on exit now and then, and give it a
  default size in a terminal that reports none.

## v0.10.0 — 2026-10-12

The bot's run reports, read again after it changed them, and runs it never reports on. The JSON output only gains
`noResponse` on accepted runs, so it stays `"version": 1`.

- A dry-run or safe-merge that finished since 2026-10-12, when the bot added `✅` and `❌` to its result line, no longer
  stays "running": it's passed or failed again, and notified as such. So is one that passed on a retry or through the
  auxiliary quality gate, which also showed as running.
- A dry-run or safe-merge the bot couldn't start, for conflicts when it rebases the PR onto master or
  `fixup!` commits that don't squash, fails with the bot's reason; it no longer stays "accepted".
- A dry-run or safe-merge the bot accepted (🚀) but never reported on for an hour is "accepted 1h ago, no response",
  your move, and can be posted again. New config key `acceptedTimeout`.
- A dry-run or safe-merge that failed after its gate says why in the bot's words, like "Either new conflicts appeared
  while the quality gate was running …", not with the git command that failed. "Failed all 5 attempts, see nested
  exception for details" and "Unretryable error occurred" read "the coordinator gave up on a GitHub or TeamCity call".
- A run with several retries shows the attempt that's running, not the first one.

## v0.9.1 — 2026-10-12

A fix for when a PR of yours waits on a code owner, and a Go update. The JSON output is unchanged (`"version": 1`).

- A PR of yours whose code owner requested changes before your last push is your move, "re-request review from
  <them>", no longer "waiting: <them>": GitHub doesn't ask them again until you do. The extra "waiting: code owners"
  line next to "changes requested by …" is gone too.
- Built with Go 1.27.2 and golang.org/x/net v0.60.0, which fix vulnerabilities in the HTTP client.

## v0.9.0 — 2026-10-08

Release branches and the bots' PRs. The JSON output only gains fields and values (`"next": "release"`,
`qualityGate`, `cherryPickOf`, `assignees`), so it stays `"version": 1`.

- PRs into a release branch (`2.5.0`, `2.5.0-RC`, …) follow the release workflow: no dry-run or safe-merge offered,
  the quality gates are the TeamCity builds on the head commit, of which only the release Aggregate blocks (a failed
  one is your move until you comment or push; the User Projects are hints), and once it passed and the other code
  owners approved, the move is the release engineer's (new `"next": "release"` in the JSON, "Waiting on the release
  engineer" in the menu-bar plugin). Their rows show the Aggregate as `QG ✗` in place of `DR` and `SM`
  (`qualityGate` in the JSON). A release engineer sees one in Review as "ready to approve and merge" only then. New
  config keys `releaseBranches`, `releaseRunPrefixes` and `releaseTeam`.
- `test-public` (`T` in the interactive view) posts `/test-public`: the public Aggregate without rebasing, whose result
  GitHub doesn't show. On a release branch it reruns the release Aggregate, and the run shows as requested, accepted,
  then with the Aggregate's result, and answers a failed Aggregate.
- The bots' PRs you answer for are in Mine, and in Recently merged once merged: one assigned to you (a Junie PR, say),
  and a cherry-pick `/cherry-pick` opened of your PR while nobody is assigned to it (its description names you; an
  assignee answers for it instead). The bot is their author on GitHub; the JSON gives you as their `author`, with
  their `assignees` and the original PR in `cherryPickOf`, which `show` and the menu-bar plugin link. A person's PR
  assigned to you stays theirs. New config key `cherryPickBot`.
- The menu-bar plugin's "by … ∙ pushed …" line uses the icon set's separator, like the rest of the menu: it had a
  `·`, which may render double-width.

## v0.8.0 — 2026-10-05

Code owners' names in the menu-bar plugin. The JSON output is unchanged (`"version": 1`).

- The menu-bar plugin shows the reviewers' names after their logins too, as `show` does: cut after a word at 24
  columns, the whole name in the tooltip.

## v0.7.0 — 2026-10-05

Code owners' names, now that the bot's table has them. The JSON output only gains a field, so it stays
`"version": 1`.

- The review picker shows the code owners' names in the bot's current format, `Judy Doe (judy_user)` inside the
  link; they were dropped before.
- `show` and the detail pane show those names next to the reviewers' logins too (`judy_user (Judy Doe)`), and the
  JSON output has them as the reviewers' `name`.

## v0.6.2 — 2026-10-02

Fixes for long lines in the menu-bar plugin. The JSON output is unchanged (`"version": 1`).

- In the menu-bar plugin, a missing code-owner rule with many paths no longer runs off the screen and hides its
  owners: its paths are cut to `⋯ (+N)` after the last one that fits, and the tooltip lists them all.
- A PR's submenu in the menu-bar plugin no longer opens to the left over everything for a long title or a long
  "Re-request review from …": the title is cut after a word at 100 columns, the logins to `a, b (+N)⋯` at 80, and
  the tooltip has them in full. The item still requests everyone.

## v0.6.1 — 2026-10-02

A fix for the interactive view. The JSON output is unchanged (`"version": 1`).

- The selected row of the interactive view keeps its links: its PR number, issue IDs, DR / SM cells and reason
  are clickable like the other rows'.

## v0.6.0 — 2026-10-02

Requesting reviews from code owners, fixes to whose move a PR is, and a faster menu-bar plugin. The JSON output only
gains fields, so it stays `"version": 1`. After upgrading, update the menu-bar plugin through its menu's "Update the
plugin script" item, or with `gh kotlin-prs swiftbar update`.

### Review requests

- `gh kotlin-prs run <number> request-review [login...]` requests a review of a PR of yours from its code owners, in
  one request: the logins given, or by default the ones to re-request (they commented and weren't re-requested, or
  requested changes before your last push). Only people of the bot's code-owners table, never a team; without logins
  to go on, it lists them per rule (#1, #2).
- In the interactive view, `A` (config `requestReview`) opens a tree of the PR's code-owner rules to pick the people
  to request a review from, the rules that need you open; `enter` asks y/N, then sends one request for everyone
  picked. The status bar hints `A re-request` / `A assign reviewers` on a PR that needs it, the `x` menu lists it,
  and `--pr <number> --post request-review` opens it on that PR (#1, #2).
- The menu-bar plugin offers "Re-request review from …" on a PR of yours with people to re-request, and "Assign
  reviewers…" on one with a code-owner rule nobody was asked for; both ask in the terminal first (#1, #2).
- The code-owners table is read by its links: a person is whoever the profile link names, so full names the bot may
  add next to logins don't break it, and the review picker shows them (`judy_user (Judy Doe)`).

### Whose move it is

- A PR of yours with a code-owner rule nobody was asked to review (the bot's `UNASSIGNED`) is your move: "assign
  reviewers for /analysis/", instead of "waiting: owners of /analysis/". A review request the bot's table doesn't
  show yet counts (#2).
- While a dry-run or safe-merge of yours is requested or running, "re-request review…" and "assign reviewers…" wait
  for it: the PR is CI's, with them as secondary lines, and your move once the run passed.
- Re-requesting a review hands the move to the reviewer: an unresolved thread, a new comment or requested changes from
  someone you re-requested since no longer make a PR of yours your move; it's "waiting: <them>" (#3).
- A safe-merge whose quality gate passed but whose merge failed (the bot's `Error:` line, e.g. "rebase-merge failed:
  Pull Request has merge conflicts") showed as passed and "ready to /safe-merge". Any `Error:` after the gate's result
  now fails the run: your move, "safe-merge failed: <error>", notified as a failure with the error. The JSON run has
  it as `error`.
- A PR of yours that GitHub reports as conflicting with its base branch is your move: "conflicts with master,
  rebase", right after a failed run, and said once when the bot rejected a command for it. `/dry-run` and
  `/safe-merge` are refused locally on it ("has conflicts with the base branch; rebase first"). The JSON PR has
  `base` and `conflicts`.
- A safe-merge or dry-run rejected for missing code-owner approval no longer makes a PR of yours your move: only
  reviewers resolve that, so it's "waiting: …" like before the command. The rejection still notifies and shows in
  the run history; rejections you can fix (conflicts, `fixup!` commits, a draft, …) stay your move.
- A command you minimized on the PR (resolved, e.g. with the PR Helper extension) no longer counts as a run, nor does
  the bot's reply to it; a minimized rejection of a visible command drops that rejected run.

### Menu-bar plugin

- The plugin runs every 30s and fetches every 3m: `swiftbar install` and `swiftbar script` take `--interval` (how
  often SwiftBar runs it, 30s) and `--max-age` (how old cached data a run takes, 3m) instead of one interval of 3m. A
  run picks up within 30s what the interactive view fetched or a command changed.
- A command posted from `run` or the interactive view drops the PR's cached details, so the plugin's next run fetches
  what the bot made of it.
- The plugin notifies of what changed whenever it gets newer data, also from the cache the interactive view wrote,
  not only on its own live fetches; nothing is lost or told twice.
- The plugin script drops its version line, which went stale with every upgrade. `gh kotlin-prs swiftbar update`
  rewrites the installed plugin with this version's script, keeping its settings; a plugin of v0.5.2 or older moves
  to the new timing, its old interval becoming the max-age. The menu offers it ("Update the plugin script") while the
  installed script is older.

### Other

- Review rows show the PR's author after the title (cut at 12 characters), in `list`, the interactive view and the
  menu-bar plugin, whose Review submenus start with "by <login> · pushed 2h ago".
- `Y` (config `copyBranch`) copies the selected PR's branch name in the interactive view, and the menu-bar plugin's
  PR submenu has "Copy branch" after "Copy link".
- Demo mode (`GH_KOTLIN_PRS_DEMO`) takes a list of fixture directories, and its interactive view pretends a post or a
  review request instead of refusing it. The README shows requesting a review in a recording.
- A GitHub release's notes are its version's section of this changelog, with a link comparing it to the previous one.

## v0.5.2 — 2026-10-02

A fix for when a PR of yours counts as your move. The JSON output is unchanged (`"version": 1`).

- A PR of yours no longer shows "new comment from …" as your move for a comment its author followed with an
  approval, or one you already answered with a bot command such as `/dry-run`: those count as their last word and as
  your activity. A running dry-run then shows as waiting on CI.

## v0.5.1 — 2026-10-02

A fix for `run`'s question. The JSON output is unchanged (`"version": 1`).

- `run`'s `[y/N]` question ignores terminal replies that reach it ahead of the answer (gh asks the terminal for its
  background before it starts the extension), so they can no longer turn a `y` into "not posted: cancelled".

## v0.5.0 — 2026-10-02

A switch for the menu-bar plugin's notifications, and clearer docs on which notification settings apply where. The
JSON output is unchanged (`"version": 1`).

- `notify.swiftbar: false` turns off the menu-bar plugin's SwiftBar notifications; `notify.command` still runs from it,
  as it does from the interactive view whatever `notify.terminal` and `notify.bell` are. The docs and `config` say
  which `notify` keys apply to the interactive view, to the plugin, or to both.

## v0.4.0 — 2026-10-02

The menu bar: a SwiftBar plugin that shows your PRs, notifies of changes, and opens the interactive view on a PR or a
command. The JSON output is unchanged (`"version": 1`).

- A menu-bar plugin for SwiftBar: `gh kotlin-prs swiftbar install`. The menu bar shows how many PRs wait on you (red
  when a run of yours failed); the menu lists the sections like `list`, and per PR why it's your move, its runs,
  reviewers and code owners, links, and the commands you could post, which open the interactive view to ask. It
  notifies of what changed through SwiftBar; a click on a notification opens its PR in the interactive view.
  `swiftbar script` prints the plugin for a manual install. It opens the interactive view in the terminal set in
  SwiftBar's settings, e.g. Ghostty.
- `list --format swiftbar` prints the plugin's menu.
- `gh kotlin-prs --pr <number>` opens the interactive view on that PR's details; `--post <command>` with it also asks
  to post that command there. Nothing is posted without `y`.
- A config file named by `--config` or `$GH_KOTLIN_PRS_CONFIG` must exist: a typo in the path is now an error instead
  of silently giving the defaults (the menu-bar plugin shows it in its menu). The default location may still have no
  file; `config`, `config path` and `config init` work either way.

## v0.3.0 — 2026-10-02

The bot's commands, from the CLI and the interactive view: dry-run, safe-merge and the rest, each shown and confirmed
before anything is posted, and refused when it can't work. Posting them is the only thing the tool writes to GitHub.
The JSON output is unchanged (`"version": 1`).

- `gh kotlin-prs run <number> <command>` posts a bot command on a PR of yours: `dry-run`, `dry-run-retry`,
  `safe-merge`, `cancel-coordinator`, `fixup` or `codeowners`. It shows the PR and the exact comment and asks first
  (`--yes` skips that), and refuses what the bot would refuse or what makes no sense now, saying why.
- The interactive view posts the same commands: `D` dry-run, `R` dry-run --retry, `M` safe-merge, `C`
  cancel-coordinator, `F` fixup, `O` codeowners, or `x` for a menu of the ones that make sense for the PR now. Each
  asks first, and the PR shows the run as requested right away.
- The help in the interactive view scrolls.
- Config `keys`: `R` is now taken by dry-run --retry; a config that binds `R` to another action needs another key.

## v0.2.0 — 2026-10-01

An interactive view with background refresh and notifications, and a cache. On a terminal, `gh kotlin-prs` now opens
the interactive view; in a pipe it still prints `list`. The JSON output is unchanged (`"version": 1`).

### Interactive view
- `gh kotlin-prs` on a terminal shows the rows of `list` with a selection; `enter` shows the selected PR as `show`
  does, `esc` goes back. The section flags (`--mine`, `--review`, `--all`, …) apply.
- Keys: `j`/`k` or the arrows, `tab` for the next section, `/` to filter, `a` to toggle `--all`, `o` to open the PR,
  `b` its newest build, `y` to copy its URL, `r` to refresh, `?` for help and the symbols, `q` to quit.
- It refreshes in the background every 3 minutes and on `r`, one refresh at a time, and the ages ("failed 2h ago")
  keep moving in between. The status bar says when the data was fetched and when the next refresh is due, keeps the
  data on screen when a refresh fails, and warns when the API budget runs low.
- It starts at once from the cache when the last fetch is at most 30 minutes old, then refreshes.

### Notifications
- While the interactive view runs: a dry-run or safe-merge of yours passed, failed or was rejected, a PR became your
  move, changes were requested, your review was requested, a PR of yours was merged. Only what changes between two
  refreshes, never what was already there.
- As terminal notifications in iTerm2, WezTerm, Ghostty, kitty, foot and rxvt-unicode, the bell, or a command of
  yours that gets `{title}`, `{body}` and `{url}` and the event as JSON.

### Cache
- Every fetch is kept in `~/.cache/gh-kotlin-prs/` (`$XDG_CACHE_HOME`). `list --max-age 5m` and `show --max-age 5m`
  answer from it while it's younger than that; ages are still computed from the current time. By default they fetch
  every time, as before. The cache is safe to delete, and old entries go after 3 days.

### Configuration
- `refresh` (3m) and `startupMaxAge` (30m) for the interactive view; `refresh` must be positive.
- `keys` rebinds the interactive view's keys by action, e.g. `keys: {copy: c, refresh: [r, R]}`; a key bound to two
  actions is an error.
- `notify` picks the events and the channels: `events`, `terminal` (`auto`, `osc9`, `osc777`, `osc99`, `none`),
  `bell`, `command` and `timeout`.

### Output changes
- `gh kotlin-prs` without a subcommand opens the interactive view on a terminal; `gh kotlin-prs list` is the plain
  output everywhere.
- `config` and `config init` show `keys` and `notify` as blocks, a line and a source per sub-key; the output of
  `config` reads back as the same config.
- `--debug` prints each query's cost under its name (`Sections`, `PullRequests`, `PullRequest`), or the age of the
  cache entry that answered it.

## v0.1.0 — 2026-10-01

The first release: a read-only view of your open JetBrains/kotlin PRs and the reviews waiting on you.

### Commands
- `gh kotlin-prs list` (or just `gh kotlin-prs`): your PRs and review requests in the sections Mine, Review,
  Team requests and Recently merged (24h). Filters: `--mine`, `--review`, `--waiting-on-me`, `--all`, `--no-teams`,
  `--no-merged`.
- `gh kotlin-prs show <number>`: one PR in detail: every reason, reviewers, code-owner rules, the dry-run and
  safe-merge history, unresolved threads and checks.
- `gh kotlin-prs config`: the effective config and where each value comes from; `config path` prints the file in use,
  `config init` writes a commented starter file.

### What it shows
- Whose move it is on each PR (yours, CI's, the reviewers' or the author's) and why, e.g. "dry-run failed 2h ago" or
  "changes requested by alice_user".
- Review lists only PRs where your review is requested and not given yet; `--all` shows the rest and drafts.
- The latest dry-run and safe-merge from the bots' comments: requested, no response, accepted, running, passed,
  failed, rejected with the bot's reason, or cancelled. Runs from before the last push are marked outdated.
- Approvals and the code-owners verdict; `show` lists each code-owner rule with its owners, who reviewed it, and who
  approved as final or is unavailable.
- Issues from `^KT-123 Fixed`, `^KT-123 Obsolete` and `^KT-123` commit trailers, the branch name and the title.

### Output
- A table, or JSON with `--format json` (`"version": 1`).
- Unicode symbols, or plain ASCII with `--icons ascii`; `--help` has the legend.
- Clickable PR numbers, issues, runs, reasons, reviewers and threads in terminals that support hyperlinks;
  `--hyperlinks auto|always|never`.

### Configuration
- An optional `~/.config/gh-kotlin-prs/config.yml` (or `--config PATH`, `$GH_KOTLIN_PRS_CONFIG`): the repository and
  bots, which team requests to show, the issue projects and issue URL, icons and hyperlinks. Every key has a default.
