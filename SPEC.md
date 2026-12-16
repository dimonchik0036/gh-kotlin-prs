# gh-kotlin-prs: spec (draft)

`gh kotlin-prs` is a `gh` extension in Go. It shows the open PRs in JetBrains/kotlin that you're involved in: their quality-gate
status, where the review stands, and who has the next move. It can trigger `/dry-run` and `/safe-merge`. A personal alias keeps typing short:
`gh alias set kp kotlin-prs`.

Repo: `dimonchik0036/gh-kotlin-prs` (public). Kotlin specifics (repo, bot logins, comment patterns) are config defaults, not hard-coded.

## 1. Scope

Two sections:
- **Mine:** `is:pr is:open author:@me`, plus the bots' PRs you answer for. A bot's PR (`bots`, or a GitHub Bot account
  like Junie's) is its human assignees'; without any, a cherry-pick of the bot's (§3) is the original author's its body
  names, else it stays the bot's. An assignee answers for a cherry-pick rather than the original author: the bot may
  assign whoever asked for it. They come from two more searches, `is:pr is:open author:KotlinBuild mentions:@me`
  (`cherryPickBot`) and `is:pr is:open assignee:@me -author:@me`, kept when you're among the owners: a mention alone
  (someone tagging you there) doesn't make a PR yours, nor does an assignment to a person's PR, which keeps its
  author. Such a PR is yours everywhere: its author is you (`author` in the JSON, or another owner's when you aren't
  one; the original PR in `cherryPickOf`), and the commands and review requests take it.
- **Review:** PRs where you're a reviewer, from three searches merged and deduplicated:
  - `user-review-requested:@me`: requested from you personally;
  - `reviewed-by:@me -author:@me`: you reviewed earlier, and GitHub drops you from `review-requested` after a review;
  - `review-requested:@me` minus the personal ones: the request went to a team you're in (for example `kotlin-analysis-api`), not to you.
    GitHub's round-robin auto-assignment usually swaps the team for one member, so these are rare.

Then, at the end, two optional groups. Both are shown by default, hidden when empty, and can be switched off:
- **Team requests:** the team-only requests above (`--no-teams`, TUI `t`).
- **Recently merged:** your PRs merged in the last 24h, confirming that a safe-merge landed (`--no-merged`, TUI `M`),
  titled "Merged in the last 24h".
  The search is `is:pr is:merged author:@me merged:>=<UTC day of now-24h>`, the same query all day (so it can be
  cached, §13), and the result is cut to the last 24h with the current clock. The bots' PRs you answer for merged in
  that window come from the same two searches with `is:merged`, filtered the same way.

Drafts are shown in Mine (marked) and hidden in Review unless `--all`.

Review lists only what waits on you (§5). Everything else is hidden, and the section ends with one faint line
such as `+4 reviews not waiting on you, 1 draft (--all)`.

## 2. Data

- Auth and transport: `go-gh` (`api.NewGraphQLClient` with gh's default host and its token), so the token is `gh`'s.
  The token is never stored; the responses are, in the cache (§13).
- Two GraphQL requests per refresh. The first runs every section's `search(type: ISSUE, query: …, first: 50)` and returns
  only PR numbers: search connections are charged by page size, so inlining the details would cost ~50 points per search.
  The searches for others' PRs also return the author, the body (a bot's one line) and the assignees, to drop the PRs
  that aren't yours before the second request. Those four take 20 PRs each: every PR's assignees count as a connection
  of their own, so with 50 the first request would cost 2 points; with 20 it still costs 1.
  The second fetches the unique PRs by alias (`pr90005: pullRequest(number: 90005) { ...PR }`), ~1 point per PR; a
  bot's PR of yours with its body (`{ ...PR body }`), the others without: their bodies are human text the tool
  doesn't read. `show` and the other single-PR fetches always take the body, which costs nothing. Per PR:
  - `number title url isDraft author headRefName headRefOid baseRefName mergeable createdAt updatedAt`, and
    `assignees(first: 5)` (1 point more for 27 PRs). `mergeable` is
    `MERGEABLE`, `CONFLICTING` or `UNKNOWN` (GitHub computes it lazily, so the first ask after a push often gets
    `UNKNOWN`); a fixture without it reads as `UNKNOWN`. Neither field changes the cost (4 points for a batch of 3
    PRs before and after).
  - `reviewRequests(first: 20) { requestedReviewer { ... on User { login } ... on Team { slug } } }`
  - `latestOpinionatedReviews(first: 20)` and `reviews(last: 30) { author state body submittedAt comments { totalCount } }`:
    the body only for whether an approval says anything besides `/final` (rule 6). The bot finds that marker anywhere
    in an approval's body, and runs no command from a review
  - `reviewThreads(last: 50) { isResolved isOutdated path firstComment: comments(first: 1) { author body createdAt url } comments(last: 5) { author createdAt } }`
  - `comments(last: 40) { author body createdAt updatedAt }`. The bots edit their comments in place, so `updatedAt` matters.
  - `timelineItems(last: 5, itemTypes: [PULL_REQUEST_COMMIT, HEAD_REF_FORCE_PUSHED_EVENT, REVIEW_REQUESTED_EVENT])`, for the time of the last push and of the last review request.
  - `commits(last: 1) { commit { statusCheckRollup { contexts(first: 20) { ... on CheckRun { name conclusion status } ... on StatusContext { context state targetUrl createdAt } } } } }`.
    A status context's `createdAt` is when it got its state, for a release branch's gates (§5).
  - `history: commits(last: 30) { commit { message } }`, for the issue trailers (no measurable cost: ~40 points for 27 PRs before and after).
- Issues: `^PROJ-N` trailer lines in the commit messages (`^KT-123 Fixed`, `^KT-123 Obsolete`, bare `^KT-123` =
  related; several per commit), then IDs in the branch name, then in the title. The projects come from `issueProjects`
  (`KT`, `KTIJ`, `KTI`), matched case-insensitively and upper-cased. One entry per ID, a trailer's resolution wins;
  order: fixed trailers, obsolete, related, branch, title.
- Last push time: the latest `HeadRefForcePushedEvent`, else the `committedDate` of the last commit. A rebase resets the committer date, so this is close enough.
- Budget: about one point per PR plus one per refresh (~40 for 27 PRs), within 5000/h even with refreshes every minute. Add `--debug` to print the query cost, or the cache entry that answered instead (§13).

## 3. Bot protocol

KotlinBuild posts one comment per quality-gate run and **edits it** when the run ends:
- `**THIS IS A DRY RUN**` at the top marks a dry-run. Without it, the run is a safe-merge.
- `Quality gate is triggered at <tc-url>` gives the TeamCity build. `Commit: [abc1234](…)` is the merge-ref commit, not the head.
- `Triggered a [retry attempt](<url>) №N out of M.` means a retry is running. The bot adds one per attempt and keeps
  the earlier ones: the last is the current attempt.
- Result lines (`✅` and `❌` since 2026-10-12, before that without them):
  - `Quality gate finished successfully ✅.` → passed;
  - `[Quality gate](<url>) finished successfully (recovered via [retry](<url>)).`, or via `[auxiliary quality
    gate](<url>)` → passed: the main build failed, a retry or the auxiliary gate covered its failures;
  - `Quality gate failed ❌. See <url> …` → failed;
  - neither → running.
- The comment is the coordinator's messages joined by `\n\n---\n\n`, appended as the run goes.
- An `Error:` section after the result, like `Error: Failed to merge PR #N: rebase-merge failed: Pull Request has merge
  conflicts` under a passed safe-merge, means the bot couldn't act on the result: the run failed, whatever the result
  line says. Any `Error:` line counts. The reason (`Run.Error`) is the first sentence of the message the coordinator
  posted right before it, when there is one, without its links' URLs: "Either new conflicts appeared while the quality
  gate was running or the fixup! commits can't be squashed properly." (the error is then the git command that failed),
  "Merge of the corresponding Merge-Request failed.". Otherwise it's the error's first line, without `Failed to merge
  PR #N: `. "Failed all 5 attempts, see nested exception for details" and "Unretryable error occurred, …" only say
  the coordinator gave up on a GitHub or TeamCity call; they read "the coordinator gave up on a GitHub or TeamCity
  call".

kotlin-safemerge posts the code-owners table and answers commands.

**Code owners.** The table is a comment marked with `<!-- CODE_OWNERS_REVIEW_COMMENT -->`, created when the PR opens and
edited in place. The same text is the summary of the `Code Owners Approval` check run on the head commit, titled
"All code owners have approved" (success) or "Waiting for code owner approvals" (failure); the check is always completed.
We read the check first: the comment is old, so on a busy PR it falls out of `comments(last: 40)`.
- One row per group of rules with the same owners: the rules (`<code>` paths, comma-separated, with zero-width spaces
  after `/`, `.`, `_` and `-`), the owners and the approval.
- Owners: individual users first, comma-separated, then teams. A team is a `<details>` with the team link in its
  `<summary>` and its members and nested teams as `<li>`, or a bare team link when it has neither. A member can be
  followed by `(QA)` or `(PM)`, and by `⏳` when unavailable. A rule without owners (`#NO_OWNERS`) has an empty cell and
  takes any reviewer's decision.
- A person, in the Owners and the Approval cells, is a link whose href is a profile, `https://github.com/<login>`
  (a trailing slash, a query or a fragment don't matter): the login comes from the href, and the link's text is only
  shown. A link elsewhere counts only when its text is a valid login (`[A-Za-z0-9-]+`, maybe with `[bot]`), alone or
  in the bot's `Name (login)`. The marks after a person (`⏳`, `🔒`, `(QA)`, `(PM)`) are read from all the text up to
  the next link, `<br>`, `<li>` or the end of the cell, inline elements such as `<sub>` included.
- Names (`Owner.Name`, `Assignee.Name`; the picker shows `judy_user (Judy Doe)`): the bot writes a person with a
  profile name as `<code>Judy Doe (judy_user)</code>` in the link, else as `<code>judy_user</code>`. The name is the
  profile's free text (HTML-escaped): kept whatever it holds, without control characters, when the login in
  parentheses is the href's; marks are then read only outside the `<code>`. Other forms, a name in the link
  (`<code>login</code> Name`, or a text that isn't the login) or after it, are kept only when there's exactly one that
  looks like a name; otherwise none.
- Approval: a mark, then the people it refers to. Since 2026-11 each mark has a label (`✅ Approved`,
  `🔴 Changes requested`, `🔄 Commented`, `❌ Review requested`), and `❌ No reviewer` alone stands where the cell
  was `❌` with `UNASSIGNED`; only the mark counts:
  - `❌` no decision: the owners currently requested as reviewers, or nobody (`UNASSIGNED`, `No reviewer`);
  - `🔄` an owner only commented and isn't requested again: they owe a decision and need a re-request;
  - `🔴` an owner requested changes (wins over the other marks of the row);
  - `✅` every rule of the row approved: the approvers, `🔒` after those whose approving review contains `/final`;
  - `⏳` after anyone listed who's unavailable.
- Super approvers: after `/request-super-approvers` (newer than any `/cancel-super-approvers`, both counted only from
  JetBrains organization members) the rules come from
  `SUPER_CODEOWNERS` where it has some, from `CODEOWNERS` elsewhere, and a line above the table says so: "Super
  approvers requested: rules from `…` take precedence over `…`. Comment `/cancel-super-approvers` to restore the
  default rules." That line sets `CodeOwnersStatus.SuperApprovers`, read from the same text as the rules.
- Refreshed on pushes, submitted and dismissed reviews, review requests and their removal, base retargeting,
  `/codeowners` and re-runs of the check. An unchanged table isn't re-posted.
- **The table and the check are the source of truth.** The bot resolves team hierarchies (an approval from a
  `kotlin-jvm` member satisfies `kotlin-compiler`), which we don't recompute.
- The comment also carries the "PR commands for maintainers" table and, for tooling, the same catalog as
  `<!-- KPR_COMMANDS:<base64 JSON> -->`. Nothing machine-readable reports a command's state; that comes from the replies below.

**Commands.** The bot reads a command from a regular PR comment whose first line is the command alone or followed by a space
and parameters (`--flag`, `--flag=false`, `--key=value`, `--key="quoted value"`). It ignores edited comments, comments
in reviews, and comments from accounts without write access (no reaction, no reply).
- Once it has dispatched a command it adds 🚀 to the comment. For `/dry-run` and `/safe-merge` that means the build is
  queued; at that moment it minimizes ("resolved") every earlier KotlinBuild comment, so a minimized gate comment
  without a result was superseded. KotlinBuild's own comment follows, usually within ~3 min.
- When it can't, it adds no reaction and posts one reply:
  - `Command rejected: <reason>`, for example "Pull request is not open.", "This command cannot be issued on a draft
    pull request.", "Missing code owners approval - verify the check 'Code Owners Approval' is green.", "Command cannot be
    used on release branches.", "GitHub has not yet finished checking for conflicts with the base branch.", "Pull request
    has conflicts with the base branch that must be resolved before merging.", "A Coordinator build is already in progress
    for this pull request. …", "Commit 'fixup!' is currently [not supported by GitHub](…) - please try `/fixup` command or
    `/safe-squash-merge`" (likewise `amend!` and `squash!`), "Found orphaned fixup! commit(s) …" (with a list of commits),
    "Only JetBrains organization members can issue this command.", "Missing required parameter --target.";
  - or a plain message: "Unable to parse the issued command." (e.g. `/dry-runx`), "Unrecognized parameters: …",
    "Autosquash aborted: …", "Couldn't reach TeamCity - please try again in a few minutes.", "Failed to process command
    due to an unexpected exception.".
- So a reply answers the latest command without 🚀. It's that command's outcome: a rejected dry-run or safe-merge,
  which stays the latest run of its kind until a newer command or run of that kind, even if a build it collided with
  finishes later. It's never outdated.
- `/test-private` replies "Private aggregate run triggered at <url> — use this link to monitor results.", `/cherry-pick`
  replies "Cherry-pick to `<ver>` triggered at <url>". `/review` belongs to another bot: kotlin-safemerge neither reacts
  nor replies.
- `/cancel-coordinator` gets only 🚀, even when nothing runs. The cancelled build's KotlinBuild comment never gets a result.

Our states:
- A `/dry-run` or `/safe-merge` with no reaction and no reply → **requested**; after 10 min → **requested, no response**.
- 🚀 but no KotlinBuild comment yet → **accepted**; after an hour (`acceptedTimeout`) → **accepted, no response**. The
  gate comment usually follows within ~3 min; without one, the coordinator failed before it could post anything, or
  its build never ran. A `/test-public` waits for the Aggregate instead and has no such timeout.
- A KotlinBuild comment without `Quality gate is triggered at` is the coordinator's report on a run it couldn't
  start, so there's no build and no banner: the latest accepted dry-run or safe-merge **failed**, its reason read like
  a gate error's. It's "Changes in the corresponding Merge-Request can't be rebased onto master due to conflicts."
  (followed by the failed git command as `Error:`; `fixup!` commits that don't autosquash end up here too), "ultimate
  contains a branch named <b>, but an open Merge-Request/PR is not found." (no `Error:`; recognized by its
  "…trigger Safe-Merge again."), or an `Error:` alone. With no accepted command left to end, it's ignored.
- A gate comment without a result is **running** only while it's the newest one, isn't minimized, and no dispatched
  `/cancel-coordinator` came after it; otherwise **cancelled**. A dispatched `/cancel-coordinator` also cancels an accepted run.
- Gate comments saying "The quality gate was triggered by Safe-Merge of the [corresponding Merge-Request] in ultimate"
  belong to an ultimate Merge-Request, not to this PR's commands, and are ignored.
- A command comment its author minimized issues nothing: no run, no state, no reason, no "my last command" activity,
  and a dispatched minimized `/cancel-coordinator` cancels nothing. The bot's reply to it is ignored with it (it still
  answers that command, never an earlier one). A minimized rejection under a visible command drops that rejected
  run: the author dismissed it. The bot's own minimizing of superseded gate comments (above) is a different thing:
  those aren't command comments and still read as cancelled.

Checks:
- `Code Owners Approval` (CheckRun): SUCCESS or FAILURE, with the table in its summary.
- `Safe-Merge Coordinator (Kotlin Dev)` (StatusContext).

Query: `comments { authorAssociation reactions(content: ROCKET, first: 5) { nodes { user { login } } } }` and
`... on CheckRun { name conclusion title summary }`.

A successful safe-merge merges the PR, so it moves to Recently merged. The bot merges seconds after it edits the gate
comment to say it passed, so a refresh between the two still sees the PR open (rule 5 of §5 calls it merging).

| Command | Effect |
|---|---|
| `/dry-run [--retry]` | Safe-merge Coordinator in dry-run: full checks on top of the latest master. `--retry` reruns the failed build once, to rule out flakiness. Not allowed on release branches. |
| `/safe-merge [--fixup=false]` | Coordinator in rebase-and-merge mode. Autosquashes `fixup!` commits and force-pushes first (`--fixup`, on by default). Requires a green `Code Owners Approval`, no draft, no conflicts. |
| `/safe-squash-merge [--title=…] [--message=…]` | Coordinator in squash mode. The title and body default to the PR title and description. |
| `/cancel-coordinator` | Cancels the coordinator that's running (dry-run or safe-merge). |
| `/codeowners` | Re-runs the code-owners check, for when it failed unexpectedly or is missing. |
| `/fixup` | Autosquashes `fixup!` commits and force-pushes. Not supported for PRs from forks. |
| `/test-public` | Public Aggregate without rebasing (the release Aggregate on release branches). |
| `/test-private` | Private Aggregate without rebasing. JetBrains organization members only. |
| `/cherry-pick --target=<ver>` | Opens a PR from branch `rrr/<target>/<branch>`. Works on open and merged PRs. See below. |
| `/review` | The auto code review, run by another bot. |
| `/request-super-approvers` | Takes the code owners from `SUPER_CODEOWNERS` where it has rules (the table says so, see Code owners). JetBrains organization members only; not on release branches. |
| `/cancel-super-approvers` | Back to the rules of `CODEOWNERS`. JetBrains organization members only; not on release branches. |

**Release branches** (`releaseBranches`, by default the bot's `^\d+\.\d+\.\d+(-(RC|Beta)\d*)?$`, case-insensitive)
have no coordinator: the bot rejects `/dry-run`, `/safe-merge` and `/test-private` there ("Command cannot be used on
release branches."). Their quality gates are TeamCity builds that a push to `rrr/<release>/…` or `rrrn/<release>/…`
(`releaseRunPrefixes`) starts and that report as status contexts on the head commit: `Aggregate (2.5.0) (2.5.0)` and
the User Projects aggregates, say. `/test-public` reruns the release Aggregate. The release engineer (team
`kotlin-release`, owner of the `*` code-owner rule) approves and merges by hand, seconds apart, once the Aggregate
passed and the other code owners approved: failed User Projects don't stop that, nor does a failed Aggregate the
author explained.

**Cherry-picks:** `/cherry-pick --target=<release>`, by anyone with write access, starts a TeamCity build that
cherry-picks the PR's commits onto the release branch, pushes `rrr/<release>/<branch>` and opens a PR as `KotlinBuild`
(`cherryPickBot`): title `[<release>] <title>`, body exactly `Original pull request: <url> by @<author>`, where the
author is the original PR's, not whoever asked. It sets no assignee (yet) and requests no review; it comments
``Cherry-picked to `<release>` in <url>.`` on the original PR. The PR is then the original author's: they push fixes
to its branch and follow its review. Once assigned, it's the assignee's (§1). A cherry-pick of a cherry-pick names
`KotlinBuild` and stays the bot's unless assigned.

v1 parses dry-run and safe-merge runs, and `/test-public` on a release branch: the bot answers it like the others (🚀
once the build is triggered, a reply when it can't), and the release Aggregate's status context then reports the
build. Elsewhere `/test-public` runs the public Aggregate on the public TeamCity, which reports neither a status nor a
comment: the tool posts it, but has nothing to follow.

**Staleness:** a run triggered before the last push is shown as `outdated`. The result is kept, but greyed out.

**Review dismissal**:
- The bot dismisses only approvals of owners whose files the new changes touch, with "New changes affect files owned by
  this reviewer. Re-review is required.", and requests their review again.
- A rebase, squash, commit split or message amend dismisses nothing, and `/final` reviews are never dismissed.
- Re-requesting a review only notifies the reviewer and doesn't invalidate an approval.
- So GitHub's review states (including `DISMISSED`) are authoritative, and we compute no staleness for approvals.

Top-level comments can be "resolved" (minimized) with the PR Helper browser extension. Minimized comments (`isMinimized`) are ignored by the rules.

Mandatory gates for merging: at least one approval, plus code-owner approvals. CI runs aren't required, because the safe-merge runs the full set of checks anyway.

## 4. Model

```go
type Run struct {
    Kind      RunKind   // DryRun | SafeMerge
    State     RunState  // None | Requested | Accepted | Running | Passed | Failed | Rejected | Cancelled
    Reason    string    // reject reason, retry info
    BuildURL  string
    Started   time.Time
    Updated   time.Time
    Outdated  bool      // triggered before the last push
}
type Reviewer struct {
    Login     string
    Name      string    // the code-owners table's display name, when it has one
    Team      string    // non-empty for team requests
    State     ReviewerState // Pending | Approved | ChangesRequested | Commented | Dismissed
    Final     bool      // 🔒
    Unavailable bool    // ⏳
    At        time.Time
    CodeOwner bool
}
type PR struct {
    Number, Title, URL, Author, Branch string // Author: whose PR it is (§1)
    WebURL           string     // where the PR's page opens (prURL)
    Assignees        []string
    CherryPickOf     *Original  // {Number, URL, WebURL, Author}: the PR a cherry-pick of the bot was made from
    Draft            bool
    Section          Section    // Mine | Review
    Issues           []Issue    // {ID, URL, Source: trailer|branch|title, Resolution: fixed|obsolete|""}, primary first
    LastPush         time.Time
    DryRun, SafeMerge Run       // latest of each kind
    QualityGate      Run        // a release branch's gates as one run (§6)
    Runs             []Run      // history, newest first
    Reviewers        []Reviewer
    CodeOwners       CodeOwnersStatus // OK | Missing(rules…) | Unknown; SuperApprovers while requested
    UnresolvedThreads int
    Base             string
    Release          bool       // Base is a release branch (§3)
    Next             NextAction // Me | Reviewers | CI | Author | Release | Done
    Ready            *Ready     // {Waiting, ReRequest, Comments []string}: rule 6 matched, and what's open but no gate
    Reasons          []Reason   // {Text, URL}: human-readable, first = primary; URL = the page that shows it
}
```

The JSON output is this model plus `"version": 1`. Any UI reads it as its contract; the version is bumped only on a
breaking change (RELEASING.md).

`prURL` (`{repo}`, `{number}`; GitHub's page by default) can send PR pages to another web UI for GitHub PRs. `WebURL`
is it filled in, for the PR and a cherry-pick's original. Every link that opens a PR's page goes there: the `#N`
hyperlinks, `o`, the menu's "Open in browser" and its ⌥ alternate, a cherry-pick's original, the reasons that link the PR, and the URL of the events whose link is
the PR (`notify.command`'s `{url}` and its JSON; a SwiftBar notification opens the interactive view). `URL`
stays GitHub's, and so does what's copied or printed (`y`, "Copy link", the URL lines of `show` without links), as do
the links to a comment, review or thread on the PR.

## 5. "Whose move" rules

Bots (`KotlinBuild`, `kotlin-safemerge`, `*[bot]`) are ignored in every "someone commented" rule.
Slash-command comments (`/dry-run`, `/safe-merge`, …) are nobody's "comment": they're never a new comment and never an
author's reply to a review.
`myLastActivity` is the latest of: last push, my last comment, my last slash command, my last review, my last thread
reply.
A pending review request to someone, made after their activity, hands that activity's move to them: I answered
(usually with a push), now it's their turn. "Made after" is the person's latest `ReviewRequestedEvent` in the fetched
timeline (its last items, so after many commits it may be missing, and nothing is handed over); "pending" means
they're in the review requests now. It applies to rules 2, 3 and 4; the thread or comment still shows in the details.

**Mine:** the first rule that matches sets `Next`. Every rule that matches is added to `Reasons`. Reviewers usually
come after CI, so 2a and 2c wait for a run: while a dry-run or safe-merge is requested or running (rule 5) they don't
set `Next` and their reasons come after all the others, so the PR is CI's (unless an earlier rule makes it mine), with
"re-request…" or "assign reviewers…" as secondary lines; once the run passed, they make it mine (and the TUI hints
`A` either way). A failed run is rule 1's.
1. **Me:** the latest dry-run or safe-merge failed (and isn't outdated), was rejected for a cause of mine, or got no
   response → "safe-merge failed 2h ago", "safe-merge failed: <error>" (§3), "dry-run rejected: <reason>", "dry-run
   accepted 1h ago, no response"; or it's a safe-merge that passed (rule 5) and the PR is still open 10 minutes after
   the gate comment said so → "safe-merge passed 15m ago, not merged". Whose a rejection is, by the bot's reason
   (§3):

   | Reason | Whose |
   |---|---|
   | "Missing code owners approval - verify the check 'Code Owners Approval' is green." | reviewers': not my move, the run stays in the history and the other rules decide (typically "waiting: …"; after an approval rule 6 says ready) |
   | conflicts with the base branch, "not yet finished checking for conflicts", `fixup!`/`amend!`/`squash!` commits, orphaned fixups, a draft, "A Coordinator build is already in progress", any other or unknown reason | mine |

   Matched by the reason's start (`classify.ReviewersToFix`). A run's notification (`runRejected`, §14) doesn't depend
   on whose move it leaves.
1a. **Me:** GitHub reports conflicts with the base branch (`mergeable: CONFLICTING`; `UNKNOWN` means it's still
    computing and is ignored) → "conflicts with master, rebase". Not when rule 1 already says it: a rejection or a gate
    error for the conflicts ("has conflicts with the base branch", "has merge conflicts", "due to conflicts", "new
    conflicts appeared"; `classify.ForConflicts`).
2. **Me:** a reviewer's latest opinionated review is CHANGES_REQUESTED, newer than my last push, and they weren't
   re-requested since (a re-request without a push says "I answered, your turn").
2a. **Me** (after a run going on): a code owner is marked `🔄` (commented and needs a re-request), or an assignee of a
    missing rule requested changes before my last push and isn't requested now (the bot keeps `🔴` after the push,
    and GitHub doesn't ask them again) → "re-request review from alice_user"; one reason lists every such owner:
    "re-request review from alice_user, bob_user".
2b. **Me:** a missing code-owner rule where every listed owner who hasn't reviewed is `⏳` → "all owners for /analysis/ unavailable".
2c. **Me** (after a run going on): a missing code-owner rule nobody was asked for: the bot shows `UNASSIGNED`, the rule has owners besides me,
    and none of them, nor a team of it, is requested now (the table lags behind a request, so the live requests
    decide) → "assign reviewers for /analysis/"; one reason lists every such rule's first path. A rule without owners
    (`#NO_OWNERS`) isn't one: any reviewer's decision covers it.
3. **Me:** an unresolved, non-outdated thread whose last comment isn't mine, and whose author wasn't re-requested
   since that comment.
3a. Not mine while a safe-merge is requested, running or merging (rule 5): a thread of rule 3 whose last comment came
    before my last slash command. Starting the merge let it go, so it doesn't set `Next` and its reason ("1
    unresolved thread from alice_user") comes after all the others. A dry-run doesn't let threads go, nor does a
    safe-merge that failed or was rejected: rule 3 has them again. A thread comment after the command is rule 3's.
4. **Me:** a non-bot comment from someone else after `myLastActivity`. One event gives one reason: comments in threads
   that rule 3 reports, and reviews that consist of thread comments, don't count again. A comment, commenting review
   or thread comment whose author submitted an APPROVED review at the same time or later doesn't count: the approval
   is their last word (an unresolved thread awaiting my reply is still rule 3). Nor does one whose author was
   re-requested since.
5. **CI:** a run is requested or running; or the latest run is a safe-merge that passed and isn't outdated, on a PR
   still open: the bot is merging it → "safe-merge passed 1m ago, merging", for 10 minutes since the gate comment's
   last edit (then rule 1). A failed merge is an `Error:` in that comment, so rule 1's.
6. **Me (ready):** `Code Owners Approval` is green, there's at least one approval, and nothing is in progress (rule 5) → "ready to /safe-merge".
   A missing or outdated green dry-run doesn't block this (CI isn't a gate), but it's added as a hint: "no fresh dry-run".
   Nor does what the reason says along (`Ready`), in this order, each part only when there's someone:
   - ", waiting: alice_user": the people whose review is requested now, whoever asked and whether they own anything.
     Not teams: a team's request may stay after one of them reviewed (rule 7 lists them);
   - ", re-request review from bob_user": a reviewer's change request from before my last push stands, and they
     weren't requested again (2a for anyone, not only a missing rule's assignee);
   - ", 2 comments from carol_user": comments, reviews and thread comments since `myLastActivity` that rule 4 leaves
     out because their author approved at the same time or later, and an approval's own text besides `/final`. Not those of a thread rule 3 reports, nor of someone re-requested since. Linked to the latest.

   So "ready to /safe-merge, waiting: alice_user, 1 comment from carol_user". Someone who only commented, with no
   request since, isn't waiting: GitHub drops a request on any review, and a re-request asks them again. When nobody is
   waiting or to re-request any more, the PR is notified again (§14).
7. **Reviewers:** pending requests or missing code owners → "waiting: alice_user, bob_user": the requested people and
   teams, then the assignees of the missing rules (not the ones of 2a, nor the ones of 2 who requested changes
   since my push), or "waiting: code owners" when the check fails and nothing else names anyone, the missing rules'
   assignees included (and 2c doesn't fire). On a ready PR (6) only the teams: rule 6 names the people.
8. **Me:** none of the above, for example no dry-run yet → "no dry-run yet".

**Mine on a release branch** (§3): no dry-run or safe-merge, so rules 1, 5, 6 and 8 work on the gates, the head
commit's status contexts, instead. Only the release Aggregate (`Aggregate (<version>) (<version>)`, the one
`/test-public` reruns) blocks: the release engineers merge with the User Projects red and nobody answering, so those
are hints, "quality gate failed: … (not blocking)", "quality gate running: … (not blocking)". The reviewers don't
wait for CI (2a and 2c set `Next` while the Aggregate runs): it starts on every push and runs for hours. A gate
*fails* in `FAILURE` or `ERROR` and *runs* in `PENDING` or `EXPECTED`.
1. **Me:** the Aggregate failed and I (the author) haven't commented (or replied in a thread, or reviewed) since its
   `createdAt` → "quality gate failed: Aggregate (2.5.0) (2.5.0)", linked to its build. Commenting answers it: it
   stays as a hint, "… (commented since)", and doesn't block 6. A push answers it too, the new head commit having
   gates of its own, and so does a `/test-public` ("… (/test-public since)"). A rejected dry-run or safe-merge, or
   one with no response (typed by hand), is only a hint.
1′. **Me:** my latest `/test-public` was rejected or got no response → "test-public rejected: <reason>",
    "test-public requested 15m ago, no response".
1a. **Me:** conflicts, as above ("conflicts with 2.5.0, rebase").
1b. **Me:** no gate, and the branch starts with none of the `releaseRunPrefixes` → "no quality gates: the branch
    doesn't start with rrr/2.5.0/ or rrrn/2.5.0/". Gates on another branch (started by hand) count as gates.
2–4. As above.
5. **CI:** my `/test-public` is requested or accepted → "test-public accepted 5m ago"; the Aggregate runs →
   "quality gate running: Aggregate (2.5.0) (2.5.0)"; or it hasn't reported yet, on a release-run branch or with
   other gates → "the Aggregate hasn't started, pushed 5m ago". A test-public run ends when the Aggregate reports
   after it: it takes the Aggregate's state and build.
6. **Release:** what's left is the release engineer's (*ready for release*): the Aggregate passed, or failed and I
   answered, no test-public waits, at least one approval, no changes requested since my push, no conflicts, and every
   code-owner rule approved but the `releaseTeam`'s (`kotlin-release`, `*`): their approval is part of the code
   owners, so the check stays red until they give it, right before merging → "waiting for the release engineer:
   olivia_user" (the release rule's assignees), or once they approved, "approved, waiting for the release engineer to
   merge".
7. **Reviewers:** as above, unless 6 says it.
8. **Me:** none of the above → "no approvals and no pending requests", "code owners unknown, try /codeowners" or
   "check the PR".

**Review:** only a request brings a PR to me. Author pushes, author replies and thread replies don't: they arrive by email.
`show` still lists the threads, for information.
1. **Me:** requested from me personally, and I have no review after the latest request event. This covers re-requests.
A release engineer's review (on a release branch, a member of the `releaseTeam` team in a rule of the code-owners
table) goes by readiness instead of the request: their approval is the last one and they merge right after it, so
requested or not, it's theirs once the PR is ready for release (Mine's 6 on a release branch), and until then it
waits, hidden, whatever a request says. These come first:
- **Me:** ready → "ready to approve and merge", or "approved, ready to merge", linked to the PR, whose button
  merges it.
- **CI** (hidden): not ready, the Aggregate or a `/test-public` still running → as Mine's 5.
- **Author** (hidden): not ready, a failed Aggregate the author didn't answer (a comment of theirs; mine doesn't
  count), conflicts or changes requested.
- **Reviewers** (hidden): not ready otherwise → "not ready to merge yet: waiting for the other reviewers".
- The gates' hints, as in Mine, for them to judge.
2. **Done:** I approved. Hidden until I'm re-requested, whatever happened since.
3. **Author:** anything else, e.g. I commented or requested changes and wasn't re-requested. Hidden unless `--all`.

Every rule lives in one `classify` package, with a test per rule.

## 6. CLI

```
gh kotlin-prs [--pr <number> [--post <command>]]  # TUI on a TTY, otherwise `list` (§12)
gh kotlin-prs list [--mine|--review] [--waiting-on-me] [--all] [--no-teams] [--no-merged]
                   [--format table|json|swiftbar] [--max-age DURATION]
gh kotlin-prs show <number> [--max-age DURATION]  # details: reviewers, run history, threads, reasons
gh kotlin-prs config [path|init [--force]]  # effective config with sources, its path, a commented template
gh kotlin-prs run <number> <command> [--yes]  # post a bot command (§8): dry-run, dry-run-retry, safe-merge,
                                              # cancel-coordinator, fixup, codeowners, test-public
gh kotlin-prs run <number> request-review [login...] [--yes]  # request a review from code owners (§8)
gh kotlin-prs swiftbar install [--dir D] [--interval 30s] [--max-age 3m] [--force]  # the menu-bar plugin (§15)
gh kotlin-prs swiftbar script [--interval 30s] [--max-age 3m]  # its script, for a manual install
gh kotlin-prs swiftbar update [--dir D] [--interval I] [--max-age A]  # the installed plugin, with this script
gh kotlin-prs open <number>        # browser
```

- Table rows: `❯ #90005  KT-990003 +1 <title⋯>  DR ✓  SM -  1/2 ✓  2 threads  <primary reason>`. Rows where `Next = Me` come first in each section.
  Review rows have the author after the title (cut at 12, linked to the profile), in `list`, the TUI and the menu-bar
  plugin alike; the title keeps its width, so those rows are wider.
  The issue column is the primary issue plus how many more; `show` lists them all: `KT-1 (fixed) ∙ KT-2 (related) ∙ KT-3 (branch)`.
  `1/2 ✓` is approvals out of the people reviewing, then the code-owners verdict. On a release branch `QG ✗` takes the
  DR cell and SM stays empty: the Aggregate, the gate that blocks, as one run (`qualityGate`), as the rules see it
  (§5): failed while that isn't answered, else the waiting test-public, running, failed (answered), passed, or `-`
  before it reports; linked to its build.
- Symbols are single-width text characters only: no emoji, nothing East-Asian-ambiguous, since terminals draw those
  double-width and break the columns. `--icons ascii` (config `icons`) switches to pure ASCII. The legend is in `--help`
  and the README.
- `show` spells out the code-owner bot's marks instead of symbols. A rule line starts with ✓ / ✗ (ascii `+` / `x`),
  the people line under it says the mark: `❌` → `no review: erin_user` (`no reviewer assigned` without assignees),
  `🔄` → `commented, review not re-requested: alice_user, bob_user`, `🔴` → `changes requested: bob_user`, `✅` →
  `approved: trent_user (final), carol_user`, then `∙ owners: …`. `🔒` / `⏳` become `(final)` / `(unavailable)`
  after the login, `(final, unavailable)` if both. Reviewer flags are words too: `code owner, final`,
  `code owner, needs a re-request`, `unavailable`, and so are their states (`changes requested`). The code-owners heading
  is the verdict, as in the menu bar (§15): `Code owners: 2 rules need approval`, `approved` once the check passed
  (whatever rows the bot's table hasn't caught up on), `approval missing` when it failed with no table, else the state;
  `Code owners (super approvers): …` while super approvers are requested.
  The runs list a release branch's quality gate first, as in the menu bar (§15), unless it is one of them (a
  `/test-public` waiting for the gate, or one the gate answered, with its build, and not outdated). They time a run
  the gate reported (one with a build) `started 9h ago`, as in the menu bar, since a failed run's reason, when it has a time, gives its end; a command
  or a coordinator's abort keeps its own comment's time, the quality gate its status's.
- Reasons link the page that shows them: a failed or running run → its build; a rejection or bot failure reply → that
  reply; "requested, no response" and "accepted" → the command; "changes requested by X" → that review; "re-request review
  from X" → the PR (`prURL`, §4); unresolved threads → the newest one's last comment; a new comment → that comment; "ready to
  /safe-merge, … comments from X" → the latest of them. "waiting: …" and a plain "ready to /safe-merge" have no link.
  The DR / SM cells link their run's build, or its comment before a build exists (a ⊘ links the rejection).
- Hyperlinks (OSC 8): the PR number links the PR (`prURL`), issue IDs link `issueURL`; in `show` also builds, reviewer logins and
  teams, and threads (their first comment). `--hyperlinks auto|always|never` (config `hyperlinks`): auto links only when
  stdout is a terminal, JSON never. Widths and truncation treat the escapes as zero-width; without a terminal, `always`
  keeps the links and drops the colors. Linked text is underlined and blue unless it has a color of its own; status
  symbols inside a link (the ✗ of `DR ✗`, a `~` prefix) stay clickable but keep exactly their own style.
- With links on, `show` prints no raw URLs: a build is a short label linked to it, `build <id>` from the URL's last
  path segment (the URL without scheme and host if that isn't a number), and the header drops the PR URL line, the
  `#N` being its link. With links off, both URLs stay in full: plain output is the only way to get them there.
- Exit codes: 0 ok, 1 error, 2 bad usage.

## 7. TUI (bubbletea + bubbles + lipgloss)

- **List screen:** the sections with the same rows as the table (the section flags of the bare command apply), the
  selected row in reverse video, plus a status bar showing the last refresh, errors and the rate limit (§12), and
  above it, on every screen, a faint line for a newer release (§16). On a
  narrow terminal the reason column narrows first, then the title, down to 20 and 16 columns; past that lines are cut.
- **Detail pane** (`enter`, `esc` back): the `show` view at the terminal's width, scrollable (`j`/`k`, `pgup`/`pgdown`).
  A merged row comes from the search, so its detail fetches the PR in full. It shows:
  - all reviewers with state and time, and the name the code-owners table shows (`judy_user (Judy Doe)`);
  - code-owner rules with what's missing;
  - run history with TeamCity links;
  - unresolved threads (author, path, first line);
  - all reasons.
- **Keys:** `↑↓/jk` select (`g`/`G` first/last), `enter` details, `o` open the PR (`prURL`), `b` open its newest build (or the
  bot comment before a build exists; on a release branch with no run of a command, its quality gate's build), `y` copy its URL (GitHub's, whatever `prURL`; system clipboard, else OSC 52), `Y` its branch name (as `show`
  prints it), `r` refresh, `/` filter (over the cells' text; `enter` keeps it, `esc` clears it), `tab`/`shift+tab`
  next/previous section, `a` toggle `--all`,
  `?` help with the symbol legend (scrollable), `q` quit; `ctrl+c` always quits. The commands of §8, in the list and
  in the details: `D` dry-run, `R` dry-run --retry, `M` safe-merge, `C` cancel-coordinator, `F` fixup, `O` codeowners,
  `T` test-public, `V` review, `S` request-super-approvers, `U` cancel-super-approvers, and `x` for a menu of the ones that can be posted now; `A` requests a review (§8). Config `keys` rebinds them by action
  (`config.Actions`: up, down, first, last, pageUp, pageDown, nextSection, previousSection, details, back, filter, all,
  open, build, copy, copyBranch, actions, dryRun, dryRunRetry, safeMerge, cancelCoordinator, fixup, codeowners,
  testPublic, review, requestSuperApprovers, cancelSuperApprovers, requestReview, refresh, help, quit): a key or a list replaces that action's keys. An unknown action, an action without keys, or a key bound twice is a config error.
  Inside the filter, enter and esc are fixed.
- **Refresh:** in the background every `refresh` (3m) and on `r`. The UI never blocks while a fetch runs; a spinner
  shows it. One fetch at a time: `r` during a refresh only notes "already refreshing", and the timer waits for it. `r`
  within 5s of a successful refresh notes "refreshed 2s ago" instead; after a failed one it retries at once. Rows are classified again every 30s between refreshes, so their ages keep moving.
- **Actions:** see §8. A command's key asks `Post /safe-merge to #90006 (title⋯)? [y/N]` in the status bar: only `y`
  posts, any other key (enter and esc too) cancels with "not posted". A command that can't be posted now says why
  instead of asking. `x` lists the commands that can be posted on the PR now, each with its key; its key, or the
  movement keys and enter, picks one, which then asks the same way; any other key closes it.

## 8. Actions and safety

- An action posts one of the bot's commands as a regular PR comment with exactly the command's text
  (`POST /repos/{repo}/issues/{n}/comments` with gh's token, never a review comment), so everyone sees it, or requests
  a review (below). Those are the only writes the tool makes: `list`, `show`, `config` and the TUI's refreshes never
  write.
- The commands (`internal/actions`):

  | Name | Comment | What the bot does |
  |---|---|---|
  | `dry-run` | `/dry-run` | runs the checks on the PR rebased onto the latest master, without merging |
  | `dry-run-retry` | `/dry-run --retry` | the same, restarting once when it fails |
  | `safe-merge` | `/safe-merge` | the same checks, then a rebase-merge into master; `fixup!` commits are squashed first |
  | `cancel-coordinator` | `/cancel-coordinator` | cancels the dry-run or safe-merge build that's running |
  | `fixup` | `/fixup` | squashes `fixup!` commits into their targets and force-pushes the branch, no checks |
  | `codeowners` | `/codeowners` | re-runs the code-owners check and refreshes its table comment |
  | `test-public` | `/test-public` | runs the public Aggregate on the PR's head without rebasing; on a release branch, its Aggregate (§3) |
  | `review` | `/review` | another bot (Kodee) runs the auto code review and answers in a comment, which may take 15 minutes or more; JetBrains organization members only; nothing tracks it here |
  | `request-super-approvers` | `/request-super-approvers` | the code owners come from `SUPER_CODEOWNERS` where it has rules (JetBrains members only) |
  | `cancel-super-approvers` | `/cancel-super-approvers` | the code owners come from `CODEOWNERS` again |

  Not in scope: `/safe-squash-merge`, `/cherry-pick`, `/test-private`, and `/safe-merge`'s `--fixup=false`: they need extra input or report differently.
- Checked before posting (`actions.Check`), each refusal with its reason:
  - only on your own PRs, open (not merged, not closed);
  - a dry-run or safe-merge never on a release branch (§3): the bot rejects them there ("#N merges into the release
    branch 2.5.0, where the bot runs no dry-run");
  - a dry-run or safe-merge only while no dry-run or safe-merge is requested or running: the bot runs one
    coordinator build per PR and rejects a second one ("A Coordinator build is already in progress"). A request the bot
    never answered ("no response") doesn't count, so it can be posted again;
  - a dry-run or safe-merge only on a PR without conflicts (`mergeable` isn't `CONFLICTING`): the bot rejects it,
    so it's refused locally ("#N has conflicts with the base branch; rebase first"). `UNKNOWN` (still computing)
    doesn't refuse;
  - `/safe-merge` only on a PR that isn't a draft and is approved: at least one approval and a green
    `Code Owners Approval`. A draft takes every other command;
  - `/cancel-coordinator` only while a dry-run or safe-merge is requested or running, one with no response too:
    its build may still run (a later run's "A Coordinator build is already in progress" says so), and the bot
    takes a cancel with nothing to cancel;
  - `/codeowners` only while its check is missing or failing;
  - `/request-super-approvers` and `/cancel-super-approvers` never on a release branch (the bot rejects them there), the
    request only while the code owners are the regular ones, the cancel only while they're the super approvers (§3's
    line above the table); `/review` on any of your open PRs;
  - `/test-public` anywhere; on a release branch neither while a test-public is requested or accepted nor while its
    Aggregate runs ("Aggregate (2.5.0) (2.5.0) is already running on #N"). Elsewhere nothing tracks it, so only the
    TUI's "just posted" guard stops a second one.
  The bot still has the last word (conflicts GitHub hasn't computed yet, stacked PRs, `amend!` / `squash!` commits); its rejection shows as the
  run's state.
- CLI: `run <number> <command>` fetches the PR live, checks the command, prints the PR's number and title and the exact
  comment, and asks `Post this comment? [y/N]`: only `y` or `yes` posts. `--yes` skips the question; without a terminal
  and without `--yes` it refuses (exit 2) before fetching anything. It prints the new comment's URL. A refusal or a
  failed post exits 1. Escape sequences in the answer are dropped first: gh asks the terminal for its background
  (OSC 11, then CSI 6n) before it runs the extension, and reads the replies itself, but a late one (after its 5s wait)
  would reach the question's stdin ahead of the answer. The tool itself never queries the terminal.
- TUI: the keys and the menu of §7. A posted dry-run or safe-merge shows as requested straight away, until a refresh
  that started after the post shows what GitHub has; until then the same command isn't posted again on that PR. A
  failed post shows in the status bar. A PR becoming my move right after my own post isn't notified (§14).
- After a post, from `run` or the TUI, the PR's cached details are dropped (`github.ForgetPR`: its own entry and
  every details batch holding it), so the next fetch of it, the menu-bar plugin's next run say, is live and shows
  what the bot made of it. A refusal, a declined question or a failed post keeps them.
- Demo mode never posts: `run` refuses, and the TUI pretends a post or a review request (nothing is called; the
  note starts with "demo: not sent:"), showing it as a real send would until the next refresh, for the recordings.

**Review requests** (`request-review`, `internal/actions`), for a re-request after a round of review and for the first
assignment of a rule nobody was asked for (§5, 2a and 2c):
- One `POST /repos/{repo}/pulls/{n}/requested_reviewers` with `{"reviewers": [logins]}` per confirmation, all the picked
  people at once (one timeline event, one refresh of the bot's table). GitHub adds them to the requested reviewers and
  re-requests those who reviewed already; a 422 requests nobody, and is reported as it is. Never a team request.
- Only people of the bot's code-owners table can be asked: per row (a subsystem), its owners besides me, in table
  order, then the `(QA)` and `(PM)` members, then the `⏳` ones (still selectable). Rows without owners
  (`#NO_OWNERS`), or owned only by me, aren't offered. Each person has hints: what they did on the PR (`approved`,
  `changes requested`, `commented`, `requested`) and `also <path>` for the other rows they own.
- A row's status: `unassigned`, `requested: x` (or `requested` for a request the table doesn't show yet),
  `re-request: x` (`🔄`), `changes requested: x`, `✓ x`. It needs me when it's unassigned with nobody requested, or
  `🔄`; it's covered when it's approved or an owner of it is requested now.
- The default picks, for a re-request: the `🔄` owners not requested again yet, and the reviewers who requested changes
  before my last push, both among the table's people. Never an approver (a request doesn't dismiss an approval), and
  nobody whose approval was dismissed (the bot re-requests those itself). A first assignment has no default.
- Checks: only on my own open PRs, drafts included; at least one person; only the table's people.
- CLI: `run <number> request-review [login...]` asks the logins given, or the default picks, with the usual question
  (`Request this review? [y/N]`, `--yes`). Without logins and without default picks, or with a login the table doesn't
  have, it refuses with the candidates per row. After the request it drops the PR's cached details, so the next run
  fetches them.
- TUI: `A` (`requestReview`), in the list and the details, or `--pr N --post request-review` after a live refresh,
  opens a modal tree on the PR: a node per row, `▾ /path/ +N` with its status on the right, then `[ ]`/`[x]` per
  person with their marks (`(QA)`, `⏳`, dimmed) and hints. The rows that need me are open, the others closed; a row
  with a pick shows `→ login` instead of its status. `space` picks or unpicks (in every row of that person; on a row,
  it opens or closes it), `←`/`→` close and open, `enter` asks in the status bar, like a command,
  `Request a review of #N from a, b? [y/N]`: `y` sends everyone picked, even with rows left uncovered, any other key
  goes back to the picker with the picks kept. The `back` action (`esc`, `backspace`, rebindable) cancels. On the
  selected PR with a 2a or 2c reason the status bar hints `A re-request`, `A assign reviewers`, or with both
  `A request review` (none otherwise; the hints that don't fit are dropped from the end), and the `x` menu ends with
  "request review…" on my open PRs, which opens the picker. The footer: `3 of 4 subsystems covered ∙ will request: judy_user`. Like a command (above): checked first, not
  twice before a refresh that started after it, the people shown as requested until then (the data classified as if
  GitHub had the request, so 2a and 2c no longer fire), no notification of my own doing; a failure shows in the
  status bar. The PR's cached details are dropped after, as in the CLI.

## 9. Config

`~/.config/gh-kotlin-prs/config.yml` (`$XDG_CONFIG_HOME`), or `--config PATH`, or `$GH_KOTLIN_PRS_CONFIG`. Every key is
optional, and the defaults are for Kotlin. The default location may have no file (all defaults then), but a file named
by `--config` or `$GH_KOTLIN_PRS_CONFIG` must exist: else `list`, `show`, `run`, the TUI and `swiftbar install`/`script`
fail with `config: <path> (from --config) doesn't exist`, and the plugin shows that in its menu. `config` and
`config path` still answer (`config` marks the file not found), and `config init` creates it. A file that doesn't load
(bad YAML, a key set twice, a value out of range) fails `list`, `show`, `run`, the TUI and `config` with why first and
the file last, on one line: `config: line 2: mapping key "prURL" already defined at line 1 (in <path>)`. `swiftbar
install`/`script` don't read it: the plugin shows the error in its menu when it runs, which cuts the line, and the
tooltip has it all. `notify` serves the TUI
and the menu-bar plugin: `events`, `command` and `timeout` apply to both, `terminal` and `bell` to the TUI, `swiftbar`
to the plugin (§14). `config` prints each value with its source (default, file, flag) as YAML that reads back as the
same config: the maps (`keys`, `notify`) as blocks, a line and a source per sub-key, the source comments aligned per
block unless a line is longer than 60 columns. Values are quoted only where plain YAML wouldn't read back the same.
`config init` writes the same layout with every key commented out, so later default changes still apply.

```yaml
repo: JetBrains/kotlin
bots: [KotlinBuild, kotlin-safemerge, kodee-bot]
gateBot: KotlinBuild
ownersBot: kotlin-safemerge
cherryPickBot: KotlinBuild   # opens the cherry-picks; empty: not looked for
releaseBranches: '(?i)^\d+\.\d+\.\d+(?:-(?:RC|Beta)\d*)?$'   # release branches (§3)
releaseRunPrefixes: ['rrr/{base}/', 'rrrn/{base}/']   # their quality gates run on pushes to these
releaseTeam: kotlin-release   # its members merge them
teams: []                 # slugs for --teams
refresh: 3m
startupMaxAge: 30m        # the TUI starts from cached data at most this old
requestedTimeout: 10m
acceptedTimeout: 1h       # a dry-run or safe-merge with 🚀 and no gate comment after this long: "no response"
icons: unicode            # or ascii
issueProjects: [KT, KTIJ, KTI]
issueURL: https://youtrack.jetbrains.com/issue/{id}
prURL: https://github.com/{repo}/pull/{number}   # where links open a PR's page (§4)
hyperlinks: auto          # always, never
keys: {}                  # TUI keys by action, e.g. {copy: c, refresh: [r, F5]}; `?` lists the defaults
notify:                   # notifications; unset keys keep these defaults
  events: [runPassed, runFailed, runRejected, myMove, changesRequested, reviewRequested, merged, update]   # TUI and plugin
  terminal: auto          # TUI only: osc9, osc777, osc99, none
  bell: false             # TUI only
  swiftbar: true          # menu-bar plugin only: its notification through SwiftBar
  command: []             # TUI and plugin, e.g. [notify-send, "{title}", "{body}"]
  timeout: 10s            # TUI and plugin: for the command
updateCheck: true         # look for a newer release (§16)
```

## 10. Layout, tests, release

```
main.go
internal/github/    queries, fetch, raw types
internal/cache/     raw responses with their fetch time (§13)
internal/classify/  bot parsing, rules → model
internal/listing/   fetch the sections, classify them with any clock, --all / --waiting-on-me
internal/model/
internal/render/    table, json
internal/tui/
internal/actions/   the bot commands and when they may be posted
internal/notify/    events from two snapshots, terminal notifications, the command hook
internal/swiftbar/  the menu-bar plugin: its menu, script and notifications
internal/update/    a newer release of the tool, and how gh installed this one (§16)
testdata/           raw GraphQL responses + golden outputs
scripts/fetch-fixtures.sh
```

- Tests never touch the network: raw response → model (golden JSON) → table (golden text), plus one unit test per rule in §5.
  Fixtures are real responses passed through `scripts/anonymize` (pseudonyms, filler text, fake numbers; see the README).
- Scaffolded with `gh extension create --precompiled=go kotlin-prs`, which includes the `cli/gh-extension-precompile`
  release workflow. CI runs `scripts/check.sh`.
- Dev install: `go build && gh extension install .`

## 11. Roadmap

- **v0.1.0, read-only CLI:** everything above except the TUI and actions: `list`/`show` with table and JSON output,
  issues from trailers, hyperlinks, `--icons`, the config commands. The gate is real use: tune the rules of §5 on the
  maintainer's own PRs and reviews until the "whose move" column is right without second-guessing.
  Public-release checklist: license, a review of §3 (only publicly observable behavior), a privacy grep over the whole
  history (fixtures, tests, docs), the repo description and topics (`gh-extension`), README install from GitHub
  (`gh extension install dimonchik0036/gh-kotlin-prs`).
- **v0.2.0, TUI (read-only) + cache + notifications:** §7, §12, §13, §14.
- **v0.3.0, actions** in the CLI and the TUI, with confirmation (§8).
- **v0.4.0, the SwiftBar menu-bar plugin** (§15).
- **Later:** a daemon (background refresh and notifications without the TUI or the plugin, reusing §13 and §14), an
  MCP mode, snoozing PRs, shell completion. gh doesn't pass completion on to extensions (`gh __complete kotlin-prs ""`
  answers nothing, and aliases aren't resolved), so it needs a hook that wraps gh's own completion.

## 12. CLI and TUI

- From v0.2.0, a bare `gh kotlin-prs` opens the TUI when stdin and stdout are terminals and prints `list` otherwise, or
  with `--format json`. `list` and `show` stay plain output for scripts, pipes, JSON and SwiftBar. Changing what the bare
  command does is user-visible: CHANGELOG. The TUI ignores `--max-age` (every refresh fetches) and `--debug` (stderr is
  the screen).
- `gh kotlin-prs --pr N` opens the TUI on N's details (`esc` goes to the list); `--post <command>` with it also asks
  to post that command, the same question as its key, once a live refresh shows the PR's state (never on cached data,
  and only if the details are still shown). Only `y` posts. Both need a terminal.
- **Startup:** with a snapshot in the cache whose every part is at most `startupMaxAge` (30m) old, the TUI shows it at
  once and refreshes behind it; otherwise it shows "Loading PRs from GitHub⋯" until the first response. After midnight
  UTC the merged search has a new key, so it falls back to the previous day's (`listing.Cached`). When the search's PRs
  changed since their details were fetched (or another `list` flag fetched another set), it takes the newest details
  entry of the account and repo instead, still within `startupMaxAge`; PRs missing from it appear with the refresh.
  `startupMaxAge: 0` always waits for GitHub.
- **Status bar** (the last line): `updated 2m ago ∙ next refresh in 1m`; while refreshing `⠋ refreshing⋯ (cached 12m
  ago)`; after a failure the data stays on screen with `✗ refresh failed: <error> (updated 14m ago) ∙ r to retry`.
  The rate limit shows only when less than a tenth of it is left (`! API budget 312/5000, resets 18:00`), or as the
  error when a request was refused for it, and only from live responses, never the cache. Notes such as `copied <url>`
  stay for 4s, in place of `next refresh in`; key hints are on the right, the last ones dropped when they don't fit.
  Single-width symbols only, as in the CLI: `⟳ ✗ !` rather than emoji.
- One rendering source: the TUI list rows and the `list` table come from the same row and cell code (same columns,
  symbols and reasons), and the TUI detail pane reuses the `show` renderer. The TUI only adds selection, the detail
  pane, the filter, the status bar and refresh. In `internal/render`: `Blocks` are the sections (title, sorted rows,
  the "nothing here" and `--all` notes), a `Row` is a PR as `Cell`s (column, plain text, link target, an optional
  max width cut with the ellipsis, rendered with or without links), `Lines` aligns rows into columns, and
  `DetailView` is the `show` text cut to a given width.
- Commands (§8): `run` and the TUI share the checks (`actions.Check`) and the post (`github.PostComment`). The TUI's
  status bar holds the confirmation (`Post … ? [y/N]`) and a failed post; `x` shows its menu over the bottom of the
  list or the details.

## 13. Cache and state

- **Cache:** the raw GraphQL responses with their fetch time in `$XDG_CACHE_HOME/gh-kotlin-prs/` (default
  `~/.cache/gh-kotlin-prs/`). Classification always re-runs with the current clock, so cached data still ages correctly
  ("failed 2h ago" keeps moving).
  - One file per query, `<operation>-<scope>-<hash>.json` (`Sections`, `PullRequests`, `PullRequest`, `LatestRelease`): the scope hashes
    the account (gh's host and token, never stored), the operation and its variables (the repo, the merged cut-off
    day), the hash also the query text (the PR numbers of a details query). A file is `{"format": 1, "fetchedAt": …, "data": <the response's data as GitHub sent it>}`, mode 0600.
    The details of ~40 PRs are about 1 MB.
  - Every successful fetch writes its file atomically (a temp file renamed over it) and drops files not written for
    3 days. A failed fetch writes nothing.
  - An unreadable file (corrupt, another `format`, data that doesn't decode) is a miss: `--debug` notes it and the
    next fetch overwrites it. The cache never fails a command, and neither does a failed write.
  - Demo mode (`GH_KOTLIN_PRS_DEMO`) neither reads nor writes it.
  - `cache.Offline` answers queries from the cache only (any age, or up to a bound) and reports the oldest entry it
    used: the TUI starts from it (§12). For the operations in its `Fallback`, a miss takes the newest entry of the same
    scope by its stored `fetchedAt`, still within the bound.
- The CLI fetches every time by default; `--max-age DURATION` (`list` and `show`) lets it use a cache entry younger
  than that, per query: `list`'s search and its details are separate entries. `--max-age 0` always fetches. The TUI
  shows the cache at start and refreshes in the background.
- **State**, separately in `$XDG_STATE_HOME/gh-kotlin-prs/`: what was seen, snoozes, and the last notified status per PR.
  Deleting the cache never loses state.

## 14. Notifications

- In the TUI from v0.2.0, in the menu-bar plugin from v0.4.0 (§15), later in the daemon. In the TUI they come from
  diffing two consecutive live refreshes (`notify.Diff` over the classified rows, hidden ones included): never the first
  load, never the cache snapshot the TUI starts from, and a failed refresh keeps the last good one as the baseline. A
  restart starts a new baseline, so it repeats nothing but misses what changed while it was closed; keeping the last
  notified state (§13) is for later, with the daemon.
- The baseline is settled (`notify.Settle`), so that GitHub answering with less than it knows, as it does while it's
  degraded, notifies nothing twice once the full answer is back:
  - a PR whose conflicts GitHub hasn't checked yet (`mergeable` UNKNOWN), which had conflicts, keeps them and its move
    (Next) in the diff and the baseline: conflicts showing again aren't news, conflicts after none are;
  - a merged PR stays merged in the baseline while it's in Recently merged (§1, 24h), whatever the snapshot has: a search
    missing it, or still finding it open, makes no second `merged`;
  - a PR of Review that the snapshot doesn't have there stays in the baseline for one snapshot more: a search missing
    it once makes no second `reviewRequested`, a request removed and made again later does.
- Events (config `notify.events`, all on by default):
  - `runPassed`, `runFailed`, `runRejected`: the latest dry-run or safe-merge of my PR reached that state, a new run or
    the one seen before; not when it's outdated. The link is the build, or the bot's reply for a rejection, whose
    reason is the body;
  - `myMove`: a PR of mine became my move, unless a run failing or being rejected, or new changes requested, already
    say so; or it's ready (rule 6) and was waiting on someone's review (`Ready`'s waiting or re-request), and nobody's
    is to come now: "#90006: reviews in", the primary reason as the body. Comments don't count, only my activity
    clears them;
  - `changesRequested`: a reviewer's latest review on my PR is newly CHANGES_REQUESTED;
  - `reviewRequested`: a PR in Review became my move (a new or repeated request);
  - `merged`: a PR of mine moved to Recently merged;
  - `update`: a newer release of the tool is out (§16), once per release, not from a diff.
  A PR that's new in the snapshot only counts for `reviewRequested` and `merged`: a PR I just opened isn't news.
- Delivery, configurable, several at once. Each notifier has its own channels, and `notify.command` runs from both
  whatever they're set to:
  - `notify.terminal` (TUI only): OSC 9 (`osc9`), OSC 777 `notify;title;body` (`osc777`), kitty's OSC 99 (`osc99`), or
    `none`. `auto` (the default) picks by the terminal: iTerm2, WezTerm, Ghostty → OSC 9; kitty → OSC 99; foot,
    rxvt-unicode → OSC 777; nothing in Terminal.app, VS Code, tmux and screen (which need passthrough), or anything
    unknown. Written through bubbletea (`tea.Raw`): the escapes don't move the cursor, so the screen stays whole.
    Control characters in the text become spaces, `;` becomes `,` for OSC 777;
  - `notify.bell` (TUI only, off by default): a BEL per event;
  - `notify.swiftbar` (plugin only, on by default): SwiftBar's notification (§15);
  - `notify.command` (TUI and plugin): argv run per event, `{title}`, `{body}` and `{url}` replaced in its arguments and
    the event as JSON on stdin (`{"kind", "number", "prTitle", "title", "body", "url"}`), in the background with a
    timeout (`notify.timeout`, 10s). In the TUI a failure shows in the status bar for a few seconds; nothing ever waits
    for it. terminal-notifier, osascript, notify-send, ntfy or anything else works.
- The status bar names the first event of a refresh ("#90006 dry-run failed (+1 more)").
- One notifier: `internal/notify` knows nothing of the TUI (it returns the escapes as a string and runs the command
  where the caller says), so the daemon can reuse it.

## 15. Menu bar (SwiftBar)

- `list --format swiftbar` (the section flags of `list` apply) prints a [SwiftBar](https://github.com/swiftbar/SwiftBar)
  plugin's output (`internal/swiftbar`), from the same rows as `list`:
  - the title: the SF Symbol `arrow.triangle.pull`, template-rendered so it follows light and dark mode, and the number
    of PRs whose move is mine (none for 0). `⋯` while a dry-run or safe-merge of mine is requested or running; the
    symbol red while one of mine failed or was rejected (not outdated). `!` last when nothing could be fetched, or when
    a refresh failed and the cached data shown is older than twice the plugin's `--max-age` (it missed a refresh; one
    failed refresh alone doesn't mark it, so a blip doesn't flicker), e.g. `3 ⋯ !`; it doesn't change the color. The
    red is `sfconfig=<base64 {"renderingMode":"Palette","colors":["#FF3B30"]}>` (systemRed, readable on light and dark
    menu bars): SwiftBar 2.1.1 colors an `sfimage` only through `sfconfig`, and `sfcolor` only colors the symbols in
    an item's text, so `sfcolor` is ignored for the menu-bar icon;
  - the dropdown: above a separator, only what needs saying: the fetch error ("Couldn't fetch your PRs: …" with
    nothing cached, "Refresh failed: …" over the cached data), and the API budget when less than a tenth is left (live
    responses only); most of the time nothing. No count of my moves: the menu-bar title has it, and a line of it read
    like the menu's title. Then the sections: Mine and Review at the top level, Team requests
    and Recently merged as submenus, each with its count and the `--all` note (small and gray; in SwiftBar a click opens the interactive view
    with those rows shown, `bash=exec param1=<gh> param2=kotlin-prs param3=--all terminal=true`). A PR is one monospace line: who has
    the move, the number, the issue, the title cut at 33 (the submenu starts with more of it), in Review the author
    (as in `list`), the dry-run, the
    safe-merge and `list`'s reviews cell (`1/2 ✗`: approvals of the people reviewing, the code-owners mark), no thread
    count;
  - a PR's submenu: the title (gray, no action; cut after a word at 100, with the whole title as the tooltip), in
    Review "by <login> ∙ pushed 2h ago" (gray, with the icon set's separator; Mine is always mine), "Cherry-pick of #N" for a cherry-pick (opening
    the original PR; "by <login>" after it when the original author isn't the one answering for it), whose move it
    is and every reason (linked, cut at 80 with the whole text as the tooltip), the runs (linked to their builds, a release
    branch's quality gate first, as its row's `QG` cell has it; one the gate reported "dry-run ✗ failed, started 9h ago",
    since a failed run's reason, when it has a time, gives its end and the bot edits a gate comment again when a newer run starts (a run with a build is
    one the gate reported); a command not answered yet or rejected by when it was posted, a coordinator's abort by when
    it came, the quality gate by when its status changed), the reviewers under "Reviewers (1 of 2 approved)" (approvals of the people reviewing, as in the row; "Reviewers: none"
    without any), each person linked to their profile, as in `show`, so SwiftBar doesn't grey them out like
    disabled items (not a team: its page isn't public); the state in words ("changes requested"), and a name after the login as in `show`, cut after
    a word at 24 with the whole one in the tooltip, neither emoji nor SF Symbol codes read in it. Then "Code owners: 3
    rules need approval" ("Code owners (super approvers): …" while super approvers are requested; "approved" when the check passed, with no rules under it; "approval missing" when it failed with no table to
    read) and the missing rules, a line per set of people they're assigned
    to ("no reviewer assigned" for none), "✗ bob_user: /analysis/, *Generated.java", the paths cut between paths at
    80 to `⋯ (+N)`, all of them in the tooltip; what the PR says comes first, then what to do with it: "Details in the
    interactive view", "Open in browser" (`prURL`), "Copy link" (GitHub's), "Copy branch" (through the script's
    `copy` verb), and the commands `actions.Available` allows now. A command opens the interactive view on the PR with
    that command's question (`--pr N --post <command>`); nothing is ever posted from the menu. On my open PRs,
    "Re-request review from a, b…" when there are default picks (§8; cut between logins at 80 to `a, b (+N)…`, all
    of them in the tooltip) runs `run N request-review` in the terminal (no `exec`: the tab stays open with the
    outcome), which asks y/N there, and "Assign reviewers…" while a rule is unassigned and the code-owners check hasn't
    passed opens the review picker
    (`--pr N --post request-review`). A click on the row itself opens the details too (hovering opens the submenu), and
    ⌥ shows the row's alternate, "Open #N in browser", which opens the PR in the browser (`prURL`);
  - the footer: "Fetched 1m ago" (gray: the data's age, which may be the cache's; none with no data), "Refresh now" (a
    live fetch, then SwiftBar runs the plugin again) and "Open the interactive view".
    When the running script's format (`GH_KOTLIN_PRS_SCRIPT`, 1 without it) is older than `swiftbar.ScriptFormat`,
    one more item, "Update the menu-bar script": `bash=<gh> param1=kotlin-prs param2=swiftbar param3=update
    param4=--dir param5=<the folder of $SWIFTBAR_PLUGIN_PATH> terminal=false refresh=true` (no `--dir` without that
    variable). Not in the title, no `!`. A newer format than the binary knows (a downgraded binary) gets nothing. A
    future incompatible format would also gate which items the binary emits for old scripts; nothing is gated now.
    Last, a newer release (§16): for a gh install "Upgrade gh kotlin-prs to vX.Y.Z" (`bash=<gh> param1=extension
    param2=upgrade param3=kotlin-prs terminal=true refresh=true`: in a new tab of SwiftBar's terminal, without `exec`,
    so the tab stays open with gh's outcome, a failure included; SwiftBar runs the new binary right after, and "Update
    the menu-bar script" follows when its script changed) and "What's new in vX.Y.Z" (the release's page); for a pinned
    install "vX.Y.Z is out (pinned to vA.B.C)", for any other "vX.Y.Z is out (you have vA.B.C)", each opening the
    release's page. Not in the title either.
  - Item texts are neutralized for SwiftBar: `|` becomes `¦`, newlines spaces, a leading `-` gets a zero-width space,
    and user text has `emojize=false symbolize=false`; parameter values with blanks are quoted.
  - Every item with a submenu has an action: a PR row the details' (`bash=exec … --pr N terminal=true`; `href=.`
    outside SwiftBar, without the plugin), Team requests and Recently merged `href=.`, the href SwiftBar 2.1.1 skips on
    a click, so the click only closes the menu. SwiftBar 2.1.1 updates the menu in place, and when an item's line
    changes it patches the item: for an item without an action that clears the action AppKit gave it for its submenu,
    so the item turns grey and its submenu stays shut until a full rebuild (SwiftBar #512, fixed in 2.1.2-beta-1). An
    action of its own survives the patch, and AppKit runs it on a click on the item.
  - It never fails: an error shows in the menu (with the whole first line as the tooltip when the menu cuts it),
    with the last cached data (any age) when there is some, and exits 0. With nothing cached the menu is the error and
    the footer, without sections whose "nothing here" would read as an all-clear. A bad config is such an error: the
    run fetches nothing and shows what the cache has for the default config. A bad flag still fails.
- The plugin script (`swiftbar script`, written by `swiftbar install` as `kotlin-prs.<interval>.sh`, mode 0755) bakes in
  gh's absolute path, a PATH with its folder, and the config file when `--config` or `$GH_KOTLIN_PRS_CONFIG` names one
  (which must exist), since SwiftBar runs it with a bare environment. It hides SwiftBar's "Run in Terminal" and
  "About" items, and its "Updated … ago" line (when the script last ran, which read like a second, disagreeing age
  of the data). Without arguments it runs `list --format swiftbar --max-age <max-age>`; with `copy <url>` and
  `refresh` it serves those clicks of the menu.
  - Two timings: `--interval` (30s) is how often SwiftBar runs it (the file name), `--max-age` (3m, at least the
    interval, else every run would fetch) how old cached data a run answers with. Runs from the cache are cheap, and
    the cache is shared: the TUI's refreshes write it and a post forgets the entries holding its PR, so a run picks up
    within one interval what the TUI fetched or a post changed, with no more GraphQL traffic than a fetch per max-age.
  - Its xbar tags fill SwiftBar's plugin details, with the names SwiftBar 2.1.1's `PluginMetadata` reads: `title`,
    `author` and `author.github` (dimonchik0036), `desc`, `dependencies` (gh) and `about` (the repo; not xbar's
    `abouturl`). No schedule: the file name has the interval. No version either: the script doesn't depend on the
    binary's, and it would go stale after every `gh extension upgrade`.
  - It exports `GH_KOTLIN_PRS_SCRIPT=<format>` (`swiftbar.ScriptFormat`, bumped on any change to the script's text;
    a script without it is format 1, what v0.4.0 to v0.5.2 wrote).
- `swiftbar install` writes into SwiftBar's plugin folder (`defaults read com.ameba.SwiftBar PluginDirectory`) or
  `--dir`; it refuses when SwiftBar has no folder yet, and replaces an installed `kotlin-prs.*.sh` only with `--force`
  (removing the other intervals' files). It writes atomically: a hidden temp file renamed over the plugin.
- `swiftbar update [--dir D] [--interval I] [--max-age A]` rewrites the installed plugin with the current script,
  from its own settings: the interval from its file name, gh's path from its `gh=` line, the config file from its
  `export GH_KOTLIN_PRS_CONFIG=` (unquoted), the max-age from its run line. Flags override them (`--config` too); a
  new interval renames the file (the new one written, then the old removed). A format-1 script's interval meant
  freshness (its `--max-age` was half of it), so it becomes the max-age and the interval the default 30s. It refuses
  a folder without the plugin (pointing to `install`), with several, and a file without the script's "Written by"
  line (pointing to `install --force`). `install --force` still writes a fresh one from its flags.
- Opening the interactive view from the menu: the items are `bash=exec param1=<gh> param2=kotlin-prs param3=--pr
  param4=N [param5=--post param6=<command>] terminal=true`. SwiftBar opens a new tab in the terminal of its Settings →
  Advanced → Terminal (Terminal, iTerm or Ghostty) and types `export <its SWIFTBAR_*/OS_* variables>; <bash> <params>`
  into the user's shell, a parameter shell-quoted only when it needs it, with no PATH of its own, so the line reads
  `…; exec /opt/homebrew/bin/gh kotlin-prs --pr 90006`. `exec` replaces the tab's shell, so the tab closes when the
  interactive view quits. gh's path is the plugin script's (`GH_KOTLIN_PRS_GH`), the gh the plugin itself runs. There's
  no config of our own for it. The tab has only SwiftBar's variables, not the plugin script's, so every click that types
  a gh kotlin-prs command (the details, a command's question, "Re-request review", the `--all` note, "Open
  the interactive view", a notification's click) ends with `--config <path>` when `--config` or `$GH_KOTLIN_PRS_CONFIG`
  names the plugin's config file, as an absolute path, which SwiftBar quotes for the shell; the default config needs
  none, and a config that failed to load isn't passed on (the menu shows the defaults' data then). A notification's click can't carry a path with both a blank and an apostrophe: SwiftBar quotes a value with a
  blank in `'` (below).
- Notifications: a plugin run whose data is newer than the baseline's (the oldest of its parts against the baseline's
  fetch time) diffs its rows with the baseline's, kept in the cache dir (`swiftbar-baseline.json`, with that time),
  with `notify.Diff` and the `notify.events` of §14, and makes them the baseline, settled (§14; the Review PRs kept
  for one snapshot more as its `missed`). Whoever fetched the data counts:
  the plugin's own live run, or a cache entry the TUI, `list` or another run wrote, so nothing is lost when the TUI
  fetched first; data no newer than the baseline notifies nothing, so nothing is told twice. The first run only
  stores its rows; v0.5.2's baseline has no time, so any data is newer. Each event goes to `notify.command`, and unless `notify.swiftbar` is false to SwiftBar's
  `swiftbar://notify?plugin=…&title=…&body=…&bash=exec&param1=<gh>&param2=kotlin-prs&param3=--pr&param4=N[&param5=--config&param6=<path>]&terminal=true`
  (`osascript display notification`, which no click opens anything from, when SwiftBar isn't the caller). Every event
  is about a PR, and a click opens the interactive view on its details, the way the menu's items do; one about no PR
  would carry `href=` and open its page. With `notify.swiftbar: false` the run still diffs, runs the command and
  stores its rows, so turning SwiftBar's notification back on replays nothing.
  - SwiftBar 2.1.1 keeps all the URL's parameters for the click and reads them as an item's: joined as `key=value`
    in no fixed order, a value with a space quoted in `'`, then parsed like a menu line. An apostrophe in a quoted
    title would end it there and lose `bash` and its params, so the title and body never have a space: SwiftBar shows
    each `+` in them as a space, so spaces go as a raw `+`, the text's own `+` as `＋` (U+FF0B), other blanks as a
    space, and a leading quote gets a zero-width space.
  - A click finds the plugin that posted the notification by its file's path, so notifications from before a
    reinstall with another interval (another file name) open nothing.
  - On macOS 26, SwiftBar 2.1.1 also shows its menu-bar recovery alert ("SwiftBar is already running") after every
    notification click and every `open` of a `swiftbar://` URL: macOS sends a reopen event after them (SwiftBar #535,
    fixed in 2.1.2-beta-4 by #562). The click's action still runs.
  - Who notifies: the plugin through SwiftBar (`notify.swiftbar`, false for nothing), the TUI through the terminal
    (`notify.terminal`, `none` for nothing, and `notify.bell`), and `notify.command` (empty by default) from both,
    whatever the channels are. `notify.events` filters all of them.
    They don't coordinate: the same change may be notified by each.

## 16. Updates

- With `updateCheck` (on by default), the plugin on every run and the TUI at its start and after each live refresh look
  for a newer release: `repository(owner: "dimonchik0036", name: "gh-kotlin-prs") { latestRelease { tagName url } }`
  (the newest release that is neither a draft nor a pre-release, the one `gh extension upgrade` installs), through the
  cache with a max-age of 12h, so about two queries a day, at a cost of 1 each. A check never fails anything and never
  holds the menu more than 5s: a failed one is no newer release. No cache dir, no check (demo mode included), else
  every plugin run would ask.
- Only a release build checks: the running version and the tag must be semantic versions (`v0.11.0`,
  `v0.11.0-rc.1`), compared by `golang.org/x/mod/semver`; a local build (`dev (5efe46a)`) has nothing newer.
- How gh installed the binary comes from the `manifest.yml` gh keeps next to it (`os.Executable`, symlinks resolved;
  gh's own undocumented file): `owner`/`name` this repository and `ispinned`. A gh install upgrades with `gh extension
  upgrade kotlin-prs`; a pinned one (`gh extension install --pin`) can't, as gh refuses to upgrade it: it shows the
  release with how to leave the pin, and is never notified. Without the file, or another extension's, it's another
  install (`go install`, a copy), shown the release and notified, with no upgrade command.
- Shown in the plugin's menu (§15) and in the TUI on a faint line of its own above the status bar, on the left, so the
  status bar keeps its room (`vX.Y.Z is out: gh extension upgrade kotlin-prs`, `vX.Y.Z is out (pinned to vA.B.C)`,
  `vX.Y.Z is out`): the body gives it a row. It stays while checks find the release newer; a check that finds none (or
  fails) removes it.
- An upgrade from another terminal replaces the binary under a running TUI, which goes on as the old version. Each
  check reads the manifest again, whose `tag` is the version gh installed: once that's the release or newer, the line
  says `vX.Y.Z installed: restart the interactive view to use it`, and nothing announces the release (it's no news;
  no marker is made). The plugin needs none of this: SwiftBar starts the new binary on its next run, which has nothing
  newer. A run during the upgrade itself, while gh rewrites the extension's folder, may find no manifest and show the
  release as another install's, once.
- Announced once per release, by whichever of the plugin and the TUI sees it first: the one that creates the release's
  marker in the cache dir, an empty `update-announced-vX.Y.Z`, with `O_EXCL`, so of two asking at once only one
  announces. Creating it removes the other releases' markers. It has no `.json`, which the cache's pruning (§13) would
  drop after 3 days and announce the release again. The plugin and the TUI share it only through the same cache dir:
  with another `$XDG_CACHE_HOME` in the shell than SwiftBar's, each announces once. The event
  is `update` (§14), through the channels of whoever announces it, filtered by `notify.events` like any other: the
  plugin's SwiftBar notification opens the release's page on a click (`href`; it's about no PR), the TUI's goes to the
  terminal without a status-bar note (its line already says it), and `notify.command` gets `{"kind": "update",
  "number": 0, "title": "gh kotlin-prs vX.Y.Z is out", "body": "You have vA.B.C: gh extension upgrade kotlin-prs",
  "url": <the release's page>}`. An announcement with the event filtered out still counts as made.

## 17. Open questions

- **A ready PR that stops being ready stays silent.** `myMove` fires when a PR becomes my move, and a ready one
  (rule 6) already is: a comment after an approval (4), a new thread (3) or conflicts (1a) take the lead, still my move,
  and nothing is notified. Changes requested, a run's outcome and the awaited reviews coming in (§14) are. Left as it
  is: whoever posts `/safe-merge` sees the row as it is now (the TUI refreshes, a notification opens it on fresh data),
  conflicts block the command (§8), and GitHub notifies of comments; at worst it's known later, never merged past. If
  it bites: `#N: no longer ready` when rule 6 led and another rule of mine does now, unless another event says so. It
  needs the rule behind each reason in the model (`Reason.Rule`, its names part of the JSON contract), which could
  also replace the TUI's text match for the `A` hint.
